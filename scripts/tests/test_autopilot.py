"""Which tag the autopilot cuts, and what it may publish without the owner."""
import importlib.util
import os
import shutil
import subprocess
import tempfile
import textwrap
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("autopilot", REPO / "scripts/autopilot.py")
autopilot = importlib.util.module_from_spec(spec)
spec.loader.exec_module(autopilot)

DAY = 24 * 3600
NOW = 1_800_000_000
MARK = "Sicherheitsupdate (Autopilot)"


def published(*tags):
    return lambda tag: tag in tags


class PlanTest(unittest.TestCase):
    def test_next_free_patch_after_the_latest_release(self):
        tags = [("v0.45.0", NOW - 9 * DAY, "x"), ("v0.45.1", NOW - 5 * DAY, "x")]
        self.assertEqual(autopilot.plan("0.45.1", tags, published("v0.45.0", "v0.45.1"), NOW)[:2], ("tag", "v0.45.2"))

    def test_existing_tags_are_skipped_even_unpublished_old_ones(self):
        # v0.45.2 was tagged long ago and never published, a pre-release too.
        tags = [("v0.45.1", NOW - 9 * DAY, "x"), ("v0.45.2", NOW - 9 * DAY, "x"), ("v0.45.3-beta.1", NOW - 8 * DAY, "x")]
        self.assertEqual(autopilot.plan("0.45.1", tags, published("v0.45.1"), NOW)[:2], ("tag", "v0.45.4"))

    def test_waits_for_its_own_unpublished_tag(self):
        # Building, waiting for plugin sets, or failed: never a second tag.
        tags = [("v0.45.1", NOW - 9 * DAY, "x"), ("v0.45.2", NOW - 20 * DAY, MARK)]
        self.assertEqual(autopilot.plan("0.45.1", tags, published("v0.45.1"), NOW)[0], "wait")

    def test_waits_for_a_fresh_tag_of_the_owner(self):
        tags = [("v0.45.1", NOW - 9 * DAY, "x"), ("v0.46.1", NOW - DAY, "Ein volles Systemupdate")]
        self.assertEqual(autopilot.plan("0.45.1", tags, published("v0.45.1"), NOW)[0], "wait")

    def test_an_old_unpublished_tag_of_the_owner_does_not_block(self):
        # Like v0.46.0, which was tagged and then dropped.
        tags = [("v0.45.1", NOW - 9 * DAY, "x"), ("v0.46.0", NOW - 4 * DAY, "NVR")]
        self.assertEqual(autopilot.plan("0.45.1", tags, published("v0.45.1"), NOW)[:2], ("tag", "v0.45.2"))

    def test_published_later_tags_do_not_block(self):
        tags = [("v0.45.1", NOW - 9 * DAY, "x"), ("v0.45.2", NOW - DAY, MARK)]
        self.assertEqual(autopilot.plan("0.45.2", tags, published("v0.45.1", "v0.45.2"), NOW)[:2], ("tag", "v0.45.3"))

    def test_from_0_72_the_second_number_rises(self):
        # PLAN 76 (F-13-17): no 0.74.1; a taken number is skipped.
        self.assertEqual(autopilot.plan("0.74.0", [("v0.74.0", NOW - 10 * 86400, "0.74")], published("v0.74.0"), NOW)[:2], ("tag", "v0.75.0"))
        tags = [("v0.74.0", NOW - 10 * 86400, "0.74"), ("v0.75.0", NOW - 10 * 86400, "never released")]
        self.assertEqual(autopilot.plan("0.74.0", tags, published("v0.74.0"), NOW)[:2], ("tag", "v0.76.0"))
        # x.xx (owner 16 Nov 2026): after 0.100 and after x.99 comes the next
        # major version; 1.0.0 → 1.1.0 (shown 1.01).
        self.assertEqual(autopilot.plan("0.100.0", [("v0.100.0", NOW - 10 * 86400, "0.100")], published("v0.100.0"), NOW)[:2], ("tag", "v1.0.0"))
        self.assertEqual(autopilot.plan("1.0.0", [("v1.0.0", NOW - 10 * 86400, "1.00")], published("v1.0.0"), NOW)[:2], ("tag", "v1.1.0"))
        self.assertEqual(autopilot.plan("1.99.0", [("v1.99.0", NOW - 10 * 86400, "1.99")], published("v1.99.0"), NOW)[:2], ("tag", "v2.0.0"))

    def test_no_autopilot_on_a_pre_release(self):
        self.assertEqual(autopilot.plan("0.46.0-beta.1", [], published(), NOW)[0], "wait")

    def test_the_number_goes_above_every_tag(self):
        # 15 Dec 2026: v2.4.0 of the owner waited longer than the grace, and
        # the autopilot took the hole below it. v2.3.0 came out first; the
        # waiting v2.4.0 would have taken its packages back.
        tags = [("v2.2.0", NOW - 9 * DAY, "2.02"), ("v2.4.0", NOW - 4 * DAY, "2.04")]
        self.assertEqual(autopilot.plan("2.2.0", tags, published("v2.2.0"), NOW)[:2], ("tag", "v2.5.0"))
        # Another major version is not in the way.
        tags.append(("v3.0.0", NOW - 4 * DAY, "3.00"))
        self.assertEqual(autopilot.plan("2.2.0", tags, published("v2.2.0"), NOW)[:2], ("tag", "v2.5.0"))

    def test_never_a_number_the_guard_refuses(self):
        # Then the release would wait for an approval after all.
        for latest, waiting in (("2.97.0", "v2.99.0"), ("1.99.0", "v2.0.0")):
            tags = [(f"v{latest}", NOW - 9 * DAY, "x"), (waiting, NOW - 4 * DAY, "x")]
            action, tag, reason = autopilot.plan(latest, tags, published(f"v{latest}"), NOW)
            self.assertEqual((action, tag), ("wait", ""))
            self.assertIn(waiting, reason)

    def test_an_own_tag_on_an_older_release_does_not_block(self):
        # v2.3.0 was cut from v2.2.0; meanwhile the owner published v2.4.0.
        tags = [("v2.2.0", NOW - 9 * DAY, "2.02"), ("v2.5.0", NOW - DAY, MARK), ("v2.4.0", NOW - 2 * DAY, "2.04")]
        based_on = {"v2.5.0": ["v2.2.0"]}.get
        self.assertEqual(autopilot.plan("2.4.0", tags, published("v2.2.0", "v2.4.0"), NOW, based_on)[:2], ("tag", "v2.6.0"))
        # Cut from the newest release it still blocks: never a second one.
        based_on = {"v2.5.0": ["v2.4.0"]}.get
        self.assertEqual(autopilot.plan("2.4.0", tags, published("v2.2.0", "v2.4.0"), NOW, based_on)[0], "wait")


