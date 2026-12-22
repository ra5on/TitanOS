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
left-behind
         For the tag message of the autopilot: the finished changes of the
         owner that a release on top of --latest does not have.
owner-waiting
         For the nightly autopilot: one issue about release tags of the owner
         that wait – run, end of the grace, build artifact, changes. It is
         kept up to date, commented shortly before the grace ends and when a
         tag is overtaken, and closed when nothing waits any more.

A tag of the autopilot whose parent is no longer the newest release is stale:
it can not be published any more, so neither plan nor pending wait for it.

Usage:
  autopilot.py plan --latest <version> [--source URL]
  autopilot.py guard <version> [--source URL]
  autopilot.py pending [--source URL]
  autopilot.py verify <list> <components.json> [<components.json of the image with the newer kernel>]
  autopilot.py publishable <version> --basis <version> [--autopilot true|false] [--repo OWNER/NAME]
  autopilot.py left-behind --latest <version> [--source URL]
  autopilot.py owner-waiting [--run URL] [--off] [--dry-run] [--repo OWNER/NAME] [--source URL]
"""
import argparse
import datetime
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
# How long before the end of that grace the owner is told: the autopilot looks
# once a night, and GitHub starts a scheduled run up to a few hours late.
WARNING = 30 * 3600
# The history was rewritten once: no later release contains the tags before
# this one, though their work went on. They never count as waiting.
REWRITTEN = (0, 24, 0)
# The label of the issue about waiting releases (command owner-waiting).
WAITING_LABEL = "autopilot-wartet"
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


# Releases of the owner that wait ---------------------------------------------

def contains(release, tag):
    """Whether the commit of tag is part of release."""
    result = subprocess.run(["git", "merge-base", "--is-ancestor", f"{tag}^{{commit}}", f"{release}^{{commit}}"],
                            capture_output=True, text=True)
    if result.returncode > 1:
        raise RuntimeError(f"git merge-base {tag} {release}: {result.stderr.strip()}")
    return result.returncode == 0


def waiting(tags, newest, is_published, contains):
    """The tags of the owner that never came out and are not part of the
    newest release either, whatever their number."""
    return sorted((t for t in tags if numbers(t[0]) and numbers(t[0]) >= REWRITTEN and MARKER not in t[2]
                   and not contains(newest, t[0]) and not is_published(t[0])), key=lambda t: numbers(t[0]))


MERGE = re.compile(r"Merge pull request (#[0-9]+) from \S+")


def changes(since, tag):
    """What tag has and since does not: a line for each merged pull request
    or commit of the main line, newest first."""
    out = git("log", "--first-parent", "--format=%s%x1f%b%x1e", f"{since}..{tag}")
    lines = []
    for entry in out.split("\x1e"):
        subject, _, body = entry.strip().partition("\x1f")
        if not subject:
            continue
        merge = MERGE.fullmatch(subject)
        title = next((line.strip() for line in body.splitlines() if line.strip()), "")
        lines.append(f"{title} ({merge[1]})" if merge and title else subject)
    return lines


def bullets(lines, limit=40):
    """A Markdown list. "@" gets a break behind it: a title in an issue must
    not call anyone."""
    shown = [f"- {line.replace('@', '@' + chr(0x200b))}" for line in lines[:limit]]
    return "\n".join(shown + ([f"- und {len(lines) - limit} weitere"] if len(lines) > limit else []))


def shown_version(tag):
    major, minor, patch = numbers(tag)[:3]
    if patch or (major, minor) < (0, 72):
        return f"{major}.{minor}.{patch}"
    return f"{major}.{minor}" if major == 0 else f"{major}.{minor:02d}"


def left_behind(tags, newest, is_published):
    """The part of the tag message (the changelog on every NAS) about what
    the security release does not bring, or ""."""
    parts = []
    for name, _, _ in waiting(tags, newest, is_published, contains):
        parts.append(f"**Noch nicht enthalten:** TitanOS {shown_version(name)} ist fertig, aber noch nicht veröffentlicht. "
                     f"Diese Änderungen kommen mit einem späteren Release:\n\n{bullets(changes(newest, name))}\n")
    return "\n".join(parts)


def day(stamp):
    return datetime.datetime.fromtimestamp(stamp, datetime.timezone.utc).strftime("%d.%m.%Y %H:%M UTC")


def names_marker(tags):
    """The hidden first line of the issue: which tags it is about."""
    return f"<!-- {WAITING_LABEL}: {' '.join(tags)} -->\n"


STATES = {"waiting": "gebaut, wartet auf deine Freigabe", "in_progress": "baut noch", "queued": "baut noch",
          "failure": "gescheitert oder abgelehnt", "cancelled": "abgebrochen", "timed_out": "abgelaufen"}


def waiting_report(items, latest, following, now, night, on=True):
    """The issue about the waiting releases: {title, tags, body, comments}.
    Every comment comes with a hidden marker, so it is written once only."""
    tags = [i["tag"] for i in items]
    body = [names_marker(tags) + "Ein Release von dir ist getaggt, aber nicht veröffentlicht. Sicherheitsupdates des Autopiloten bauen "
            f"auf dem neuesten Release ({latest}) auf und enthalten seine Änderungen nicht."]
    comments = []
    for item in items:
        tag, deadline = item["tag"], item["created"] + OWNER_GRACE
        run, expires, overtaken = item["run"], item["expires"], item["overtaken"]
        what = bullets(item["changes"])
        expired = expires is not None and expires <= now
        lines = [f"### {tag}: {item['subject'].replace('@', '@' + chr(0x200b))}", ""]
        if run:
            state = STATES.get(run["conclusion"] or run["status"], run["conclusion"] or run["status"])
            lines.append(f"- **Lauf:** {run['url']} ({state})")
        else:
            lines.append("- **Lauf:** keiner gefunden")
        if not on:
            lines.append("- **Frist:** keine, der Autopilot ist aus (`AUTOPILOT`)")
        elif not following:
            lines.append("- **Frist:** keine. Über diesem Tag ist keine Nummer für ein Sicherheitsupdate frei: **Bis du ihn veröffentlichst "
                         "oder löschst, erscheint keines.**")
        elif now < deadline:
            lines.append(f"- **Frist:** {day(deadline)}. Bis dahin wartet der Autopilot; danach bringt er Debian-Updates als {following} "
                         "ohne diese Änderungen heraus.")
        else:
            lines.append(f"- **Frist:** abgelaufen am {day(deadline)}. Das nächste Sicherheitsupdate ({following}) wartet nicht mehr.")
        if expired:
            lines.append("- **Build-Artefakt:** abgelaufen. Der Lauf lässt sich nicht mehr veröffentlichen, nur neu bauen.")
        elif expires is not None:
            lines.append(f"- **Build-Artefakt:** aufbewahrt bis {day(expires)}")
        else:
            lines.append("- **Build-Artefakt:** keines gefunden")
        if overtaken:
            lines.append(f"- **Überholt von:** {', '.join(overtaken)}")
        lines += ["", f"Änderungen, die in {latest} fehlen:", "", what or "- keine", ""]
        if overtaken:
            lines.append(f"**Was zu tun ist:** Diesen Lauf nicht mehr freigeben. Er wurde vor {overtaken[-1]} gebaut und nähme den NAS "
                         "dessen Sicherheitsupdates wieder weg. Die Freigabe ablehnen, den Tag löschen "
                         f"(`git push origin :refs/tags/{tag}`) und denselben Stand mit einer höheren Nummer neu taggen"
                         f"{' (mindestens ' + following + ')' if following else ''}.")
            if not item["guarded"] and not expired:
                lines.append("")
                lines.append("**Achtung:** Der Workflow dieses Tags prüft das noch nicht selbst. Eine Freigabe würde ihn veröffentlichen.")
        elif expired:
            lines.append(f"**Was zu tun ist:** Den Tag löschen (`git push origin :refs/tags/{tag}`) und neu taggen, oder im Lauf „Re-run all jobs“ wählen.")
        else:
            lines.append("**Was zu tun ist:** Im Lauf unter „Review deployments“ freigeben, oder ablehnen und den Tag löschen "
                         f"(`git push origin :refs/tags/{tag}`).")
        body.append("\n".join(lines))
        if overtaken:
            comments.append((f"<!-- {tag} überholt {overtaken[-1]} -->",
                             f"{overtaken[-1]} hat {tag} überholt: Ein Sicherheitsupdate ist ohne diese fertigen Änderungen geschnitten:\n\n{what}\n\n"
                             "Was zu tun ist, steht oben."))
        elif on and deadline - WARNING <= now < deadline:
            comments.append((f"<!-- {tag} frist -->",
                             f"Die Frist für {tag} endet am {day(deadline)}. Gibt es danach Debian-Updates, erscheint ein Sicherheitsupdate "
                             f"ohne diese Änderungen:\n\n{what}"))
    body.append(f"_Stand {day(now)}{', [Autopilot-Lauf](' + night + ')' if night else ''}. Der Autopilot hält diesen Text aktuell und "
                "schließt das Issue, wenn der Tag gelöscht ist oder seine Änderungen veröffentlicht sind (docs/AUTOPILOT.md)._")
    title = f"{', '.join(tags)} {'wartet' if len(tags) == 1 else 'warten'} auf die Veröffentlichung"
    return {"title": title, "tags": tags, "body": "\n\n".join(body) + "\n", "comments": comments}


def named(body):
    match = re.match(rf"<!-- {WAITING_LABEL}: (.*?) -->", body)
    return match[1].split() if match else []


def sync(report, why, gh):
    """Brings the one issue in line with the report; without one it is closed
    with the reason why. An issue the owner closed is not opened again for the
    same tags; its comments are still written, so nothing happens silently."""
    issues = json.loads(gh("issue", "list", "--state", "all", "--label", WAITING_LABEL, "--limit", "100", "--json", "number,state,body"))
    issues.sort(key=lambda i: i["number"], reverse=True)
    current = next((i for i in issues if i["state"] == "OPEN"), None)
    if report is None:
        if current:
            gh("issue", "comment", str(current["number"]), "--body", why or "Es wartet kein Release mehr.")
            gh("issue", "close", str(current["number"]))
        return
    if current is None:
        current = next((i for i in issues if set(report["tags"]) <= set(named(i["body"]))), None)
    if current is None:
        gh("label", "create", WAITING_LABEL, "--force", "--color", "D93F0B", "--description", "Ein Release wartet auf den Inhaber")
        url = gh("issue", "create", "--label", WAITING_LABEL, "--title", report["title"], "--body", report["body"])
        current = {"number": int(url.strip().rsplit("/", 1)[1]), "body": report["body"]}
    elif current["body"].strip() != report["body"].strip():
        gh("issue", "edit", str(current["number"]), "--title", report["title"], "--body", report["body"])
    if report["comments"]:
        written = json.loads(gh("issue", "view", str(current["number"]), "--json", "comments"))["comments"]
        for marker, text in report["comments"]:
            if not any(marker in c["body"] for c in written):
                gh("issue", "comment", str(current["number"]), "--body", f"{marker}\n{text}")


def release_run(repo, tag):
    """(run, when its release artifact expires) of the newest release run of a
    tag; (None, None) when there is none."""
    runs = json.loads(gh("api", f"repos/{repo}/actions/workflows/release.yml/runs?branch={tag}&per_page=20"))["workflow_runs"]
    run = next((r for r in runs if r["event"] in ("push", "workflow_dispatch")), None)
    if run is None:
        return None, None
    artifacts = json.loads(gh("api", f"repos/{repo}/actions/runs/{run['id']}/artifacts?per_page=100"))["artifacts"]
    release = next((a for a in artifacts if a["name"] == "release"), None)
    if release:
        expires = 0 if release["expired"] else int(datetime.datetime.fromisoformat(release["expires_at"]).timestamp())
    else:
        # GitHub drops an expired artifact from the list after a while.
        expires = 0 if run["status"] in ("waiting", "completed") else None
    return {"url": run["html_url"], "status": run["status"], "conclusion": run["conclusion"] or ""}, expires


def building(run, created, now):
    """A release tagged today whose workflow still runs waits for nobody."""
    return bool(run) and run["status"] in ("queued", "pending", "in_progress") and now - created < 24 * 3600


def owner_waiting(args, check):
    tags = local_tags()
    version = newest_release(lambda: releases_of(args.repo))
    if not version:
        return
    newest, now = f"v{version}", time.time()
    items = []
    for name, created, subject in waiting(tags, newest, check, contains):
        run, expires = release_run(args.repo, name)
        if building(run, created, now):
            continue
        # Security releases cut after this tag without its changes.
        overtaken = sorted((t for t, when, text in tags if MARKER in text and stable(t) and when > created
                            and not contains(t, name)), key=stable)
        guarded = subprocess.run(["git", "grep", "-q", "autopilot.py publishable", name, "--", ".github/workflows/release.yml"],
                                 capture_output=True).returncode == 0
        items.append({"tag": name, "subject": subject, "created": created, "changes": changes(newest, name), "run": run,
                      "expires": expires, "overtaken": overtaken, "guarded": guarded})
    # What the next security release would be, once nothing holds it back.
    following = plan(version, [t for t in tags if MARKER not in t[2] or check(t[0])], check, now + OWNER_GRACE)[1]
    report = waiting_report(items, newest, following, now, args.run, not args.off) if items else None
    why = f"Es wartet kein Release mehr: Der Tag ist gelöscht, oder seine Änderungen stecken im neuesten Release {newest}."
    if args.dry_run:
        print(json.dumps(report, ensure_ascii=False, indent=2) if report else why)
        if report:
            print(report["body"])
        return
    sync(report, why, lambda *a: gh(*a, "--repo", args.repo))
    print("waiting: " + (", ".join(report["tags"]) if report else "nothing"))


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
    b = sub.add_parser("left-behind")
    b.add_argument("--latest", required=True)
    b.add_argument("--source", default="https://github.com/ra5on/TitanOS")
    o = sub.add_parser("owner-waiting")
    o.add_argument("--run", default="")
    o.add_argument("--off", action="store_true")
    o.add_argument("--dry-run", action="store_true")
    o.add_argument("--repo", default=REPOSITORY)
    o.add_argument("--source", default="https://github.com/ra5on/TitanOS")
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
    if args.command == "left-behind":
        print(left_behind(local_tags(), f"v{args.latest}", check), end="")
        return
    if args.command == "owner-waiting":
        owner_waiting(args, check)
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
