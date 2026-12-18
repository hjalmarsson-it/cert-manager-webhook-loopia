"""Check actual saved scratch-image layers, not a container's runtime files."""

import json
import sys
import tarfile
from pathlib import PurePosixPath

EXPECTED = {"etc/ssl/certs/ca-certificates.crt", "usr/local/bin/webhook"}


def check_image(path):
    files = set()
    with tarfile.open(path, "r:*") as archive:
        manifest = json.load(archive.extractfile("manifest.json"))
        if len(manifest) != 1 or not manifest[0]["Layers"]:
            raise ValueError("Expected exactly one image with nonempty layers")
        for layer in manifest[0]["Layers"]:
            with tarfile.open(fileobj=archive.extractfile(layer), mode="r|*") as contents:
                for member in contents:
                    name = PurePosixPath(member.name)
                    if name.is_absolute() or ".." in name.parts:
                        raise ValueError(f"Unexpected layer path: {member.name}")
                    if member.isdir():
                        continue
                    if not member.isfile() or str(name) not in EXPECTED:
                        raise ValueError(f"Unexpected image entry: {member.name}")
                    if str(name) in files or member.size <= 0:
                        raise ValueError(f"Duplicate or empty image file: {member.name}")
                    files.add(str(name))
    if files != EXPECTED:
        raise ValueError(f"Missing image files: {sorted(EXPECTED - files)}")
    print("PASS: saved image contains exactly the executable and CA bundle")


if __name__ == "__main__":
    check_image(sys.argv[1])
