#!/usr/bin/env python3
"""Check that a Cookbook backup is complete and undamaged before anything is replaced with it."""

import argparse
import hashlib
import re
import shutil
import sqlite3
import tarfile
import tempfile
from contextlib import closing
from pathlib import Path

CHECKSUMS = "backup-manifest.sha256"
_DATABASE_FILES = ("cookbook.db", "cookbook.db-wal", "cookbook.db-journal")
_PHOTO = re.compile(r"media/[0-9a-fA-F]{32}\.(?:jpg|png|webp)")
_CHECKSUM_LINE = re.compile(r"([0-9a-f]{64})  (\S+)")


class BackupValidationError(ValueError):
    """The archive is incomplete, damaged, or holds something a backup never does."""


def _files(archive: tarfile.TarFile) -> dict[str, tarfile.TarInfo]:
    """List the archive's files, refusing any name the backup script would not have written."""
    files: dict[str, tarfile.TarInfo] = {}
    has_media_directory = False
    for member in archive.getmembers():
        if member.isdir() and member.name == "media":
            has_media_directory = True
            continue
        expected = member.name in (CHECKSUMS, *_DATABASE_FILES) or _PHOTO.fullmatch(member.name)
        if not member.isfile() or not expected:
            raise BackupValidationError(f"backup contains an unexpected entry: {member.name}")
        if member.name in files:
            raise BackupValidationError(f"backup contains the same file twice: {member.name}")
        files[member.name] = member
    if "cookbook.db" not in files or not has_media_directory:
        raise BackupValidationError("backup must contain the database and the media directory")
    if CHECKSUMS not in files:
        raise BackupValidationError("backup has no list of checksums")
    return files


def _sha256(stream) -> str:
    digest = hashlib.sha256()
    while chunk := stream.read(1 << 20):
        digest.update(chunk)
    return digest.hexdigest()


def _check_checksums(archive: tarfile.TarFile, files: dict[str, tarfile.TarInfo]) -> None:
    recorded: dict[str, str] = {}
    for line in archive.extractfile(files[CHECKSUMS]).read().decode("utf-8", "replace").splitlines():
        match = _CHECKSUM_LINE.fullmatch(line)
        if match is None or match[2] in recorded:
            raise BackupValidationError("backup's list of checksums is malformed")
        recorded[match[2]] = match[1]
    if recorded.keys() != files.keys() - {CHECKSUMS}:
        raise BackupValidationError("backup's files do not match its list of checksums")
    for name, checksum in recorded.items():
        if _sha256(archive.extractfile(files[name])) != checksum:
            raise BackupValidationError(f"backup file is damaged: {name}")


def _check_database(archive: tarfile.TarFile, files: dict[str, tarfile.TarInfo]) -> None:
    with tempfile.TemporaryDirectory(prefix="cookbook-backup-check-") as directory:
        for name in _DATABASE_FILES:
            if name in files:
                with (Path(directory) / name).open("wb") as output:
                    shutil.copyfileobj(archive.extractfile(files[name]), output)
        try:
            with closing(sqlite3.connect(Path(directory) / "cookbook.db")) as database:
                result = database.execute("PRAGMA quick_check").fetchone()[0]
                database.execute("SELECT 1 FROM recipes LIMIT 1")
        except sqlite3.Error as error:
            raise BackupValidationError(f"backup database cannot be read: {error}") from error
    if result != "ok":
        raise BackupValidationError(f"backup database is damaged: {result}")


def validate_backup(path: Path) -> None:
    try:
        with tarfile.open(path, mode="r:gz") as archive:
            files = _files(archive)
            _check_checksums(archive, files)
            _check_database(archive, files)
    except (OSError, EOFError, tarfile.TarError) as error:
        raise BackupValidationError(f"backup is not a readable archive: {error}") from error


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    try:
        validate_backup(parser.parse_args().archive)
    except BackupValidationError as error:
        parser.exit(1, f"{error}\n")
