#!/usr/bin/env python3
"""Security releases without the owner (docs/AUTOPILOT.md).

plan     For the nightly autopilot: is a security release possible now, and
         under which tag? It is cut from the latest published release, as
         the next free version (from 0.72: the next minor version, x.y.0;
         before: the next patch). Prints action=tag|wait and, for tag,
         tag=v<x.y.z> and from=v<latest>; reason= says why.
guard    For the release workflow: may this tag be published without the
         owner? Only when its commit is a direct child of a published
         release tag, the version follows that release (from 0.72 a later
         minor version with patch 0, before a later patch) and the
         commit changes build/debian-security.txt alone. Prints
         autopilot=true|false and basis=<the release it was cut from>. The
         tag message plays no part.
verify   For the release workflow, after the build: every update listed in
         build/debian-security.txt is in the built image, at that version or
         newer. Otherwise the next night would find it again and cut the
         same release once more.
pending  For the plugin signing: the autopilot tag that waits for its
         release, if any. Prints pending=<tag> or pending=.
publishable
         For the release workflow, before the build, before signing and right
         before a release goes public: is the release this tag was built
         against (--basis) still the newest one, and is the own number above
         it? Otherwise it would take the packages or changes of the release
         in between back (1.97 did that to 1.96). Exits 1 with what to do.

A tag of the autopilot whose parent is no longer the newest release is stale:
it can not be published any more, so neither plan nor pending wait for it.

Usage:
  autopilot.py plan --latest <version> [--source URL]
  autopilot.py guard <version> [--source URL]
  autopilot.py pending [--source URL]
  autopilot.py verify <list> <components.json> [<components.json of the image with the newer kernel>]
  autopilot.py publishable <version> --basis <version> [--autopilot true|false] [--repo OWNER/NAME]
"""
import argparse
import http.client
import json
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request

STABLE = re.compile(r"v?([0-9]+)\.([0-9]+)\.([0-9]+)")
ANY = re.compile(r"v([0-9]+)\.([0-9]+)\.([0-9]+)(?:-[a-z0-9.]+)?")
# The subject of every tag the autopilot cuts; it opens the changelog too.
MARKER = "(Autopilot)"
MARKER_FILE = "build/debian-security.txt"
# A tag of the owner newer than the latest release is a release on its way
# (approval, plugin sets). The autopilot waits for it this long.
OWNER_GRACE = 3 * 24 * 3600
REPOSITORY = "ra5on/TitanOS"


def stable(version):
    match = STABLE.fullmatch(version)
    return tuple(int(p) for p in match.groups()) if match else None


def numbers(tag):
    match = ANY.fullmatch(tag)
    return tuple(int(p) for p in match.groups()) if match else None


def git(*args):
    return subprocess.run(["git", *args], check=True, capture_output=True, text=True).stdout


def head_change():
    """The paths the commit of the tag changed. A rename lists both of its
    paths: with git's rename detection a file moved to the marker's name
    showed as a change to the marker alone."""
    return git("diff", "--name-only", "--no-renames", "HEAD^", "HEAD").split()


def published(source, tag, attempts=4, pause=10):
    """Whether a release of this tag has a manifest, i.e. was published.
    A server error (5xx), a connection that fails or breaks off in the
    middle, or a timeout is tried again (B-11); a 404 answers at once, any
    other answer of the server raises as before."""
    url = f"{source}/releases/download/{tag}/manifest.json"
    for attempt in range(1, attempts + 1):
        try:
            with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "TitanOS autopilot"}), timeout=60) as response:
                json.load(response)
                return True
        except urllib.error.HTTPError as error:
            if error.code == 404:
                return False
            if error.code < 500 or attempt == attempts:
                raise
            error.close()  # the answer's connection; it is not read
            failure = error
        except (urllib.error.URLError, http.client.IncompleteRead, ConnectionError, TimeoutError) as error:
            if attempt == attempts:
                raise
            failure = error
        print(f"{url}: try {attempt} failed ({failure!r}), again in {pause * attempt} s", file=sys.stderr, flush=True)
        time.sleep(pause * attempt)


