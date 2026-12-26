"""Checks when the backup and restore scripts stop, start and refuse, using a pretend container engine."""

import os
import subprocess
import tempfile
import unittest
from pathlib import Path

from backup_fixture import database_bytes, write_archive

ROOT = Path(__file__).resolve().parents[1]

# Records each command. A backup's "run" copies in the archive that the real container would have written.
ENGINE = """#!/usr/bin/env python3
import os, pathlib, shutil, sys
command, *rest = sys.argv[2:]
with open(os.environ["MOCK_LOG"], "a") as log: log.write(command + "\\n")
if command == "ps" and os.environ["MOCK_RUNNING"] == "yes": print("cookbook")
if command == "run":
    if os.environ["MOCK_RUN_FAILS"] == "yes": sys.exit(42)
    folder = pathlib.Path(rest[rest.index("--volume") + 1].split(":")[0])
    for target in folder.glob(".cookbook-backup.*"): shutil.copyfile(os.environ["MOCK_ARCHIVE"], target)
"""


class ComposeBackupScriptTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.log = self.root / "engine.log"
        self.backup_dir = self.root / "backups"
        self.archive = write_archive(self.root / "source.tar.gz", {"cookbook.db": database_bytes()})
        for name in ("docker", "podman"):
            (self.root / name).write_text(ENGINE, encoding="utf-8")
            (self.root / name).chmod(0o755)

    def run_script(self, script, path, *, running="yes", run_fails="no", engine="docker"):
        env = {**os.environ, "PATH": f"{self.root}:{os.environ['PATH']}", "MOCK_LOG": str(self.log),
               "MOCK_RUNNING": running, "MOCK_RUN_FAILS": run_fails, "MOCK_ARCHIVE": str(self.archive),
               "COOKBOOK_COMPOSE_ENGINE": engine}
        self.log.write_text("", encoding="utf-8")
        return subprocess.run([str(ROOT / "scripts" / script), str(path)], cwd=ROOT, env=env, text=True,
                              capture_output=True)

    def assert_commands(self, *expected):
        self.assertEqual(self.log.read_text(encoding="utf-8").split(), list(expected))

    def test_backup_restarts_only_a_service_that_was_running(self):
        for engine in ("docker", "podman"):
            with self.subTest(engine):
                result = self.run_script("backup-compose.sh", self.backup_dir, engine=engine)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assert_commands("ps", "stop", "run", "start")
        result = self.run_script("backup-compose.sh", self.backup_dir, running="no")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assert_commands("ps", "stop", "run")
        self.assertEqual(len(list(self.backup_dir.glob("cookbook-*.tar.gz"))), 3)

    def test_failed_backup_restarts_the_service_and_leaves_no_file(self):
        result = self.run_script("backup-compose.sh", self.backup_dir, run_fails="yes")
        self.assertEqual(result.returncode, 42)
        self.assert_commands("ps", "stop", "run", "start")
        self.assertEqual(list(self.backup_dir.iterdir()), [])

    def test_damaged_backup_is_not_kept(self):
        self.archive.write_bytes(b"damaged")
        result = self.run_script("backup-compose.sh", self.backup_dir)
        self.assertNotEqual(result.returncode, 0)
        self.assert_commands("ps", "stop", "run", "start")
        self.assertEqual(list(self.backup_dir.iterdir()), [])

    def test_backup_refuses_a_directory_others_can_open(self):
        self.backup_dir.mkdir()
        for mode in (0o770, 0o755):
            with self.subTest(oct(mode)):
                self.backup_dir.chmod(mode)
                result = self.run_script("backup-compose.sh", self.backup_dir)
                self.assertIn("must not be accessible by group or others", result.stderr)
                self.assertNotEqual(result.returncode, 0)
                self.assert_commands()

    def test_restore_restarts_the_service(self):
        for engine in ("docker", "podman"):
            with self.subTest(engine):
                result = self.run_script("restore-compose.sh", self.archive, engine=engine)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assert_commands("ps", "stop", "run", "start")

    def test_failed_restore_leaves_the_service_stopped(self):
        result = self.run_script("restore-compose.sh", self.archive, run_fails="yes")
        self.assertEqual(result.returncode, 42)
        self.assertIn("left stopped", result.stderr)
        self.assert_commands("ps", "stop", "run")

    def test_restore_refuses_a_damaged_backup_before_stopping_the_service(self):
        self.archive.write_bytes(self.archive.read_bytes()[:-40])
        result = self.run_script("restore-compose.sh", self.archive)
        self.assertIn("not a readable archive", result.stderr)
        self.assertNotEqual(result.returncode, 0)
        self.assert_commands()

    def test_restore_refuses_a_backup_others_can_open(self):
        for mode in (0o666, 0o644):
            with self.subTest(oct(mode)):
                self.archive.chmod(mode)
                result = self.run_script("restore-compose.sh", self.archive)
                self.assertIn("must not be accessible by group or others", result.stderr)
                self.assertNotEqual(result.returncode, 0)
                self.assert_commands()


if __name__ == "__main__":
    unittest.main()
