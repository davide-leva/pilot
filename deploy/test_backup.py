"""Integration tests with disposable Compose volumes and a private network."""
import os
from pathlib import Path
import secrets
import tempfile
import unittest
from unittest.mock import patch

import backup as b


class Recovery(unittest.TestCase):
    def test_round_trip(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            config = root / "compose.yaml"
            config.write_text("""
services:
  db:
    image: postgres:17.7-alpine
    environment:
      POSTGRES_USER: pilot
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
    volumes: [pgdata:/var/lib/postgresql/data]
    healthcheck:
      test: ["CMD", "pg_isready", "-U", "pilot"]
      interval: 2s
      retries: 20
  server:
    image: ${PILOT_TEST_IMAGE:-pilot-v2-server:latest}
    pull_policy: never
    environment:
      PGHOST: db
      PGUSER: pilot
      PGDATABASE: pilot
      PGPASSWORD: ${POSTGRES_PASSWORD}
      PGSSLMODE: disable
      PILOT_ADMIN_PASSWORD: ${POSTGRES_PASSWORD}
    volumes: [agentca:/state]
    depends_on:
      db:
        condition: service_healthy
volumes:
  pgdata:
  agentca:
networks:
  default:
    internal: true
""")
            if os.getenv("PILOT_BROWSER_TEST"):
                config.write_text(config.read_text().replace("internal: true", "internal: false").replace("    pull_policy: never",
                    '    pull_policy: never\n    ports: ["127.0.0.1::8090"]'))
            with patch.dict(os.environ, COMPOSE_FILE=str(config),
                            COMPOSE_PROJECT_NAME="pilot-test-" + secrets.token_hex(6),
                            POSTGRES_PASSWORD=secrets.token_hex(24)):
                try:
                    b.run(b.COMPOSE + ["up", "-d", "--wait"])
                    b.start()
                    if os.getenv("PILOT_BROWSER_TEST"):
                        address = b.run(b.COMPOSE + ["port", "server", "8090"]).decode().strip()
                        b.run(["node", "frontend/e2e/backup.cjs", address])
                    elif os.getenv("PILOT_WEB_TEST"):
                        b.run(b.COMPOSE + ["exec", "-T", "server", "python", "-"],
                              input=Path(__file__).with_name("web_backup_check.py").read_bytes())
                    else:
                        self.exercise(root)
                except Exception:
                    print(b.run(b.COMPOSE + ["logs", "--tail", "20", "server"]).decode())
                    raise
                finally:
                    b.run(b.COMPOSE + ["down", "-v"])

    def exercise(self, root):
        password = secrets.token_bytes(32)
        first, second = root / "first", root / "second"
        b.sql("INSERT INTO hosts(hostname) VALUES ('before'); INSERT INTO sessions SELECT decode('01','hex'),id,now() FROM users")
        initial = b.backup(first, password)
        self.assertEqual(first.stat().st_mode & 0o777, 0o600)
        with self.assertRaises(b.InvalidTag), b.archive(first, b'wrong'):
            pass
        damaged = root / "broken"
        damaged.write_bytes(first.read_bytes()[:-1])
        with self.assertRaises(b.InvalidTag), b.archive(damaged, password):
            pass
        b.sql("UPDATE hosts SET hostname='after'")
        b.run(b.COMPOSE + ["stop", "server"])
        b.run(b.COMPOSE + ["run", "--rm", "-T", "--no-deps", "--entrypoint", "python",
                           "server", "-c", "import os; os.unlink('/state/ca.json')"])
        b.start()
        current = b.state()
        self.assertNotEqual(initial["state"], current)
        # A safety copy that cannot be published must block the replacement.
        with b.archive(first, password) as (meta, dump):
            with self.assertRaises(FileExistsError):
                b.restore(meta, dump, first, password)
        self.assertEqual(b.sql("SELECT hostname FROM hosts"), "after")
        self.assertEqual(b.state(), current)
        with b.archive(first, password) as (meta, dump):
            b.restore(meta, dump, second, password)
        self.assertEqual(b.sql("SELECT hostname FROM hosts"), "before")
        self.assertEqual(b.sql("SELECT count(*) FROM sessions"), "0")
        self.assertEqual(b.state(), initial["state"])
        real_start = b.start
        attempts = []
        def fail_once():
            attempts.append(True)
            if len(attempts) == 1:
                raise RuntimeError("simulated failure")
            real_start()
        with b.archive(second, password) as (meta, dump), patch.object(b, "start", fail_once):
            with self.assertRaisesRegex(RuntimeError, "simulated failure"):
                b.restore(meta, dump, root / "third", password)
        self.assertEqual(b.sql("SELECT hostname FROM hosts"), "before")
        self.assertEqual(b.state(), initial["state"])
        with b.archive(second, password) as (meta, dump):
            b.restore(meta, dump, root / "fourth", password)
        self.assertEqual(b.sql("SELECT hostname FROM hosts"), "after")
        self.assertEqual(b.state(), current)


if __name__ == "__main__":
    unittest.main()
