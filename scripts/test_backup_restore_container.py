"""Backs up a real Cookbook container and restores it into an empty one."""

import os
import sqlite3
import subprocess
import tempfile
import unittest
import uuid
from contextlib import closing
from pathlib import Path

from backup_fixture import PHOTO

ROOT = Path(__file__).resolve().parents[1]
IMAGE = os.environ.get("COOKBOOK_BACKUP_TEST_IMAGE")


@unittest.skipUnless(IMAGE, "set COOKBOOK_BACKUP_TEST_IMAGE to a built Cookbook API image to run this")
class BackupRestoreTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.engine = os.environ.get("COOKBOOK_CONTAINER_ENGINE", "docker")
        compose_file = self.root / "compose.yaml"
        compose_file.write_text(f"""services:
  cookbook:
    image: {IMAGE}
    environment:
      COOKBOOK_PUBLIC_URL: http://localhost:8000
    healthcheck:
      interval: 1s
    volumes:
      - data:/data
volumes:
  data:
""", encoding="utf-8")
        self.env = {**os.environ, "COMPOSE_FILE": str(compose_file), "COOKBOOK_COMPOSE_ENGINE": self.engine,
                    "COMPOSE_PROJECT_NAME": f"cookbookbackup{uuid.uuid4().hex[:12]}"}
        self.addCleanup(self.compose, "down", "--volumes")

    def run_command(self, *args):
        result = subprocess.run(args, cwd=ROOT, env=self.env, text=True, capture_output=True, timeout=180)
        self.assertEqual(result.returncode, 0, f"{args}\n{result.stdout}{result.stderr}")
        return result.stdout

    def compose(self, *args):
        return self.run_command(self.engine, "compose", *args)

    def test_recipes_and_photos_survive_a_restore_into_an_empty_site(self):
        self.compose("up", "--detach", "--wait")
        self.compose("stop")
        data = self.root / "data"
        self.compose("cp", "cookbook:/data", str(data))
        (data / PHOTO).write_bytes(b"photo")
        with closing(sqlite3.connect(data / "cookbook.db")) as database:
            database.execute("PRAGMA journal_mode=WAL")
            database.execute("PRAGMA wal_autocheckpoint=0")
            database.execute("INSERT INTO users(id,email,display_name,created_at) VALUES('ana','ana@example.test','Ana','now')")
            database.execute("""INSERT INTO recipes(id,owner_id,creator_name,title,image_path,created_at,updated_at)
                VALUES('soup','ana','Ana','Soup',?,'now','now')""", (Path(PHOTO).name,))
            database.commit()
            # Copied while still open, so the new recipe is only in the write-ahead log, as after a crash.
            self.assertGreater((data / "cookbook.db-wal").stat().st_size, 0)
            self.compose("cp", f"{data}/.", "cookbook:/data")

        backups = self.root / "backups"
        self.run_command(str(ROOT / "scripts/backup-compose.sh"), str(backups))
        [archive] = backups.glob("cookbook-*.tar.gz")

        self.compose("down", "--volumes")
        self.compose("up", "--detach", "--wait")
        self.run_command(str(ROOT / "scripts/restore-compose.sh"), str(archive))
        self.compose("up", "--detach", "--wait")
        self.assertEqual(self.compose("exec", "-T", "cookbook", "cat", f"/data/{PHOTO}"), "photo")
        self.compose("stop")
        restored = self.root / "restored"
        self.compose("cp", "cookbook:/data", str(restored))
        with closing(sqlite3.connect(restored / "cookbook.db")) as database:
            self.assertEqual(database.execute("SELECT title FROM recipes").fetchall(), [("Soup",)])
            self.assertEqual(database.execute("PRAGMA integrity_check").fetchone(), ("ok",))


if __name__ == "__main__":
    unittest.main()
