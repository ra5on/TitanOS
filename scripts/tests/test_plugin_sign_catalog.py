"""plugin-sign.yml: a set and its entry in the catalog go out together.

The step "Sign and publish" is taken from the workflow and run whole, with
real signatures of a throwaway key, against a gh that keeps releases in a
folder and fails where a test wants it to.
"""
import hashlib
import json
import os
import re
import shutil
import subprocess
import tempfile
import textwrap
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
WORKFLOW = REPO / ".github/workflows/plugin-sign.yml"
KEYS = "build/mkosi.extra/usr/share/titanos/update-keys"

# GitHub: state.json holds the releases, files/<asset id> the assets. Every
# change moves the clock by a minute. FAIL lists "<n> <pattern>" lines: the
# next n calls that match fail; one with "drop" fails after it took effect.
FAKE_GH = r'''#!/usr/bin/env python3
import datetime, fnmatch, hashlib, json, os, re, subprocess, sys
from pathlib import Path
root = Path(os.environ["FAKE_GITHUB"])
state = json.loads((root / "state.json").read_text())
args = sys.argv[1:]
line = " ".join(args)
with open(root / "calls", "a") as log:
    log.write(line + "\n")
def die(text):
    print(text, file=sys.stderr)
    sys.exit(1)
rules, after = [], None
for rule in (root / "fail").read_text().splitlines():
    count, when, pattern = rule.split(" ", 2)
    if int(count) and re.search(pattern, line) and after is None:
        count, after = int(count) - 1, when
    rules.append(f"{count} {when} {pattern}")
(root / "fail").write_text("\n".join(rules))
if after == "before":
    die("gh: Server Error (HTTP 502)")
def now():
    state["clock"] += 1
    return (datetime.datetime(2026, 12, 1) + datetime.timedelta(minutes=state["clock"])).strftime("%Y-%m-%dT%H:%M:%SZ")
def new():
    state["ids"] += 1
    return state["ids"]
def release(key):
    for r in state["releases"]:
        if key in (str(r["id"]), r["tag_name"]):
            return r
    die("gh: Not Found (HTTP 404)")
def put(r, name, data):
    if any(a["name"] == name for a in r["assets"]):
        die("gh: Validation Failed (HTTP 422) already_exists")
    a = {"id": new(), "name": name, "state": "uploaded", "updated_at": now(),
         "digest": "sha256:" + hashlib.sha256(data).hexdigest()}
    (root / "files" / str(a["id"])).write_bytes(data)
    r["assets"].append(a)
def drop(asset):
    for r in state["releases"]:
        r["assets"] = [a for a in r["assets"] if a["id"] != int(asset)]
def done():
    (root / "state.json").write_text(json.dumps(state))
    if after:
        die("gh: Bad Gateway (HTTP 504)")
    sys.exit(0)
def option(name):
    return args[args.index(name) + 1] if name in args else None
def show(data):
    if option("--jq"):
        sys.stdout.write(subprocess.run(["jq", "-r", option("--jq")], input=json.dumps(data), text=True, check=True,
                                        capture_output=True).stdout)
    else:
        print(json.dumps(data))
if args[0] == "attestation":
    done()
if args[0] == "api":
    method = option("-X") or "GET"
    url = next(a for a in args[1:] if "repos/" in a)
    path = url.split("repos/ra5on/TitanOS-Plugins/releases", 1)[1]
    if method == "GET" and path == "?per_page=100":
        show(state["releases"])
    elif method == "GET" and re.fullmatch(r"/tags/[^/]+", path):
        show(release(path[6:]))
    elif method == "GET" and re.fullmatch(r"/\d+/assets\?per_page=100", path):
        show(release(path.split("/")[1])["assets"])
    elif method == "GET" and re.fullmatch(r"/assets/\d+", path):
        sys.stdout.buffer.write((root / "files" / path[8:]).read_bytes())
    elif method == "DELETE" and path.startswith("/assets/"):
        drop(path[8:])
    elif method == "POST":
        key, name = re.fullmatch(r"/(\d+)/assets\?name=(.+)", path).groups()
        put(release(key), name, Path(option("--input")).read_bytes())
    elif method == "PATCH" and "draft=false" in args:
        r = release(path[1:])
        if r["draft"]:
            r.update(draft=False, published_at=now())
    else:
        die("unexpected gh " + line)
    done()
if args[0] == "release":
    if args[1] == "create":
        state["releases"].append({"id": new(), "tag_name": args[2], "draft": False, "created_at": now(),
                                  "published_at": now(), "assets": []})
        done()
    r = release(args[2])
    if args[1] == "view":
        done()
    if args[1] == "upload":
        for path in (Path(a) for a in args[3:] if "/" in a and a != option("--repo")):
            for a in [a for a in r["assets"] if a["name"] == path.name and "--clobber" in args]:
                drop(a["id"])
            put(r, path.name, path.read_bytes())
        done()
    if args[1] == "download":
        patterns = [args[i + 1] for i, a in enumerate(args) if a == "-p"]
        out = Path(option("-D"))
        out.mkdir(parents=True, exist_ok=True)
        for a in r["assets"]:
            if any(fnmatch.fnmatch(a["name"], p) for p in patterns):
                (out / a["name"]).write_bytes((root / "files" / str(a["id"])).read_bytes())
        done()
die("unexpected gh " + line)
'''


