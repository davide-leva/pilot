#!/usr/bin/env python3
"""Encrypted backups for the standard Pilot Compose installation."""
import argparse
import base64
import contextlib
import datetime
import fcntl
import getpass
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess as sp
import sys
import tempfile
import time

from cryptography.exceptions import InvalidTag
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey, Ed25519PublicKey
from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes
from cryptography.hazmat.primitives.kdf.scrypt import Scrypt
from cryptography.x509 import load_der_x509_certificate

MAGIC = b"PilotBackup\x01"
CHUNK = 1024 * 1024
MAX_SIZE = 60 * 1024**3
DB = "pilot"
COMPOSE = ["docker", "compose"]
LOCAL = False
EXEC = COMPOSE + ["exec", "-T", "db"]
STATE = """
import base64, json, os, sys, tempfile
from pathlib import Path
os.chdir('/state')
names = ('secrets.key', 'ca.json')
if sys.argv[1] == 'read':
    print(json.dumps({n: base64.b64encode(Path(n).read_bytes()).decode() for n in names}))
else:
    data = json.load(sys.stdin)
    with tempfile.TemporaryDirectory(dir='.') as tmp:
        for n in names:
            with open(Path(tmp)/n, 'xb') as f:
                os.fchmod(f.fileno(), 0o600)
                f.write(base64.b64decode(data[n], validate=True))
                f.flush()
                os.fsync(f.fileno())
        for n in names:
            os.replace(Path(tmp)/n, n)
"""


def run(args, **kw):
    return sp.run(args, check=True, stdout=sp.PIPE, **kw).stdout


def sql(query, db=DB):
    return run(EXEC + ["psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-U", DB,
                       "-d", db, "-c", query]).decode().strip()


def state(data=None):
    cmd = COMPOSE + ["run", "--rm", "--no-deps", "-T", "--entrypoint",
                     "python", "server", "-c", STATE]
    if LOCAL:
        cmd = [sys.executable, "-c", STATE]
    if data is None:
        return json.loads(run(cmd + ["read"]))
    run(cmd + ["write"], input=json.dumps(data).encode())


def validate(files):
    key = base64.b64decode(files["secrets.key"], validate=True)
    ca = json.loads(base64.b64decode(files["ca.json"], validate=True))
    private = base64.b64decode(ca["Key"], validate=True)
    cert = load_der_x509_certificate(base64.b64decode(ca["DER"], validate=True))
    public = Ed25519PrivateKey.from_private_bytes(private[:32]).public_key()
    raw = public.public_bytes(serialization.Encoding.Raw, serialization.PublicFormat.Raw)
    cert_key = cert.public_key()
    if (len(key) != 32 or private[32:] != raw or not isinstance(cert_key, Ed25519PublicKey)
            or raw != cert_key.public_bytes(serialization.Encoding.Raw, serialization.PublicFormat.Raw)):
        raise ValueError("Chiavi di Pilot non valide")
    return hashlib.sha256(key).hexdigest()


def check_db(db, files):
    if sql("SELECT encode(key_hash,'hex') FROM vault_identity", db) != validate(files):
        raise ValueError("Chiave del vault incompatibile con il database")
    return int(sql("SELECT max(version_id) FROM goose_db_version WHERE is_applied", db))


def cipher(password, salt, nonce, tag=None):
    key = Scrypt(salt=salt, length=32, n=2**17, r=8, p=1).derive(password)
    aes = Cipher(algorithms.AES(key), modes.GCM(nonce, tag))
    ctx = aes.encryptor() if tag is None else aes.decryptor()
    ctx.authenticate_additional_data(MAGIC)
    return ctx


@contextlib.contextmanager
def archive(path, password):
    # No parsing or database access until the entire stream authenticates.
    with path.open("rb") as src, tempfile.TemporaryFile(buffering=0) as dump:
        size = os.fstat(src.fileno()).st_size
        remaining = size - len(MAGIC) - 28 - 16
        if not 0 < remaining <= MAX_SIZE or src.read(len(MAGIC)) != MAGIC:
            raise ValueError("Formato o dimensione del backup non validi")
        salt, nonce = src.read(16), src.read(12)
        src.seek(-16, 2)
        ctx = cipher(password, salt, nonce, src.read(16))
        src.seek(len(MAGIC) + 28)
        while remaining:
            block = src.read(min(remaining, CHUNK))
            if not block:
                raise ValueError("Backup incompleto")
            dump.write(ctx.update(block))
            remaining -= len(block)
        dump.write(ctx.finalize())
        dump.seek(0)
        meta = json.loads(dump.readline(65536))
        validate(meta["state"])
        offset = dump.tell()
        if dump.read(5) != b"PGDMP":
            raise ValueError("Dump PostgreSQL mancante")
        dump.seek(offset)
        yield meta, dump


