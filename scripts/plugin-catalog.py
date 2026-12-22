#!/usr/bin/env python3
"""Keeps catalog.json of ra5on/TitanOS-Plugins complete (docs/PLUGIN-REPO.md).

  plugin-catalog.py status  <releases.json> <release.json> <catalog.json> [--settled <minutes>]
      Compares the published sets with the catalog, without a key. Prints
      missing=<tags>  sets published after the catalog was last written that
                      it does not name, oldest first
      broken=<bool>   replacing its two files stopped halfway
      <releases.json> is the list of releases, <release.json> the release
      "catalog", both as the API gives them. --settled leaves out what
      changed in the last minutes: a signing run may still be at it.

  plugin-catalog.py current <download dir> <output dir>
      The catalog to go on from: of the pairs catalog.json and
      catalog-next.json with a trusted signature the one with the highest
      serial, written to <output dir>/catalog.json(.minisig).

  plugin-catalog.py index   <dir> <tag>
      Checks that index.json there is the signed index of the set <tag>.

A set is published before the catalog names it. When the second step failed,
no draft was left for a later run to find, and the set stayed invisible to
every NAS. Only sets newer than the catalog are ever added: one left out on
purpose, or replaced since, does not come back.
"""
import argparse
import datetime
import hashlib
import importlib.util
import json
import re
import shutil
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("sign_plugin_set", REPO / "scripts/sign-plugin-set.py")
signer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(signer)

SET = re.compile(r"(common|kernel-[0-9][0-9A-Za-z._~-]*)-([1-9][0-9]*)")
PAIRS = ("catalog.json", "catalog-next.json")
SIGNED = {"index.json", "index.json.minisig"}


def uploaded(release):
    """The complete assets of a release by name."""
    return {a["name"]: a for a in release.get("assets", []) if a.get("state", "uploaded") == "uploaded"}


def pair(assets, name):
    """The digests of a file and its signature, or None without both."""
    if name not in assets or name + ".minisig" not in assets:
        return None
    return assets[name].get("digest"), assets[name + ".minisig"].get("digest")


def broken(release):
    """The catalog is uploaded as catalog-next.json first, then as
    catalog.json: a difference between the two is a run that stopped."""
    assets = uploaded(release)
    now, following = (pair(assets, name) for name in PAIRS)
    if now is None:
        return True
    # Without the second pair: written before there was one, or stopped at
    # it, before the catalog itself was touched.
    return following is not None and None not in now + following and now != following


def written(release, content):
    """When the catalog with this content was first uploaded."""
    digest = "sha256:" + hashlib.sha256(content).hexdigest()
    assets = uploaded(release)
    same = [a["updated_at"] for name, a in assets.items() if name in PAIRS and a.get("digest") == digest]
    return min(same) if same else assets["catalog.json"]["updated_at"] if "catalog.json" in assets else ""


def missing(releases, release, content):
    catalog = json.loads(content)
    since = written(release, content)
    if not since:
        return []
    known = {}
    for entry in [catalog["common"] or {}, *catalog["kernels"]]:
        match = SET.fullmatch(entry.get("tag", ""))
        if match:
            known[match[1]] = max(known.get(match[1], 0), int(match[2]))
    newest = {}
    for item in releases:
        match = SET.fullmatch(item["tag_name"])
        # Published by hand and never signed: no set of ours.
        if not match or item["draft"] or not SIGNED <= uploaded(item).keys():
            continue
        line, number = match[1], int(match[2])
        if number > max(known.get(line, 0), newest.get(line, (0,))[0]):
            newest[line] = number, item["published_at"], item["tag_name"]
    return [tag for _, published, tag in sorted(newest.values(), key=lambda n: n[1:]) if published > since]


def status(releases, release, content, settled=0, now=None):
    if settled:
        now = now or datetime.datetime.now(datetime.timezone.utc)
        limit = (now - datetime.timedelta(minutes=settled)).strftime("%Y-%m-%dT%H:%M:%SZ")
        releases = [r for r in releases if r["draft"] or r["published_at"] <= limit]
        changing = any(a["updated_at"] > limit for a in release.get("assets", []))
        return missing(releases, release, content), broken(release) and not changing
    return missing(releases, release, content), broken(release)


def current(directory, output, keys):
    found = []
    for name in PAIRS:
        path = Path(directory) / name
        if path.is_file() and path.with_name(name + ".minisig").is_file() and signer.verified(path, keys):
            found.append((json.loads(path.read_text())["serial"], path))
    if not found:
        raise SystemExit("neither catalog.json nor catalog-next.json with a trusted signature")
    serial, path = max(found, key=lambda f: f[0])
    output = Path(output)
    output.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(path, output / "catalog.json")
    shutil.copyfile(path.with_name(path.name + ".minisig"), output / "catalog.json.minisig")
    print(f"{path.name} serial {serial}")


def check_index(directory, tag, keys):
    path = Path(directory) / "index.json"
    if not signer.verified(path, keys):
        raise SystemExit(f"{tag}: index.json has no trusted signature")
    if json.loads(path.read_text())["tag"] != tag:
        raise SystemExit(f"{tag}: index.json belongs to another set")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    p = sub.add_parser("status")
    p.add_argument("releases")
    p.add_argument("release")
    p.add_argument("catalog")
    p.add_argument("--settled", type=int, default=0)
    p = sub.add_parser("current")
    p.add_argument("directory")
    p.add_argument("output")
    p.add_argument("--keys", default=str(signer.KEYS))
    p = sub.add_parser("index")
    p.add_argument("directory")
    p.add_argument("tag")
    p.add_argument("--keys", default=str(signer.KEYS))
    args = parser.parse_args()
    if args.command == "status":
        tags, stopped = status(json.loads(Path(args.releases).read_text()), json.loads(Path(args.release).read_text()),
                               Path(args.catalog).read_bytes(), args.settled)
        print("missing=" + " ".join(tags))
        print("broken=" + str(stopped).lower())
    elif args.command == "current":
        current(args.directory, args.output, args.keys)
    else:
        check_index(args.directory, args.tag, args.keys)
    return 0


if __name__ == "__main__":
    sys.exit(main())
