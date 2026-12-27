"""Run Pilot and coordinate its offline restore without a Docker socket."""
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import signal
import socket
import subprocess
import sys
import time
import urllib.request

import backup

ROOT = Path("/state/backups")
SOCKET = Path("/tmp/pilot-backup.sock")
RESTORING = Path("/tmp/pilot-restoring")


def name(prefix):
    return prefix + time.strftime("-%Y%m%d-%H%M%S-") + secrets.token_hex(6) + ".pilot"


def marker(path):
    with path.open("rb") as src:
        digest = hashlib.file_digest(src, "sha256").hexdigest()
    return ROOT / (".trusted-" + digest)


def register(path):
    marker(path).write_text(path.name)


class Server:
    def __init__(self):
        self.child = subprocess.Popen(["/pilot-server"])

    def save(self, path, password):
        meta = backup.backup(path, password)
        register(path)
        return meta

    def stop(self):
        if self.child.poll() is None:
            self.child.terminate()
            self.child.wait(timeout=10)

    def start(self):
        if self.child.poll() is not None:
            self.child = subprocess.Popen(["/pilot-server"])
        for _ in range(60):
            if self.child.poll() is not None:
                break
            try:
                with urllib.request.urlopen("http://127.0.0.1:8090/api/health", timeout=3):
                    return
            except OSError:
                time.sleep(.5)
        raise RuntimeError("Pilot health check failed")


def reply(conn, **result):
    conn.sendall(json.dumps(result).encode() + b"\n")


def handle(conn, server):
    with conn.makefile("rb") as stream:
        request = json.loads(stream.readline(16384))
    action = request["action"]
    password = request["passphrase"].encode()
    if action == "create":
        path = ROOT / name("pilot")
        server.save(path, password)
        reply(conn, name=path.name)
        return
    filename = request["name"]
    if not re.fullmatch(r"(pilot|auto)-[0-9]{8}-[0-9]{6}-[a-f0-9]{12}\.pilot", filename):
        raise ValueError()
    path = ROOT / filename
    # Never execute SQL from an arbitrary, user-supplied pg_dump.
    if marker(path).read_text() != filename:
        raise ValueError()
    with backup.archive(path, password) as (meta, dump):
        if backup.check_db(backup.DB, backup.state()) != meta["schema"]:
            reply(conn, error="schema")
            return
        if action == "verify":
            reply(conn, created=meta["created"], schema=meta["schema"])
            return
        if action != "restore":
            raise ValueError()
        job = secrets.token_hex(24)
        status = Path("/tmp/restore-" + job)
        safety = ROOT / name("auto")
        status.write_text("pending")
        result = "failed"
        RESTORING.touch()
        try:
            reply(conn, job=job)
            # Allow the web handler to flush before the server stops.
            time.sleep(1)
            backup.restore(meta, dump, safety, password, server)
            result = "done"
        finally:
            RESTORING.unlink(missing_ok=True)
            status.write_text(result)


def main():
    if len(sys.argv) > 1:
        os.execv("/pilot-server", ["/pilot-server", *sys.argv[1:]])
    backup.EXEC = []
    backup.LOCAL = True
    os.umask(0o077)
    ROOT.mkdir(exist_ok=True)
    SOCKET.unlink(missing_ok=True)
    RESTORING.unlink(missing_ok=True)
    server = Server()
    stopping = False

    def shutdown(*_):
        nonlocal stopping
        stopping = True

    signal.signal(signal.SIGTERM, shutdown)
    signal.signal(signal.SIGINT, shutdown)
    with socket.socket(socket.AF_UNIX) as listener:
        listener.bind(str(SOCKET))
        listener.listen(1)
        listener.settimeout(.5)
        while not stopping:
            if server.child.poll() is not None:
                sys.exit(server.child.returncode or 1)
            try:
                conn, _ = listener.accept()
            except TimeoutError:
                continue
            with conn:
                conn.settimeout(10)
                try:
                    handle(conn, server)
                except Exception as exc:
                    print("Pilot backup:", type(exc).__name__, file=sys.stderr)
                    try:
                        reply(conn, error="invalid" if isinstance(exc, backup.InvalidTag) else "failed")
                    except OSError:
                        pass
    server.stop()


if __name__ == "__main__":
    main()
