"""Retain an original artifact without overwriting earlier evidence."""
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import stat
import sys
import urllib.request
import zipfile

root = Path(__file__).resolve().parent
archive = root / "native-original.zip"
url = sys.argv[1]
expected_size = int(sys.argv[2])
with urllib.request.urlopen(url, timeout=60) as response:
    fd = os.open(archive, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "wb") as output:
        while block := response.read(1024 * 1024):
            output.write(block)
assert archive.stat().st_size == expected_size
destination = root / "native"
destination.mkdir(mode=0o700)
manifest = []
with zipfile.ZipFile(archive) as source:
    entries = source.infolist()
    names = [entry.filename for entry in entries]
    assert len(names) == len(set(names))
    assert source.testzip() is None
    for entry in entries:
        path = PurePosixPath(entry.filename)
        assert not path.is_absolute() and ".." not in path.parts
        assert "\\" not in entry.filename
        assert not stat.S_ISLNK(entry.external_attr >> 16)
        target = destination.joinpath(*path.parts)
        if entry.is_dir():
            target.mkdir(mode=0o700, parents=True, exist_ok=True)
            continue
        target.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        data = source.read(entry)
        fd = os.open(target, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "wb") as output:
            output.write(data)
        assert target.read_bytes() == data
        assert stat.S_IMODE(target.stat().st_mode) == 0o600
        manifest.append({"path": entry.filename, "bytes": len(data), "sha256": hashlib.sha256(data).hexdigest()})
(root / "native-evidence-manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
print(json.dumps({"archive_bytes": archive.stat().st_size, "archive_sha256": hashlib.sha256(archive.read_bytes()).hexdigest(), "unique_crc_members": len(entries), "extracted_files": len(manifest)}))