def step(text, name):
    """The run block of a step, dedented."""
    block = text[text.index(f"- name: {name}\n"):]
    body = block[block.index("        run: |\n") + len("        run: |\n"):].splitlines()
    lines = []
    for line in body:
        if line and not line.startswith(" " * 10):
            break
        lines.append(line)
    return textwrap.dedent("\n".join(lines))


def digest(data):
    return hashlib.sha256(data).hexdigest()


@unittest.skipUnless(shutil.which("minisign") and shutil.which("jq"), "minisign or jq not installed")
class SignTest(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.work, self.hub, tools = self.tmp / "work", self.tmp / "hub", self.tmp / "bin"
        for path in (self.work / "scripts", self.work / KEYS, self.hub / "files", tools):
            path.mkdir(parents=True)
        for name in ("sign-plugin-set.py", "plugin-catalog.py"):
            shutil.copy(REPO / "scripts" / name, self.work / "scripts")
        (self.work / "scripts/check-release-keys.py").write_text("")
        for name, text in (("gh", FAKE_GH), ("sleep", "#!/bin/sh\n")):
            (tools / name).write_text(text)
            (tools / name).chmod(0o755)
        self.key = self.tmp / "test.key"
        subprocess.run(["minisign", "-G", "-W", "-s", str(self.key), "-p", str(self.work / KEYS / "test.pub")],
                       check=True, capture_output=True)
        self.env = dict(os.environ, PATH=f"{tools}:{os.environ['PATH']}", FAKE_GITHUB=str(self.hub), GH_TOKEN="test",
                        PLUGINS="ra5on/TitanOS-Plugins", AUTO="false", MINISIGN_SECRET_KEY=self.key.read_text(),
                        MINISIGN_PASSWORD="", TMPDIR=str(self.tmp),
                        DRAFTS=re.search(r"(?m)^  DRAFTS: '(.*)'$", WORKFLOW.read_text())[1])
        self.save({"clock": 0, "ids": 0, "releases": []})
        self.fail()

    def save(self, state):
        (self.hub / "state.json").write_text(json.dumps(state))

    def state(self):
        return json.loads((self.hub / "state.json").read_text())

    def fail(self, *rules):
        (self.hub / "fail").write_text("\n".join(rules))

    def draft(self, tag):
        """A tested set as the plugin repository leaves it."""
        kernel = re.fullmatch(r"kernel-(.+)-[0-9]+", tag)
        plugin = ("nvidia" if kernel else "tailscale")
        image = tag.encode()
        manifest = json.dumps({"name": plugin, "version": tag, "sha256": digest(image), "size": len(image)}).encode()
        files = {plugin + ".raw": image, plugin + ".plugin.json": manifest}
        files["index.json"] = json.dumps({
            "tag": tag, "debian": "trixie", "sysextLevel": "1", "minBase": "0.36.0",
            "kernel": kernel[1] + "-amd64" if kernel else "", "kernelPackage": kernel[1] if kernel else "",
            "plugins": [{"name": plugin, "version": tag, "manifest": digest(manifest), "sha256": digest(image),
                         "size": len(image)}],
            "assets": [{"name": n, "sha256": digest(d), "size": len(d)} for n, d in sorted(files.items())]}).encode()
        state = self.state()
        release = {"id": state["ids"] + 1, "tag_name": tag, "draft": True, "published_at": None, "assets": [],
                   "created_at": f"2026-11-01T00:{state['ids'] % 60:02}:00Z"}
        state["ids"] += 1
        for name, data in files.items():
            state["ids"] += 1
            (self.hub / "files" / str(state["ids"])).write_bytes(data)
            release["assets"].append({"id": state["ids"], "name": name, "state": "uploaded",
                                      "updated_at": release["created_at"], "digest": "sha256:" + digest(data)})
        state["releases"].append(release)
        self.save(state)

    def run_step(self):
        result = subprocess.run(["bash", "-e", "-c", step(WORKFLOW.read_text(), "Sign and publish")], cwd=self.work,
                                env=self.env, capture_output=True, text=True, timeout=120)
        self.output = result.stdout + result.stderr
        return result.returncode

    def signs(self, *tags):
        for tag in tags:
            self.draft(tag)
        self.assertEqual(self.run_step(), 0, self.output)

    def published(self, tag):
        return any(r["tag_name"] == tag and not r["draft"] for r in self.state()["releases"])

    def asset(self, name, tag="catalog"):
        release = next(r for r in self.state()["releases"] if r["tag_name"] == tag)
        found = [a for a in release["assets"] if a["name"] == name]
        return (self.hub / "files" / str(found[0]["id"])).read_bytes() if found else None

    def remove(self, name, tag="catalog"):
        state = self.state()
        for r in state["releases"]:
            if r["tag_name"] == tag:
                r["assets"] = [a for a in r["assets"] if a["name"] != name]
        self.save(state)

    def catalog(self):
        """What a NAS reads: the signature must fit."""
        folder = Path(tempfile.mkdtemp(dir=self.tmp))
        for name in ("catalog.json", "catalog.json.minisig"):
            (folder / name).write_bytes(self.asset(name))
        subprocess.run(["minisign", "-V", "-q", "-p", str(self.work / KEYS / "test.pub"), "-m",
                        str(folder / "catalog.json")], check=True, capture_output=True)
        data = json.loads((folder / "catalog.json").read_text())
        return data["serial"], (data["common"] or {}).get("tag"), [k["tag"] for k in data["kernels"]]

    def test_a_set_is_published_with_its_entry(self):
        self.signs("common-1", "kernel-6.12.1-1-1")
        self.assertEqual(self.catalog(), (2, "common-1", ["kernel-6.12.1-1-1"]))
        self.assertTrue(self.published("common-1") and self.published("kernel-6.12.1-1-1"))
        # Nothing waits, nothing is missing: nothing changes.
        self.signs()
        self.assertEqual(self.catalog()[0], 2)

    def test_errors_of_github_are_tried_again(self):
        self.signs("common-1")
        self.draft("common-2")
        for rule in ("2 before POST .*tailscale", "2 before PATCH", "2 before POST .*name=catalog.json$",
                     "1 after POST .*name=catalog.json.minisig", "1 after PATCH"):
            with self.subTest(rule=rule):
                self.fail(rule)
                self.assertEqual(self.run_step(), 0, self.output)
        self.assertEqual(self.catalog(), (2, "common-2", []))

    def test_a_missing_entry_is_added_by_the_next_run(self):
        self.signs("common-1", "kernel-6.12.1-1-1")
        self.draft("common-2")
        self.fail("99 before name=catalog")
        self.assertNotEqual(self.run_step(), 0)
        self.assertTrue(self.published("common-2"))
        self.assertEqual(self.catalog(), (2, "common-1", ["kernel-6.12.1-1-1"]))
        self.assertIn("the next run of this workflow adds it", self.output)
        # No draft waits any more. The entry comes nevertheless, before a
        # new set changes the catalog.
        self.fail()
        self.signs("kernel-6.12.2-1-1")
        self.assertEqual(self.catalog(), (4, "common-2", ["kernel-6.12.1-1-1", "kernel-6.12.2-1-1"]))

    def test_no_set_goes_out_while_an_earlier_entry_is_missing(self):
        # A newer catalog without the entry would hide that it is missing.
        self.signs("common-1")
        self.draft("common-2")
        self.fail("99 before name=catalog")
        self.assertNotEqual(self.run_step(), 0)
        self.draft("kernel-6.12.2-1-1")
        self.assertNotEqual(self.run_step(), 0)
        self.assertFalse(self.published("kernel-6.12.2-1-1"))

    def test_a_catalog_replaced_halfway_is_repaired(self):
        for name in ("catalog-next.json", "catalog-next.json.minisig", "catalog.json", "catalog.json.minisig"):
            with self.subTest(stopped_at=name):
                self.setUp()
                self.signs("common-1")
                self.draft("common-2")
                self.fail("99 before POST .*name=" + re.escape(name) + "$")
                self.assertNotEqual(self.run_step(), 0)
                self.fail()
                self.signs()
                serial, common, _ = self.catalog()
                self.assertEqual(common, "common-2")
                self.assertGreaterEqual(serial, 2)
                self.assertEqual(self.asset("catalog.json"), self.asset("catalog-next.json"))

    def test_signatures_of_a_stopped_run_are_replaced(self):
        self.draft("common-1")
        self.fail("99 before PATCH")
        self.assertNotEqual(self.run_step(), 0)
        self.assertFalse(self.published("common-1"))
        self.assertIsNotNone(self.asset("index.json.minisig", "common-1"))
        self.fail()
        self.signs()
        self.assertEqual(self.catalog(), (1, "common-1", []))

    def test_a_set_that_was_replaced_or_left_out_does_not_come_back(self):
        self.signs("common-1", "kernel-6.12.1-1-1")
        self.signs("common-2", "kernel-6.12.2-1-1")
        # Taken out of the catalog on purpose, by a catalog written later.
        state = self.state()
        for r in state["releases"]:
            if r["tag_name"].startswith("kernel-"):
                r["published_at"] = "2026-11-30T00:00:00Z"
        self.save(state)
        script = (self.work / "scripts/sign-plugin-set.py").read_text()
        (self.work / "scripts/sign-plugin-set.py").write_text(script.replace("MAX_KERNELS = 64", "MAX_KERNELS = 1"))
        self.signs("kernel-6.12.3-1-1")
        self.signs()
        self.assertEqual(self.catalog(), (5, "common-2", ["kernel-6.12.3-1-1"]))

    def test_a_set_nobody_signed_is_not_added(self):
        self.signs("common-1")
        self.draft("common-2")
        state = self.state()
        state["releases"][-1].update(draft=False, published_at="2026-12-24T00:00:00Z")
        self.save(state)
        self.signs()
        self.assertEqual(self.catalog(), (1, "common-1", []))

    # The current catalog (B-8): only one that does not exist yet starts at 0.

    def refuses(self):
        self.draft("common-9")
        self.assertNotEqual(self.run_step(), 0)
        self.assertFalse(self.published("common-9"), self.output)

    def test_an_empty_release_starts_a_new_catalog(self):
        # Created by a run whose upload failed: nothing was ever published.
        self.save({"clock": 1, "ids": 1, "releases": [{"id": 1, "tag_name": "catalog", "draft": False, "assets": [],
                                                       "created_at": "2026-11-01", "published_at": "2026-11-01"}]})
        self.signs("common-1")
        self.assertEqual(self.catalog(), (1, "common-1", []))

    def test_a_failed_look_at_the_release_stops(self):
        self.signs("common-1")
        self.fail("99 before releases/tags/catalog")
        self.refuses()

    def test_a_failed_download_stops(self):
        self.signs("common-1")
        self.fail("99 before release download catalog")
        self.refuses()

    def test_a_release_without_a_signed_catalog_stops(self):
        self.signs("common-1")
        for name in ("catalog.json", "catalog-next.json.minisig"):
            self.remove(name)
        self.refuses()


class DispatchTest(unittest.TestCase):
    """The scheduled run starts a signing run for the catalog alone."""

    def setUp(self):
        self.text = WORKFLOW.read_text()
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)

    def start(self, tags="[]", catalog_script=True, active="", autopilot="on", auto="false", pending=""):
        gh = r"""
gh() {
  case "$*" in
    *"contents/scripts/plugin-catalog.py?ref=v2.6.0") $CATALOG_SCRIPT ;;
    *"contents/scripts/"*"?ref=v2.6.0") true ;;
    *"/tags?per_page=100"*) printf 'v2.5.0\nv2.6.0\n' ;;
    "run list"*) if [ -n "$ACTIVE" ] && [[ "$*" == *"--status $ACTIVE "* ]]; then echo 1; else echo 0; fi ;;
    "workflow run"*) echo "started: $*" ;;
    *) echo "unexpected gh $*" >&2; return 2 ;;
  esac
}
"""
        env = dict(os.environ, TAGS=tags, AUTO=auto, PENDING=pending, AUTOPILOT_PLUGINS=autopilot, ACTIVE=active,
                   CATALOG_SCRIPT=str(catalog_script).lower(), GITHUB_REPOSITORY="ra5on/TitanOS", GITHUB_RUN_ID="1")
        result = subprocess.run(["bash", "-e", "-c", gh + step(self.text, "Sign them from the newest release tag")],
                                env=env, capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stderr)
        return re.findall(r"(?m)^started: (.*)$", result.stdout)

    def test_the_catalog_alone_needs_no_approval_with_the_autopilot(self):
        self.assertEqual(self.start(), ["workflow run plugin-sign.yml --repo ra5on/TitanOS --ref v2.6.0 -f auto=true"])
        self.assertEqual(self.start(autopilot=""), ["workflow run plugin-sign.yml --repo ra5on/TitanOS --ref v2.6.0"])

    def test_a_tag_that_cannot_complete_it_is_not_started_every_15_minutes(self):
        self.assertEqual(self.start(catalog_script=False), [])

    def test_one_run_is_enough(self):
        for state in ("queued", "in_progress", "waiting"):
            self.assertEqual(self.start(active=state), [], state)

    def test_drafts_go_the_way_they_did(self):
        self.assertEqual(self.start(tags='["common-3"]'), ["workflow run plugin-sign.yml --repo ra5on/TitanOS --ref v2.6.0"])

    def look(self, releases, catalog_release, catalog):
        """The step that compares, with the files gh would give."""
        for name, data in (("releases.json", releases), ("release", catalog_release), ("content", catalog)):
            (self.tmp / name).write_text(json.dumps(data))
        (self.tmp / "main").mkdir(exist_ok=True)
        if not (self.tmp / "main/scripts").exists():
            (self.tmp / "main/scripts").symlink_to(REPO / "scripts")
        gh = 'gh() { case "$*" in *releases/tags/catalog) cat "$RUNNER_TEMP/release" ;; *releases/assets/7) cat "$RUNNER_TEMP/content" ;; *) return 1 ;; esac; }\n'
        out = self.tmp / "out"
        out.write_text("")
        env = dict(os.environ, RUNNER_TEMP=str(self.tmp), GH_TOKEN="test", PLUGINS="x", GITHUB_OUTPUT=str(out))
        result = subprocess.run(["bash", "-e", "-c", gh + step(self.text, "Published sets the catalog does not name")],
                                cwd=self.tmp, env=env, capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn("::warning::", result.stdout + result.stderr)
        return "heal=true" in out.read_text()

    def test_only_a_settled_gap_is_seen(self):
        assets = [{"id": 1, "name": n, "state": "uploaded", "updated_at": "2026-12-01T00:00:00Z"}
                  for n in ("index.json", "index.json.minisig")]
        catalog = {"serial": 1, "common": {"tag": "common-1"}, "kernels": []}
        release = {"assets": [{"id": 7, "name": n, "state": "uploaded", "updated_at": "2026-12-02T00:00:00Z", "digest": None}
                              for n in ("catalog.json", "catalog.json.minisig")]}

        def published(tag, when):
            return {"tag_name": tag, "draft": False, "published_at": when, "assets": assets}

        old = published("common-1", "2026-12-01T00:00:00Z")
        self.assertFalse(self.look([old], release, catalog))
        self.assertTrue(self.look([old, published("common-2", "2026-12-03T00:00:00Z")], release, catalog))
        # A run is probably still at it.
        self.assertFalse(self.look([old, published("common-2", "2099-12-03T00:00:00Z")], release, catalog))
        # Half a catalog.
        self.assertTrue(self.look([old], {"assets": release["assets"][:1]}, catalog))


if __name__ == "__main__":
    unittest.main()