def backup(path, password):
    files = state()
    meta = dict(state=files, schema=check_db(DB, files),
                created=datetime.datetime.now(datetime.timezone.utc).isoformat())
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    salt, nonce = os.urandom(16), os.urandom(12)
    ctx = cipher(password, salt, nonce)
    with tempfile.NamedTemporaryFile(dir=path.parent) as out:
        out.write(MAGIC + salt + nonce)
        out.write(ctx.update(json.dumps(meta).encode() + b"\n"))
        with sp.Popen(EXEC + ["pg_dump", "-Fc", "-U", DB, DB], stdout=sp.PIPE) as pg:
            with pg.stdout:
                while block := pg.stdout.read(CHUNK):
                    out.write(ctx.update(block))
                    if out.tell() > MAX_SIZE:
                        raise ValueError("Backup oltre 60 GiB")
            if pg.wait():
                raise RuntimeError("pg_dump fallito")
        out.write(ctx.finalize() + ctx.tag)
        out.flush()
        os.fsync(out.fileno())
        with archive(Path(out.name), password) as (_, dump):
            run(EXEC + ["pg_restore", "--list"], stdin=dump)
        os.link(out.name, path)  # Atomic publication, never replace another backup.
        fd = os.open(path.parent, os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    print(f"Backup verificato e salvato in {path}", flush=True)
    return meta


def start():
    run(COMPOSE + ["start", "server"])
    probe = "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8090/api/health',timeout=3)"
    for _ in range(30):
        if sp.run(COMPOSE + ["exec", "-T", "server", "python", "-c", probe],
                  stderr=sp.DEVNULL).returncode == 0:
            return
        time.sleep(1)
    raise RuntimeError("Pilot non risponde al controllo di salute")


def swap(source, destination):
    # Both renames commit together. The server must remain stopped.
    sql(f"BEGIN; ALTER DATABASE pilot RENAME TO {destination}; "
        f"ALTER DATABASE {source} RENAME TO pilot; COMMIT", "postgres")


class ComposeServer:
    def save(self, path, password):
        return backup(path, password)

    def stop(self):
        run(COMPOSE + ["stop", "server"])

    def start(self):
        start()


def restore(meta, dump, safety, password, server=None):
    if server is None:
        server = ComposeServer()
    token = secrets.token_hex(6)
    stage, previous = "restore_" + token, "previous_" + token
    if not LOCAL and not run(COMPOSE + ["ps", "--all", "-q", "server"]).strip():
        raise ValueError("Avvia prima il progetto Compose di Pilot")
    version = check_db(DB, state())
    if meta["schema"] != version:
        raise ValueError("Versione dello schema diversa. Usa la stessa versione di Pilot")
    sql(f"CREATE DATABASE {stage} TEMPLATE template0", "postgres")
    try:
        run(EXEC + ["pg_restore", "-U", DB, "--no-owner", "--no-privileges",
                    "--exit-on-error", "-d", stage], stdin=dump)
        if check_db(stage, meta["state"]) != version:
            raise ValueError("Schema del dump incompatibile")
        sql("""DELETE FROM sessions; DELETE FROM login_challenges;
            DELETE FROM enrollment_tokens; DELETE FROM setup_invites WHERE agent_id IS NULL;
            UPDATE pilot_setup SET code_hash=NULL, expires_at=NULL, pending_factor=NULL,
                pending_recovery=NULL;
            UPDATE agents SET update_status='expired' WHERE update_status IN ('queued','checking');
            UPDATE monitor_events SET delivery='uncertain' WHERE delivery IN ('queued','sending');
            DELETE FROM river_job WHERE state NOT IN ('completed','cancelled','discarded');
            UPDATE operations SET state='cancelled', message='Ripristino backup'
                WHERE state IN ('planned','queued','running','retrying','verified');
            UPDATE deployments SET state='failed', message='Ripristino backup'
                WHERE state IN ('planned','queued','running');
            UPDATE pve_actions SET state='failed', message='Ripristino backup'
                WHERE state='running';""", stage)
        original = None
        try:
            server.stop()
            original = server.save(safety, password)
            if original["schema"] != version:
                raise ValueError("Schema cambiato durante il ripristino")
            state(meta["state"])
            if state() != meta["state"]:
                raise RuntimeError("Verifica delle chiavi ripristinate fallita")
            swap(stage, previous)
            server.start()
        except BaseException:
            if original:
                server.stop()
                if sql(f"SELECT count(*) FROM pg_database WHERE datname='{previous}'", "postgres") == "1":
                    swap(previous, stage)
                state(original["state"])
            server.start()
            print("Ripristino annullato. Pilot è tornato allo stato precedente.", file=sys.stderr)
            raise
        print("Ripristino completato. Accedi con le credenziali del backup.")
        sql(f"DROP DATABASE {previous}", "postgres")
    finally:
        sql(f"DROP DATABASE IF EXISTS {stage}", "postgres")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["create", "verify", "restore"])
    parser.add_argument("file", type=Path)
    args = parser.parse_args()
    if args.action != "verify":
        # Serialize operators working from this Compose directory.
        lock = Path("compose.yaml").open()
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise RuntimeError("Backup o ripristino già in corso") from None
    if not sys.stdin.isatty():
        raise ValueError("Usa un terminale interattivo")
    password = getpass.getpass("Passphrase del backup: ").encode()
    if args.action == "create":
        if len(password.decode()) < 12 or password != getpass.getpass("Ripeti la passphrase: ").encode():
            raise ValueError("Servono almeno 12 caratteri e due inserimenti uguali")
        backup(args.file, password)
        return
    with archive(args.file, password) as (meta, dump):
        print(f"Backup integro del {meta['created']}, schema {meta['schema']}")
        if args.action == "restore":
            safety = Path("backups") / time.strftime("prima-del-ripristino-%Y%m%d-%H%M%S.pilot")
            print(f"Pilot verrà fermato e sovrascritto. Copia attuale in {safety} con la stessa passphrase.")
            if input("Digita RIPRISTINA per confermare: ") != "RIPRISTINA":
                raise ValueError("Operazione annullata")
            restore(meta, dump, safety, password)


if __name__ == "__main__":
    try:
        main()
    except InvalidTag:
        sys.exit("Passphrase errata o archivio danneggiato")
    except (OSError, ValueError, RuntimeError, KeyError, sp.CalledProcessError) as error:
        sys.exit(str(error))
