import tarfile
import tempfile
import unittest
from pathlib import Path

from backup_fixture import PHOTO, checksum_list, database_bytes, file_entry, write_archive
from validate_backup import BackupValidationError, validate_backup


class BackupValidationTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name) / "backup.tar.gz"
        self.files = {"cookbook.db": database_bytes(), PHOTO: b"photo"}

    def assert_refused(self, reason):
        with self.assertRaisesRegex(BackupValidationError, reason):
            validate_backup(self.path)

    def test_accepts_a_complete_backup(self):
        validate_backup(write_archive(self.path, self.files))

    def test_refuses_a_file_that_changed_after_the_backup(self):
        recorded = checksum_list(self.files)
        write_archive(self.path, {**self.files, PHOTO: b"other"}, checksums=recorded)
        self.assert_refused("damaged: media/")

    def test_refuses_a_missing_or_unlisted_photo(self):
        recorded = checksum_list(self.files)
        write_archive(self.path, {"cookbook.db": self.files["cookbook.db"]}, checksums=recorded)
        self.assert_refused("do not match")
        write_archive(self.path, self.files, checksums=checksum_list({"cookbook.db": self.files["cookbook.db"]}))
        self.assert_refused("do not match")

    def test_refuses_an_archive_without_a_database(self):
        write_archive(self.path, {PHOTO: b"photo"})
        self.assert_refused("must contain the database")

    def test_refuses_a_database_that_cannot_be_read(self):
        write_archive(self.path, {"cookbook.db": b"not a database" * 100})
        self.assert_refused("database cannot be read")

    def test_refuses_a_half_written_archive(self):
        write_archive(self.path, self.files)
        self.path.write_bytes(self.path.read_bytes()[:-40])
        self.assert_refused("not a readable archive")

    def test_refuses_entries_that_could_write_outside_the_data_or_were_never_backed_up(self):
        link = tarfile.TarInfo("media/00000000000000000000000000000000.webp")
        link.type = tarfile.SYMTYPE
        link.linkname = "/etc/passwd"
        for entry in (file_entry("../escape", b"x"), file_entry("/etc/passwd", b"x"), (link, b""),
                      file_entry("media/notes.txt", b"x"), file_entry("secrets/key.pem", b"x")):
            with self.subTest(entry[0].name):
                write_archive(self.path, self.files, extra=[entry])
                self.assert_refused("unexpected entry")

    def test_refuses_the_same_file_twice(self):
        write_archive(self.path, self.files, extra=[file_entry("cookbook.db", b"other")])
        self.assert_refused("same file twice")


if __name__ == "__main__":
    unittest.main()