class PendingTest(unittest.TestCase):
    def test_newest_autopilot_tag_without_release(self):
        tags = [("v0.45.2", NOW, MARK), ("v0.45.3", NOW, MARK), ("v0.46.0", NOW, "owner")]
        self.assertEqual(autopilot.pending(tags, published("v0.45.2")), "v0.45.3")
        self.assertEqual(autopilot.pending(tags, published("v0.45.2", "v0.45.3")), "")
        self.assertEqual(autopilot.pending([("v0.46.0", NOW, "owner")], published()), "")
        # PLAN 76 (F-13-1): an autopilot tag that never came out and was
        # overtaken by a published release is not pending for ever.
        stale = [*tags, ("v0.46.0", NOW, "0.46"), ("v0.47.0", NOW, "0.47")]
        self.assertEqual(autopilot.pending(stale, published("v0.45.2", "v0.46.0")), "")
        self.assertEqual(autopilot.pending(stale, published("v0.45.2")), "v0.45.3")

    def test_a_tag_on_an_older_release_is_not_pending(self):
        # No plugin set is signed without approval for a tag that can never
        # be published any more.
        tags = [("v2.2.0", NOW, "2.02"), ("v2.4.0", NOW, "2.04"), ("v2.5.0", NOW, MARK)]
        on = lambda parent: lambda name: [parent]  # noqa: E731
        self.assertEqual(autopilot.pending(tags, published("v2.2.0", "v2.4.0"), on("v2.2.0")), "")
        self.assertEqual(autopilot.pending(tags, published("v2.2.0", "v2.4.0"), on("v2.4.0")), "v2.5.0")
        self.assertEqual(autopilot.pending(tags, published("v2.2.0"), on("v2.2.0")), "v2.5.0")