def local_tags():
    """[(tag, created unix time, subject)] of all v* tags."""
    out = git("for-each-ref", "refs/tags/v*", "--format=%(refname:short)%09%(creatordate:unix)%09%(contents:subject)")
    tags = []
    for line in out.splitlines():
        name, created, subject = (line.split("\t") + ["", ""])[:3]
        tags.append((name, int(created or 0), subject))
    return tags


# Versions are two-part from here on (owner, 9 Nov 2026): 0.72, 0.73 …,
# written x.y.0 in tags and manifests.
TWO_PART = (0, 72, 0)
# Versions are shown as x.xx from 1.00 on (owner 16 Nov 2026): the second
# number never goes past 99; the release after x.99 is the next major one.
MAX_MINOR = 99


def follows(own, release):
    """Whether version own may be the autopilot's release on top of release:
    up to 0.71 a later patch of the same minor version; from 0.72 a later
    minor version of the same major one, with patch 0."""
    if release >= own:
        return False
    if own >= TWO_PART:
        if own[0] == release[0] + 1:
            # x.xx (owner 16 Nov 2026): after 0.99/0.100 comes 1.0.0, after
            # 1.99 comes 2.0.0.
            return own[1:] == (0, 0) and release[1] >= MAX_MINOR
        return own[0] == release[0] and own[2] == 0
    return own[:2] == release[:2]


def after(version):
    """The version that follows, as numbers: x.99 is the last of its major."""
    major, minor, _ = stable(version)
    return (major + 1, 0, 0) if minor >= MAX_MINOR else (major, minor + 1, 0)


def based_on(tag):
    """The tags on the parent of a tag's commit: for a tag of the autopilot
    the release it was cut from."""
    parents = git("rev-list", "--parents", "-n", "1", f"{tag}^{{commit}}").split()[1:]
    return git("tag", "--points-at", parents[0]).split() if len(parents) == 1 else []


def plan(latest, tags, is_published, now, based_on=None):
    """Returns (action, tag, reason). based_on tells the tags on the parent
    commit of a tag (without it no tag counts as stale)."""
    own = stable(latest)
    if own is None:
        return "wait", "", f"the latest release {latest} is not a stable version"
    later = [(name, created, subject) for name, created, subject in tags
             if numbers(name) and numbers(name) > own and not is_published(name)]
    for name, created, subject in sorted(later, key=lambda t: numbers(t[0])):
        if MARKER in subject:
            if based_on and f"v{latest}" not in based_on(name):
                continue  # stale: cut from an older release, publishable refuses it
            # Building, waiting for its plugin set, or failed (an issue says so).
            return "wait", "", f"{name} of the autopilot is not published yet"
        if now - created < OWNER_GRACE:
            return "wait", "", f"{name} of the owner is on its way"
    taken = {numbers(name)[:3] for name, _, _ in tags if numbers(name)}
    major, minor, patch = own
    if own >= TWO_PART:
        # From 0.72 every release raises the second number, a security
        # release too: after 0.74 comes 0.75, never 0.74.1 (docs/RELEASING.md).
        # From 1.00 on two digits (x.xx): after x.99 comes the next major one.
        # Above every tag of this major version, not into the first hole: the
        # number of a waiting release of the owner lies below its own content
        # then (2.3 beside a waiting 2.4), and it could still come out after it.
        highest = max([n for n in taken if n[0] == major and n >= own] + [own])
        number = after("%d.%d.%d" % highest)
        if number in taken or not follows(number, own):
            blocking = "v%d.%d.%d" % (number if number in taken else highest)
            return "wait", "", f"no free version after {latest}: {blocking} is taken; the owner has to release or delete it"
        return "tag", "v%d.%d.%d" % number, f"next version after {latest} above every tag"
    patch += 1
    while (major, minor, patch) in taken:
        patch += 1
    return "tag", f"v{major}.{minor}.{patch}", f"next free patch after {latest}"


def pending(tags, is_published, based_on=None):
    """The newest autopilot tag without a published release, or "". A stale
    one (see plan) is not on its way any more."""
    ours = [name for name, _, subject in tags if MARKER in subject and stable(name)]
    for name in sorted(ours, key=stable, reverse=True):
        if is_published(name):
            return ""
        # A tag of the autopilot that never came out and was overtaken by a
        # later release is not on its way any more: nothing waits for it, and
        # plugin sets must not be signed in its name without approval.
        later = [other for other, _, _ in tags if stable(other) and stable(other) > stable(name)]
        if any(is_published(other) for other in sorted(later, key=stable, reverse=True)):
            return ""
        if based_on and newest_tag([t for t in tags if t[0] != name], is_published) not in based_on(name):
            return ""
        return name
    return ""


