"""Builds small backups for the backup tests."""

import hashlib
import io
import sqlite3
import tarfile
import tempfile
from contextlib import closing
from pathlib import Path

PHOTO = "media/abcdef0123456789abcdef0123456789.webp"


def database_bytes() -> bytes:
    with tempfile.TemporaryDirectory() as directory:
        path = Path(directory) / "cookbook.db"
        with closing(sqlite3.connect(path)) as database:
            database.execute("CREATE TABLE recipes(id TEXT PRIMARY KEY)")
            database.execute("INSERT INTO recipes VALUES('soup')")
            database.commit()
        return path.read_bytes()


def checksum_list(files: dict[str, bytes]) -> bytes:
    return "".join(f"{hashlib.sha256(data).hexdigest()}  {name}\n" for name, data in files.items()).encode()


def file_entry(name: str, data: bytes) -> tuple[tarfile.TarInfo, bytes]:
    entry = tarfile.TarInfo(name)
    entry.size = len(data)
    return entry, data


def write_archive(path: Path, files: dict[str, bytes], *, checksums: bytes | None = None,
                  extra: list[tuple[tarfile.TarInfo, bytes]] | None = None) -> Path:
    """Write the files with a matching checksum list, unless a different list is given."""
    media = tarfile.TarInfo("media")
    media.type = tarfile.DIRTYPE
    listed = checksum_list(files) if checksums is None else checksums
    entries = [(media, b""), *(file_entry(*item) for item in files.items()),
               file_entry("backup-manifest.sha256", listed), *(extra or [])]
    with tarfile.open(path, mode="w:gz") as archive:
        for entry, data in entries:
            archive.addfile(entry, io.BytesIO(data))
    path.chmod(0o600)
    return path