class PublishableTest(unittest.TestCase):
    """A release goes out only on top of the one it was built against."""

    def refused(self, version, basis, newest):
        return autopilot.publishable(version, basis, newest)

    def test_the_normal_case(self):
        self.assertEqual(self.refused("2.4.0", "2.3.0", "2.3.0"), "")
        self.assertEqual(self.refused("2.0.0", "1.99.0", "1.99.0"), "")
        self.assertEqual(self.refused("0.1.0", "", ""), "")

    def test_another_release_came_out_since_the_build(self):
        # 9 Dec 2026: 1.97 was built against 1.95; 1.96 of the autopilot came
        # out in between, and 1.97 took its libc6 and dbus back.
        reason = self.refused("1.97.0", "1.95.0", "1.96.0")
        self.assertIn("v1.96.0", reason)
        self.assertIn("v1.95.0", reason)
        self.assertIn("neu taggen", reason)

    def test_the_own_number_is_not_the_highest(self):
        reason = self.refused("2.4.0", "2.2.0", "2.5.0")
        self.assertIn("v2.5.0", reason)
        self.assertIn("v2.6.0", reason)  # what to tag instead
        self.assertTrue(self.refused("2.4.0", "2.5.0", "2.5.0"))

    def test_a_security_release_on_an_older_release(self):
        # Cut from 2.3 while 2.4 waited; 2.4 came out first.
        self.assertIn("v2.4.0", self.refused("2.5.0", "2.3.0", "2.4.0"))

    def test_published_already(self):
        self.assertIn("schon veröffentlicht", self.refused("2.4.0", "2.3.0", "2.4.0"))

    def test_a_missing_answer_is_no_permission(self):
        self.assertTrue(self.refused("2.4.0", "2.3.0", ""))
        self.assertTrue(self.refused("2.4.0", "", "2.3.0"))

    def test_a_pre_release_never_becomes_the_newest(self):
        self.assertEqual(self.refused("2.4.0-beta.1", "2.2.0", "2.3.0"), "")

    def test_the_newest_release_is_the_highest_published_stable_one(self):
        releases = [{"tag_name": tag, "draft": draft, "prerelease": pre} for tag, draft, pre in (
            ("v1.99.0", False, False), ("v2.0.0", False, False), ("v2.5.0", True, False),
            ("v2.6.0-beta.1", False, True), ("android-v3.0.0", False, False), ("v1.100.0", False, False))]
        self.assertEqual(autopilot.newest_release(lambda: releases), "2.0.0")
        self.assertEqual(autopilot.newest_release(lambda: []), "")

    def test_no_answer_of_github_stops(self):
        def broken():
            raise subprocess.CalledProcessError(1, "gh")
        with self.assertRaises(SystemExit):
            autopilot.newest_release(broken, pause=0)


