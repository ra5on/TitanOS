#!/usr/bin/env python3
"""The manifest of one Nod version for the Nod channel of TitanOS (docs/NOD.md).

nod-images.yml writes it after the probe passed; its publish job signs it
with minisign (key NOD_MINISIGN_SECRET_KEY) and puts it into the releases
nod-v<version> and nod-stable. titand reads only signed manifests
(backend/internal/nod/channel.go): the version, the three image digests,
the oldest TitanOS that runs it, and the inventory of what the images hold
(counts and the SHA-256 of the package lists and the license list that lie
beside it in the release).

  python3 scripts/nod/manifest.py --version 0.10.11 --tag nod-v0.10.11 \\
      --commit <sha> --server <ref@sha256> --browser <ref@sha256> \\
      --workspace <ref@sha256> --min-titanos 1.98.0 \\
      --packages out/nod/packages --licenses out/nod/nod-licenses.json \\
      --out out/nod/nod-manifest.json
"""

import argparse
import datetime
import hashlib
import json
import re
import sys
from pathlib import Path

REF = re.compile(r"^ghcr\.io/ra5on/titanos-nod-(server|browser|workspace)@sha256:[0-9a-f]{64}$")
VERSION = re.compile(r"^[0-9]+\.[0-9]+\.[0-9]+$")


def lines(path):
    if not path.exists():
        return 0
    return sum(1 for line in path.read_text().splitlines() if line.strip())


def sha256(path):
    return hashlib.sha256(path.read_bytes()).hexdigest() if path.exists() else ""


def main(argv=None):
    p = argparse.ArgumentParser()
    for name in ("version", "tag", "commit", "server", "browser", "workspace", "min-titanos", "packages", "licenses", "out"):
        p.add_argument("--" + name, required=True)
    a = p.parse_args(argv)
    if not VERSION.match(a.version) or a.tag != "nod-v" + a.version:
        sys.exit(f"bad version or tag: {a.version} {a.tag}")
    if not VERSION.match(a.min_titanos):
        sys.exit(f"bad minimum TitanOS: {a.min_titanos}")
    images = {"server": a.server, "browser": a.browser, "workspace": a.workspace}
    for part, ref in images.items():
        m = REF.match(ref)
        if not m or m.group(1) != part:
            sys.exit(f"bad image reference for {part}: {ref}")
    packages = Path(a.packages)
    archive = packages.parent / "nod-packages.tar.gz"
    licenses = Path(a.licenses)
    manifest = {
        "schema": 1,
        # Only a Nod manifest: a signed TitanOS manifest is never one.
        "kind": "titanos-nod",
        "version": a.version,
        "tag": a.tag,
        "commit": a.commit,
        "minTitanOS": a.min_titanos,
        "published": datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z"),
        "images": images,
        "inventory": {
            "debian": sum(lines(f) for f in packages.glob("debian-*.txt")),
            "npm": sum(lines(f) for f in packages.glob("npm-*.txt")),
            "python": sum(lines(f) for f in packages.glob("python-*.txt")),
            "packages": {"asset": "nod-packages.tar.gz", "sha256": sha256(archive)},
            "licenses": {"asset": "nod-licenses.json", "sha256": sha256(licenses)},
        },
    }
    Path(a.out).write_text(json.dumps(manifest, indent=2) + "\n")


if __name__ == "__main__":
    main()