def newest_tag(tags, is_published):
    """The highest stable tag that was published, or ""."""
    names = sorted((name for name, _, _ in tags if stable(name)), key=stable, reverse=True)
    return next((name for name in names if is_published(name)), "")


LISTED = re.compile(r"([a-z0-9][a-z0-9.+-]*): (\S+) -> (\S+)")


def listed(text):
    """The updates of build/debian-security.txt: (default, newer kernel),
    each [(name, version)]."""
    base, variant = [], []
    current = base
    for line in text.splitlines():
        if line.startswith("Image with the newer kernel"):
            current = variant
            continue
        match = LISTED.fullmatch(line.strip())
        if match:
            current.append((match[1], match[3]))
    return base, variant


def missing(updates, components, at_least):
    """Updates the image does not have: [(name, wanted, found or None)]."""
    have = {c["name"]: c["version"] for c in components if c.get("ecosystem") == "Debian"}
    return [(name, version, have.get(name)) for name, version in updates
            if name not in have or not at_least(have[name], version)]


def dpkg_at_least(a, b):
    return subprocess.run(["dpkg", "--compare-versions", a, "ge", b]).returncode == 0


def guard(version, head_parents, parent_tags, changed, is_published):
    """Returns (allowed, reason, the release it was cut from). parent_tags are
    the tags on the parent commit."""
    own = stable(version)
    if own is None:
        return False, "not a stable version", ""
    if len(head_parents) != 1:
        return False, "the commit is not a plain child of one release", ""
    releases = [t for t in parent_tags if stable(t) and follows(own, stable(t))]
    release = next((t for t in sorted(releases, key=stable, reverse=True) if is_published(t)), None)
    if release is None:
        return False, "the parent commit is no published release this version may follow", ""
    if changed != [MARKER_FILE]:
        return False, f"changed since {release}: " + ", ".join(changed[:10] or ["nothing"]), ""
    return True, f"only {MARKER_FILE} changed since {release}", release


# What may still be published ------------------------------------------------

def gh(*args):
    return subprocess.run(["gh", *args], check=True, capture_output=True, text=True).stdout


def releases_of(repo):
    out = gh("api", "--paginate", f"repos/{repo}/releases?per_page=100", "--jq", ".[] | {tag_name, draft, prerelease}")
    return [json.loads(line) for line in out.splitlines()]


def newest_release(releases, attempts=4, pause=10):
    """The highest published stable version, "" when there is none. Asks the
    API, not the download address, which may lag behind. Without an answer it
    ends the program: nothing goes out on a guess."""
    for attempt in range(1, attempts + 1):
        try:
            found = [r["tag_name"] for r in releases() if not r["draft"] and not r["prerelease"]
                     and r["tag_name"].startswith("v") and stable(r["tag_name"])]
            return max(found, key=stable)[1:] if found else ""
        except (subprocess.CalledProcessError, ValueError, KeyError) as error:
            detail = (getattr(error, "stderr", "") or str(error)).strip()
            print(f"releases: try {attempt} failed ({detail})", file=sys.stderr, flush=True)
            time.sleep(pause * attempt if attempt < attempts else 0)
    raise SystemExit("Die Releases auf GitHub waren nicht lesbar; ohne sie wird nichts veröffentlicht. "
                     "Später „Re-run failed jobs“ wählen.")