class WaitingTest(unittest.TestCase):
    """The report about a release of the owner that waits."""

    DEADLINE = NOW + autopilot.OWNER_GRACE if hasattr(autopilot, "OWNER_GRACE") else 0

    def item(self, **more):
        return {"tag": "v2.4.0", "subject": "TitanOS 2.04", "created": NOW, "changes": ["Handys koppeln (#515)"],
                "run": {"url": "https://example/runs/1", "status": "waiting", "conclusion": ""},
                "expires": NOW + 30 * DAY, "overtaken": [], "guarded": True, **more}

    def report(self, now, on=True, **more):
        return autopilot.waiting_report([self.item(**more)], "v2.2.0", "v2.5.0", now, "https://example/night", on)

    def test_only_unpublished_owner_tags_outside_the_newest_release(self):
        tags = [("v2.2.0", 1, "2.02"), ("v2.4.0", 2, "2.04"), ("v2.5.0", 3, MARK), ("v2.1.0", 1, "never out"),
                ("v0.23.0", 0, "before the history was rewritten"), ("v2.3.0", 2, MARK)]
        contains = lambda release, tag: tag in ("v2.1.0", "v2.2.0", "v2.5.0")  # noqa: E731
        got = autopilot.waiting(tags, "v2.5.0", published("v2.2.0", "v2.5.0", "v2.3.0"), contains)
        self.assertEqual([t[0] for t in got], ["v2.4.0"])

    def test_the_body_names_run_deadline_artifact_and_changes(self):
        body = self.report(NOW)["body"]
        for text in ("https://example/runs/1", "Frist", "Build-Artefakt", "Handys koppeln (#515)", "v2.4.0", "v2.5.0"):
            self.assertIn(text, body)

    def test_one_comment_shortly_before_the_end_of_the_grace(self):
        self.assertEqual(self.report(NOW)["comments"], [])
        (marker, text), = self.report(self.DEADLINE - DAY)["comments"]
        self.assertIn("v2.4.0", marker)
        self.assertIn("Handys koppeln (#515)", text)
        self.assertEqual(self.report(self.DEADLINE + DAY)["comments"], [])
        self.assertEqual(self.report(self.DEADLINE - DAY, on=False)["comments"], [])

    def test_one_comment_when_it_is_overtaken(self):
        report = self.report(self.DEADLINE + DAY, overtaken=["v2.3.0", "v2.5.0"])
        (marker, text), = report["comments"]
        self.assertIn("v2.5.0", marker)
        self.assertIn("v2.5.0", text)
        self.assertIn("nicht mehr freigeben", report["body"])

    def test_no_number_left_is_said_loudly(self):
        report = autopilot.waiting_report([self.item()], "v1.99.0", "", self.DEADLINE + DAY, "", True)
        self.assertIn("erscheint keines", report["body"])

    def test_an_old_run_does_not_check_itself(self):
        self.assertIn("prüft das noch nicht selbst", self.report(NOW, overtaken=["v2.5.0"], guarded=False)["body"])

    def test_a_release_that_still_builds_is_not_waiting(self):
        run = {"status": "in_progress"}
        self.assertTrue(autopilot.building(run, NOW - 3600, NOW))
        self.assertFalse(autopilot.building(run, NOW - 2 * DAY, NOW))  # it hangs
        self.assertFalse(autopilot.building({"status": "waiting"}, NOW - 3600, NOW))
        self.assertFalse(autopilot.building(None, NOW - 3600, NOW))

    def test_an_expired_artifact_cannot_be_published(self):
        self.assertIn("abgelaufen", self.report(NOW, expires=0)["body"])

    def test_a_title_does_not_call_people(self):
        self.assertNotIn("@someone", self.report(NOW, changes=["Danke @someone (#1)"])["body"])


class FakeIssues:
    """gh for one label: issues with their comments, and what was called."""

    def __init__(self, *issues):
        self.issues = [dict({"state": "OPEN", "comments": []}, **i) for i in issues]
        self.calls = []

    def __call__(self, *args):
        import json
        self.calls.append(args[:2])
        value = lambda name: args[args.index(name) + 1]  # noqa: E731
        if args[:2] == ("issue", "list"):
            return json.dumps([{k: i[k] for k in ("number", "state", "body")} for i in reversed(self.issues)])
        if args[:2] == ("issue", "create"):
            self.issues.append({"number": 90 + len(self.issues), "state": "OPEN", "body": value("--body"), "comments": []})
            return f"https://github.com/o/r/issues/{self.issues[-1]['number']}\n"
        if args[0] == "label":
            return ""
        issue = next(i for i in self.issues if str(i["number"]) == args[2])
        if args[:2] == ("issue", "view"):
            return json.dumps({"comments": [{"body": c} for c in issue["comments"]]})
        if args[:2] == ("issue", "edit"):
            issue["body"] = value("--body")
        elif args[:2] == ("issue", "comment"):
            issue["comments"].append(value("--body"))
        elif args[:2] == ("issue", "close"):
            issue["state"] = "CLOSED"
        else:
            raise AssertionError(args)
        return ""


