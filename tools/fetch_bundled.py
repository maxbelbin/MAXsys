#!/usr/bin/env python3
"""Restore the verified offline packages for this source version from GitHub."""

import hashlib
import json
import os
from pathlib import Path
import tempfile
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parents[1] / "cmd" / "maxsys" / "bundled"
RELEASE = "https://github.com/maxbelbin/MAXsys/releases/download/v1.1.0/"
MAX_BYTES = 64 << 20


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def fetch(entry):
    path = ROOT / entry["package"]
    wanted = entry["sha256"]
    if path.exists() and digest(path) == wanted:
        return
    path.parent.mkdir(parents=True, exist_ok=True)
    request = Request(RELEASE + path.name, headers={"User-Agent": "MAXsys-Build"})
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as temporary:
        stage = Path(temporary.name)
        try:
            with urlopen(request, timeout=45) as response:
                size = 0
                while chunk := response.read(1 << 20):
                    size += len(chunk)
                    if size > MAX_BYTES:
                        raise ValueError(f"{path.name} exceeds the bundle size limit")
                    temporary.write(chunk)
            temporary.close()
            if digest(stage) != wanted:
                raise ValueError(f"{path.name} does not match the pinned SHA-256")
            os.replace(stage, path)
        finally:
            stage.unlink(missing_ok=True)
    print(f"Restored {path.name}")


def main():
    entries = json.loads((ROOT / "catalog.json").read_text(encoding="utf-8"))
    for entry in entries:
        fetch(entry)


if __name__ == "__main__":
    main()
