#!/usr/bin/env python3
"""Build the embedded catalog from the installable builds in the release input folder."""

import argparse
import hashlib
import json
from pathlib import Path, PurePosixPath
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

ROOT = Path(__file__).resolve().parents[1]
MANIFEST_FIELDS = ("id", "name", "category", "description", "version", "hint", "mode", "state", "notes", "keywords", "hidden")


def package_files(spec, source):
    if spec.get("sha256"):
        with source.open("rb") as stream:
            actual = hashlib.file_digest(stream, "sha256").hexdigest()
        if actual != spec["sha256"]:
            raise ValueError(f"{source.name} does not match its release SHA-256")
    if source.suffix.lower() != ".zip":
        return {spec["destination"]: source.read_bytes()}

    with ZipFile(source) as original:
        entries = {dest: original.read(name) for name, dest in spec.get("extras", {}).items()}
        prefix = spec.get("prefix")
        if prefix:
            for member in original.infolist():
                if member.is_dir() or not member.filename.startswith(prefix):
                    continue
                relative = member.filename.removeprefix(prefix)
                target = spec["destination"] + relative
                if target in entries:
                    raise ValueError(f"Duplicate package member {target}")
                entries[target] = original.read(member)
        return entries


def validate(id, entries, delegated):
    if not entries:
        raise ValueError(f"No files were selected for {id}")
    for path, data in entries.items():
        parts = PurePosixPath(path).parts
        if not parts or path.startswith("/") or ".." in parts or "\\" in path or ":" in path:
            raise ValueError(f"Invalid package path {path}")
        if not delegated and parts[0] != "Plugins":
            raise ValueError(f"Plugin member outside Plugins: {path}")
        if path.lower().endswith((".dll", ".exe")) and data[:2] != b"MZ":
            raise ValueError(f"Invalid PE header in {path}")
    if len({path.casefold() for path in entries}) != len(entries):
        raise ValueError(f"Duplicate Windows path in {id}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("input", type=Path, help="directory of verified original release files")
    parser.add_argument("--out", type=Path, default=ROOT / "cmd" / "maxsys" / "bundled")
    args = parser.parse_args()
    specs = json.loads((ROOT / "tools" / "catalog.json").read_text(encoding="utf-8"))
    packages = args.out / "packages"
    packages.mkdir(parents=True, exist_ok=True)
    catalog = []
    for spec in specs:
        entry = {field: spec[field] for field in MANIFEST_FIELDS if field in spec}
        source = args.input / spec["source"]
        if not source.is_file():
            raise FileNotFoundError(f"Missing {source}. Add the original release before building MAXsys.")
        files = package_files(spec, source)
        for target, (archive, member) in spec.get("notices", {}).items():
            with ZipFile(args.input / archive) as original:
                files[target] = original.read(member)
        validate(spec["id"], files, spec.get("mode"))
        entry["package"] = f"packages/{spec['id']}.zip"
        entry["files"] = sorted(files)
        with ZipFile(args.out / entry["package"], "w", compression=ZIP_DEFLATED) as package:
            for name in entry["files"]:
                item = ZipInfo(name)
                item.compress_type = ZIP_DEFLATED
                package.writestr(item, files[name])
        with (args.out / entry["package"]).open("rb") as stream:
            entry["sha256"] = hashlib.file_digest(stream, "sha256").hexdigest()
        catalog.append(entry)
        print(f"{entry['name']} {entry['version']} ({len(files)} files)")

    (args.out / "catalog.json").write_text(json.dumps(catalog, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