class SyncTest(unittest.TestCase):
    def report(self, tag="v2.4.0", body="b", comments=()):
        return {"title": "t", "tags": [tag], "body": autopilot.names_marker([tag]) + body, "comments": list(comments)}

    def test_one_issue_whose_text_is_kept_up_to_date(self):
        gh = FakeIssues()
        autopilot.sync(self.report(), "", gh)
        autopilot.sync(self.report(body="new"), "", gh)
        autopilot.sync(self.report(body="new"), "", gh)
        self.assertEqual(len(gh.issues), 1)
        self.assertIn("new", gh.issues[0]["body"])
        self.assertEqual(gh.calls.count(("issue", "edit")), 1)
        self.assertEqual(gh.issues[0]["comments"], [])

    def test_a_comment_is_written_once(self):
        gh = FakeIssues()
        for _ in range(3):
            autopilot.sync(self.report(comments=[("<!-- v2.4.0 frist -->", "bald")]), "", gh)
        self.assertEqual(len(gh.issues[0]["comments"]), 1)
        autopilot.sync(self.report(comments=[("<!-- v2.4.0 überholt v2.5.0 -->", "weg")]), "", gh)
        self.assertEqual(len(gh.issues[0]["comments"]), 2)

    def test_closed_with_a_reason_when_nothing_waits(self):
        gh = FakeIssues({"number": 7, "body": autopilot.names_marker(["v2.4.0"])})
        autopilot.sync(None, "v2.4.0 steckt in v2.6.0.", gh)
        self.assertEqual(gh.issues[0]["state"], "CLOSED")
        self.assertIn("v2.6.0", gh.issues[0]["comments"][0])
        calls = len(gh.calls)
        autopilot.sync(None, "", gh)
        self.assertEqual(gh.calls[calls:], [("issue", "list")])

    def test_an_issue_the_owner_closed_stays_closed(self):
        gh = FakeIssues({"number": 7, "state": "CLOSED", "body": autopilot.names_marker(["v2.4.0"])})
        autopilot.sync(self.report(comments=[("<!-- v2.4.0 überholt v2.5.0 -->", "weg")]), "", gh)
        self.assertEqual((len(gh.issues), gh.issues[0]["state"]), (1, "CLOSED"))
        self.assertEqual(len(gh.issues[0]["comments"]), 1)  # overtaken: never silently
        autopilot.sync(self.report("v2.6.0"), "", gh)
        self.assertEqual(len(gh.issues), 2)


class GuardTest(unittest.TestCase):
    def guard(self, version="0.45.2", parents=("a",), tags=("v0.45.1",), changed=("build/debian-security.txt",), pub=("v0.45.1",)):
        return autopilot.guard(version, list(parents), list(tags), list(changed), published(*pub))[0]

    def test_a_patch_that_changes_the_list_alone_is_allowed(self):
        self.assertTrue(self.guard())

    def test_it_names_the_release_it_was_cut_from(self):
        # What publishable compares with: a 2.4 published before the build
        # started must stop a 2.5 cut from 2.3, too.
        self.assertEqual(autopilot.guard("2.5.0", ["a"], ["v2.3.0"], [autopilot.MARKER_FILE], published("v2.3.0", "v2.4.0"))[2], "v2.3.0")
        self.assertEqual(autopilot.guard("2.5.0", ["a"], ["v2.3.0"], ["x"], published("v2.3.0"))[2], "")

    def test_anything_else_needs_the_owner(self):
        self.assertFalse(self.guard(changed=("build/debian-security.txt", "backend/main.go")))
        self.assertFalse(self.guard(changed=("build/mkosi.conf",)))
        self.assertFalse(self.guard(changed=()))
        self.assertFalse(self.guard(version="0.46.0"))  # not a patch of 0.45.1
        self.assertFalse(self.guard(version="0.45.1"))  # not later
        self.assertFalse(self.guard(version="0.45.2-beta.1"))
        self.assertFalse(self.guard(pub=()))  # the parent was never published
        self.assertFalse(self.guard(tags=()))  # the parent is no release at all
        self.assertFalse(self.guard(parents=("a", "b")))  # a merge

    def test_guard_from_0_72_wants_the_next_minor_version(self):
        ok = dict(tags=("v0.74.0",), pub=("v0.74.0",))
        self.assertTrue(self.guard(version="0.75.0", **ok))
        self.assertTrue(self.guard(version="0.76.0", **ok))  # 0.75.0 was taken
        self.assertTrue(self.guard(version="1.0.0", tags=("v0.100.0",), pub=("v0.100.0",)))
        self.assertTrue(self.guard(version="2.0.0", tags=("v1.99.0",), pub=("v1.99.0",)))
        self.assertFalse(self.guard(version="2.0.0", tags=("v1.5.0",), pub=("v1.5.0",)))
        self.assertFalse(self.guard(version="1.1.0", tags=("v0.100.0",), pub=("v0.100.0",)))
        self.assertFalse(self.guard(version="0.74.1", **ok))  # no third number any more
        self.assertFalse(self.guard(version="0.75.1", **ok))
        self.assertFalse(self.guard(version="1.0.0", **ok))  # another major version
        self.assertFalse(self.guard(version="0.74.0", **ok))  # not later
        self.assertFalse(self.guard(version="0.75.0", tags=("v0.74.0",), pub=()))
        self.assertFalse(self.guard(version="0.75.0", changed=("backend/main.go",), **ok))
        # The last three-part release may be followed by a two-part one.
        self.assertTrue(self.guard(version="0.72.0", tags=("v0.71.1",), pub=("v0.71.1",)))