def publishable(version, basis, newest, security=False):
    """Why this version must not be published, with what to do, or "".
    basis is the newest release when it was built (for a security release the
    one it was cut from), newest the newest one now."""
    own = stable(version)
    if own is None:
        return ""  # a pre-release never becomes the newest, no NAS updates to it
    if newest and own == stable(newest):
        return f"v{version} ist schon veröffentlicht. Es gibt nichts zu tun."
    reasons = []
    if newest != basis:
        reasons.append(f"v{version} wurde auf Grundlage von {'v' + basis if basis else 'keinem Release'} gebaut, "
                       f"das neueste Release ist jetzt aber {'v' + newest if newest else 'nicht mehr auffindbar'}")
    if newest and own < stable(newest):
        reasons.append(f"die Nummer {version} liegt unter dem neuesten Release v{newest}")
    if not reasons:
        return ""
    text = "; ".join(reasons)
    text = (f"Nicht veröffentlicht: {text}. Dieses Release nähme den NAS neuere Pakete oder Änderungen wieder weg. ")
    if security:
        return text + ("Zu tun ist nichts: Der Autopilot schneidet in der nächsten Nacht ein neues Sicherheitsupdate auf dem "
                       f"neuesten Release. Der Tag v{version} kann gelöscht werden.")
    if not newest:
        return text + "Prüfe die Release-Seite, bevor du es noch einmal versuchst."
    number = "v%d.%d.%d" % max(after(newest), after(version) if own > stable(newest) else (0, 0, 0))
    return text + (f"Was zu tun ist: denselben Stand mit einer neuen Nummer neu taggen (mindestens {number}), dann baut der "
                   f"Workflow ihn auf Grundlage von v{newest}. Danach den Tag v{version} und seinen Entwurf löschen.")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    p = sub.add_parser("plan")
    p.add_argument("--latest", required=True)
    p.add_argument("--source", default="https://github.com/ra5on/TitanOS")
    g = sub.add_parser("guard")
    g.add_argument("version")
    g.add_argument("--source", default="https://github.com/ra5on/TitanOS")
    w = sub.add_parser("pending")
    w.add_argument("--source", default="https://github.com/ra5on/TitanOS")
    u = sub.add_parser("publishable")
    u.add_argument("version")
    u.add_argument("--basis", required=True)
    u.add_argument("--autopilot", choices=("true", "false"), default="false")
    u.add_argument("--repo", default=REPOSITORY)
    v = sub.add_parser("verify")
    v.add_argument("list")
    v.add_argument("components")
    v.add_argument("components_new", nargs="?")
    args = parser.parse_args()
    if args.command == "verify":
        base, variant = listed(open(args.list, encoding="utf-8").read())
        if variant and not args.components_new:
            raise SystemExit("updates for the image with the newer kernel, but no such image")
        wrong = missing(base, json.load(open(args.components, encoding="utf-8")), dpkg_at_least)
        if variant:
            wrong += missing(variant, json.load(open(args.components_new, encoding="utf-8")), dpkg_at_least)
        for name, wanted, found in wrong:
            print(f"{name}: wanted {wanted}, the image has {found or 'nothing'}", file=sys.stderr)
        if wrong:
            raise SystemExit("the image lacks listed updates; publishing it would repeat the release every night")
        print(f"all {len(base) + len(variant)} listed updates are in the image")
        return
    if args.command == "publishable":
        newest = newest_release(lambda: releases_of(args.repo))
        reason = publishable(args.version, args.basis, newest, args.autopilot == "true")
        if reason:
            print(f"::error title=Release v{args.version}::{reason}")
            raise SystemExit(1)
        print(f"v{args.version} may be published: v{newest} is the newest release, as when it was built")
        return
    source = args.source.rstrip("/")
    check = lambda tag: published(source, tag)  # noqa: E731
    if args.command == "plan":
        action, tag, reason = plan(args.latest, local_tags(), check, time.time(), based_on)
        print(f"{action}: {reason}", file=sys.stderr)
        print(f"action={action}")
        print(f"tag={tag}")
        print(f"from=v{args.latest}")
        print(f"reason={reason}")
        return
    if args.command == "pending":
        print(f"pending={pending(local_tags(), check, based_on)}")
        return
    parents = git("rev-list", "--parents", "-n", "1", "HEAD").split()[1:]
    parent_tags = git("tag", "--points-at", parents[0]).split() if len(parents) == 1 else []
    changed = head_change() if len(parents) == 1 else []
    allowed, reason, release = guard(args.version, parents, parent_tags, changed, check)
    print(f"autopilot {'allowed' if allowed else 'not allowed'}: {reason}", file=sys.stderr)
    print(f"autopilot={'true' if allowed else 'false'}")
    print(f"basis={release[1:]}")


if __name__ == "__main__":
    main()