class VerifyTest(unittest.TestCase):
    LIST = """Debian updates for the image of TitanOS 0.45.1 (latest release 0.45.1).
A full release (not an app release) brings them.
Checked on 2026-11-03.

linux-image-amd64: 6.12.113-1 -> 6.12.115-2
openssl: 3.5.1-1 -> 3.5.1-1+deb13u1

Image with the newer kernel (trixie-backports):
linux-image-amd64: 7.2.11-1~bpo13+1 -> 7.2.13-1~bpo13+1
"""

    def test_sections_of_the_list(self):
        base, variant = autopilot.listed(self.LIST)
        self.assertEqual(base, [("linux-image-amd64", "6.12.115-2"), ("openssl", "3.5.1-1+deb13u1")])
        self.assertEqual(variant, [("linux-image-amd64", "7.2.13-1~bpo13+1")])

    @unittest.skipUnless(shutil.which("dpkg"), "dpkg compares Debian versions")
    def test_an_image_without_the_update_fails(self):
        base, _ = autopilot.listed(self.LIST)
        image = [{"ecosystem": "Debian", "name": "linux-image-amd64", "version": "6.12.113-1"},
                 {"ecosystem": "Debian", "name": "openssl", "version": "3.5.1-1+deb13u2"}]
        self.assertEqual(autopilot.missing(base, image, autopilot.dpkg_at_least),
                         [("linux-image-amd64", "6.12.115-2", "6.12.113-1")])
        image[0]["version"] = "6.12.115-2"
        self.assertEqual(autopilot.missing(base, image, autopilot.dpkg_at_least), [])
        self.assertEqual(autopilot.missing(base, image[:1], autopilot.dpkg_at_least),
                         [("openssl", "3.5.1-1+deb13u1", None)])


class GitTest(unittest.TestCase):
    """The commands of plan, pending and guard on a real repository."""

    def git(self, *args):
        # Without the developer's git settings (signed commits and tags).
        subprocess.run(["git", *args], cwd=self.dir, check=True, capture_output=True,
                       env={**os.environ, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
                            "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"})

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = self.tmp.name
        self.git("init", "-q")
        Path(self.dir, "build").mkdir()
        Path(self.dir, "build/mkosi.conf").write_text("x\n")
        self.git("add", ".")
        self.git("commit", "-qm", "release")
        self.git("tag", "-a", "v0.45.1", "-m", "Ein volles Systemupdate")
        Path(self.dir, "build/debian-security.txt").write_text("linux-image-amd64: 1 -> 2\n")
        self.git("add", ".")
        self.git("commit", "-qm", "security")
        self.git("tag", "-a", "v0.45.2", "-m", MARK + "\n\nbody")
        self.cwd = os.getcwd()
        os.chdir(self.dir)

    def tearDown(self):
        os.chdir(self.cwd)
        self.tmp.cleanup()

    def test_tags_and_their_subjects(self):
        tags = {name: subject for name, _, subject in autopilot.local_tags()}
        self.assertEqual(tags, {"v0.45.1": "Ein volles Systemupdate", "v0.45.2": MARK})
        self.assertEqual(autopilot.pending(autopilot.local_tags(), published("v0.45.1")), "v0.45.2")

    def test_guard_reads_parent_tag_and_change(self):
        parents = autopilot.git("rev-list", "--parents", "-n", "1", "HEAD").split()[1:]
        tags = autopilot.git("tag", "--points-at", parents[0]).split()
        changed = autopilot.head_change()
        self.assertEqual((tags, changed), (["v0.45.1"], ["build/debian-security.txt"]))
        self.assertTrue(autopilot.guard("0.45.2", parents, tags, changed, published("v0.45.1"))[0])

    def test_the_release_a_tag_was_cut_from(self):
        self.assertEqual(autopilot.based_on("v0.45.2"), ["v0.45.1"])
        self.assertEqual(autopilot.based_on("v0.45.1"), [])  # the first commit

    def test_what_a_security_release_leaves_behind(self):
        # The owner's tag beside the autopilot's: a pull request merged with
        # and one without a merge commit.
        self.git("switch", "-q", "--detach", "v0.45.1")
        self.git("switch", "-q", "-c", "feature")
        self.git("commit", "-q", "--allow-empty", "-m", "a step of the work")
        self.git("switch", "-q", "--detach", "v0.45.1")
        self.git("merge", "-q", "--no-ff", "feature", "-m", "Merge pull request #7 from ra5on/feature\n\nHandys koppeln")
        self.git("commit", "-q", "--allow-empty", "-m", "README: Stand 0.46 (#8)\n\n* more")
        self.git("tag", "-a", "v0.46.0", "-m", "TitanOS 0.46")
        self.assertEqual(autopilot.changes("v0.45.2", "v0.46.0"), ["README: Stand 0.46 (#8)", "Handys koppeln (#7)"])
        self.assertFalse(autopilot.contains("v0.45.2", "v0.46.0"))
        self.assertTrue(autopilot.contains("v0.45.2", "v0.45.1"))
        text = autopilot.left_behind(autopilot.local_tags(), "v0.45.2", published("v0.45.1", "v0.45.2"))
        for part in ("0.46", "Handys koppeln (#7)", "README: Stand 0.46 (#8)"):
            self.assertIn(part, text)
        self.assertNotIn("a step of the work", text)
        self.assertEqual(autopilot.left_behind(autopilot.local_tags(), "v0.46.0", published("v0.46.0")), "")

    def test_a_file_renamed_to_the_marker_is_no_security_update(self):
        # Review 1.02: git's rename detection listed only the marker, and
        # the guard let a moved build file through without approval.
        self.git("rm", "-q", "build/debian-security.txt")
        self.git("commit", "-qm", "again")
        self.git("tag", "-a", "v0.45.3", "-m", "Ein volles Systemupdate")
        self.git("mv", "build/mkosi.conf", "build/debian-security.txt")
        self.git("commit", "-qm", "moved")
        parents = autopilot.git("rev-list", "--parents", "-n", "1", "HEAD").split()[1:]
        tags = autopilot.git("tag", "--points-at", parents[0]).split()
        changed = autopilot.head_change()
        self.assertIn("build/mkosi.conf", changed)
        self.assertFalse(autopilot.guard("0.45.4", parents, tags, changed, published("v0.45.3"))[0])


class WorkflowTest(unittest.TestCase):
    """What the workflows make of the commands above."""

    AUTOPILOT = (REPO / ".github/workflows/autopilot.yml").read_text()
    RELEASE = (REPO / ".github/workflows/release.yml").read_text()

    def step(self, text, name):
        start = text.index(f"- name: {name}")
        end = text.find("\n      - ", start)
        return text[start:end if end > 0 else None]

    def test_the_report_runs_every_night_with_the_newest_script(self):
        step = self.step(self.AUTOPILOT, "Releases of the owner that wait")
        self.assertIn("!cancelled()", step)
        self.assertNotIn("updates", step)
        # The cut switches the checkout to the last release, whose script may
        # not know the command yet.
        self.assertIn('"$RUNNER_TEMP/autopilot.py" owner-waiting', step)
        self.assertLess(self.AUTOPILOT.index('cp scripts/autopilot.py "$RUNNER_TEMP/autopilot.py"'), self.AUTOPILOT.index("git switch"))
        self.assertLess(self.AUTOPILOT.index("git push origin \"refs/tags/$TAG\""), self.AUTOPILOT.index(step))

    def test_the_build_is_kept_as_long_as_an_approval_may_take(self):
        artifact = self.RELEASE[self.RELEASE.index("'release' || 'release-rehearsal'"):]
        self.assertIn("retention-days: ${{ env.REAL_TAG == 'true' && 30 || 7 }}", artifact[:600])

    def failed(self, event, security="", approvals="[]", issue=""):
        """Runs the report of autopilot-failed against a fake gh; returns its calls."""
        text = self.RELEASE[self.RELEASE.index("\n  autopilot-failed:"):]
        script = textwrap.dedent(text[text.index("run: |\n") + 7:])
        with tempfile.TemporaryDirectory() as tmp:
            gh = Path(tmp, "gh")
            gh.write_text("""#!/bin/bash
case "$1 $2" in
  "api repos/"*) jq -r "${@: -1}" <<<"$APPROVALS" ;;
  "issue list") echo "$ISSUE" ;;
  "label create") ;;
  *) printf '%s\\n' "$*" >> "$CALLS" ;;
esac
""")
            gh.chmod(0o755)
            calls = Path(tmp, "calls")
            calls.touch()
            subprocess.run(["bash", "-e", "-c", script], check=True, capture_output=True, text=True, env={
                **os.environ, "PATH": f"{tmp}:{os.environ['PATH']}", "CALLS": str(calls), "APPROVALS": approvals, "ISSUE": issue,
                "GITHUB_EVENT_NAME": event, "SECURITY": security, "GITHUB_REF_NAME": "v2.4.0", "GITHUB_REPOSITORY": "o/r",
                "GITHUB_RUN_ID": "1", "RUN": "https://example/runs/1"})
            return calls.read_text()

    @unittest.skipUnless(shutil.which("jq"), "jq evaluates the approvals")
    def test_a_failed_tag_of_the_owner_is_reported_too(self):
        self.assertIn("push", self.RELEASE[self.RELEASE.index("\n  autopilot-failed:"):].split("needs:")[0])
        self.assertIn("issue create --label autopilot --title v2.4.0 nicht", self.failed("push", "false"))
        self.assertIn("--title Autopilot: v2.4.0 nicht", self.failed("workflow_dispatch", "true"))
        self.assertIn("--title Autopilot: v2.4.0 nicht", self.failed("workflow_dispatch"))  # failed before the guard
        self.assertIn("issue comment 12", self.failed("push", "false", issue="12"))

    @unittest.skipUnless(shutil.which("jq"), "jq evaluates the approvals")
    def test_a_refused_approval_is_no_failure(self):
        self.assertEqual(self.failed("push", "false", approvals='[{"state":"rejected"}]'), "")
        self.assertIn("issue create", self.failed("push", "false", approvals='[{"state":"approved"}]'))

    def test_a_failure_does_not_hide_in_a_pipe(self):
        # The shell of a run block has no pipefail.
        for text in (self.AUTOPILOT, self.RELEASE):
            for line in text.splitlines():
                if "autopilot.py" in line and "python3" in line:
                    self.assertNotIn(" | ", line)

    def test_the_tag_message_names_what_it_leaves_behind(self):
        step = self.step(self.AUTOPILOT, "Cut the security release and start its release workflow")
        self.assertLess(step.index("autopilot.py\" left-behind"), step.index("git switch"))
        self.assertIn('cat "$RUNNER_TEMP/left-behind.md"', step)

    def test_publish_checks_before_signing_and_before_going_public(self):
        publish = self.RELEASE[self.RELEASE.index("\n  publish:"):self.RELEASE.index("\n  autopilot-failed:")]
        first = publish.index("autopilot.py publishable")
        second = publish.index("autopilot.py publishable", first + 1)
        self.assertLess(first, publish.index("scripts/sign-release.sh"))
        self.assertLess(publish.index("gh release upload"), second)
        between = publish[second:publish.index("gh release edit")]
        self.assertLessEqual(between.count("\n"), 1)
        # A tag that can no longer come out does not build for two hours first.
        self.assertIn("autopilot.py publishable", self.RELEASE[:self.RELEASE.index("\n  publish:")])


if __name__ == "__main__":
    unittest.main()
