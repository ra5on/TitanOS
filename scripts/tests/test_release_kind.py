"""Which tags become app releases."""
import importlib.util
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("release_kind", REPO / "scripts/release-kind.py")
kind = importlib.util.module_from_spec(spec)
spec.loader.exec_module(kind)

RELEASES = {
    "v0.7.2": {"tag": "v0.7.2"},  # before app updates
    "v0.8.0": {"tag": "v0.8.0", "app": {"base": "0.8.0"}},
    "v0.8.1": {"tag": "v0.8.1", "app": {"base": "0.8.0"}},
}
TAGS = ["v0.7.2", "v0.8.0", "v0.8.1", "v0.8.3-beta.1"]


def fetch(_source, tag):
    return RELEASES.get(tag)


class ReleaseKindTest(unittest.TestCase):
    def decide(self, version, changed, message=""):
        return kind.decide(version, message, "https://example", changed_since=lambda tag: changed, fetch=fetch, tags=TAGS)

    def test_only_titand_changed_is_an_app_release_on_the_newest_base(self):
        result = self.decide("0.8.2", ["backend/internal/vm/vm.go", "web/src/routes/vms/+page.svelte", "docs/releases/v0.8.2.md", "README.md"])
        self.assertEqual(result[:2], ("app", "0.8.0"))

    def test_the_example_agent_is_not_part_of_the_image(self):
        result = self.decide("0.8.2", ["backend/x.go", "examples/agent/agent.py", ".github/workflows/agent.yml"])
        self.assertEqual(result[:2], ("app", "0.8.0"))

    def test_the_release_workflow_is_not_part_of_the_image(self):
        result = self.decide("0.8.2", ["web/src/app.css", ".github/workflows/release.yml"])
        self.assertEqual(result[:2], ("app", "0.8.0"))

    def test_plugin_signing_is_not_part_of_the_image(self):
        result = self.decide("0.8.2", ["web/src/app.css", ".github/workflows/plugin-sign.yml",
                                       ".github/workflows/plugin-sign-request.yml", "scripts/plugin-catalog.py"])
        self.assertEqual(result[:2], ("app", "0.8.0"))

    def test_the_contributor_agreement_is_not_part_of_the_image(self):
        result = self.decide("0.8.2", ["web/src/app.css", "CLA.md", "CONTRIBUTING.md"])
        self.assertEqual(result[:2], ("app", "0.8.0"))

    def test_kept_npm_license_texts_are_not_part_of_the_image(self):
        result = self.decide("0.8.2", ["web/package-lock.json", "scripts/licenses/@rolldown_binding-linux-x64-gnu@1.2.19/LICENSE"])
        self.assertEqual(result[:2], ("app", "0.8.0"))

    def test_the_repack_script_is_not_part_of_the_image(self):
        result = self.decide("0.8.2", ["web/src/app.css", "scripts/repack-release.py"])
        self.assertEqual(result[:2], ("app", "0.8.0"))

    def test_the_viewer_image_is_not_part_of_the_system_image(self):
        result = self.decide("0.8.2", ["backend/internal/viewer/manager.go", "viewer/Dockerfile", "viewer/policies.json", "scripts/build-viewer-image.sh"])
        self.assertEqual(result[:2], ("app", "0.8.0"))
        # A build file of the image still makes a full release.
        self.assertEqual(self.decide("0.8.2", ["viewer/Dockerfile", "build/mkosi.conf"])[:2], ("system", "0.8.2"))

    def test_the_web_apps_are_not_part_of_the_system_image(self):
        changed = ["backend/internal/webapps/manager.go", "webapps/catalog.json", "scripts/fetch-webapps.py",
                   "scripts/tests/test_fetch_webapps.py", "scripts/make-release.sh", "THIRD_PARTY_LICENSES"]
        self.assertEqual(self.decide("0.8.2", changed)[:2], ("app", "0.8.0"))

    def test_the_cleanup_of_the_repository_is_no_system_change(self):
        changed = ["backend/x.go", ".gitignore",
                   "shellcheck_py-0.11.0.1-py2.py3-none-manylinux1_x86_64.manylinux2014_x86_64.manylinux_2_17_x86_64.manylinux_2_5_x86_64.whl"]
        self.assertEqual(self.decide("0.8.2", changed)[:2], ("app", "0.8.0"))
        # The checks of the QEMU storage test run in CI only.
        self.assertEqual(self.decide("0.8.2", ["scripts/workflows023_smoke.py"])[:2], ("app", "0.8.0"))
        # The QEMU test of full system updates and its step in the workflow
        # (PLAN 76, F-13-7) run in CI only.
        self.assertEqual(self.decide("0.8.2", ["scripts/smoke-system-update.py", "scripts/interrupted_system_smoke.py", ".github/workflows/release.yml", "docs/RELEASING.md"])[:2], ("app", "0.8.0"))
        self.assertEqual(self.decide("0.8.2", ["scripts/api-layout.py", "docs/API-LAYOUT.md"])[:2], ("app", "0.8.0"))
        self.assertEqual(self.decide("0.8.2", ["DISCLAIMER.md", "README.md"])[:2], ("app", "0.8.0"))
        # The README pictures are taken against vite dev, not in the image.
        self.assertEqual(self.decide("0.8.2", ["scripts/capture-readme-screenshots.mjs"])[:2], ("app", "0.8.0"))
        # Other files at the top stay a full release.
        self.assertEqual(self.decide("0.8.2", ["backend/x.go", "Makefile"])[:2], ("system", "0.8.2"))

    def test_a_newer_go_or_node_alone_is_an_app_release(self):
        old = {"go": {"version": "1.27.3"}, "node": {"version": "24.22.1"}, "mkosi": {"version": "25.3"}}
        for new, expected in [
            (dict(old, go={"version": "1.27.4"}), ("app", "0.8.0")),
            (dict(old, go={"version": "1.27.4"}, node={"version": "24.23.0"}), ("app", "0.8.0")),
            (dict(old, go={"version": "1.27.4"}, mkosi={"version": "26"}), ("system", "0.8.2")),
            (dict(old, extra={"version": "1"}), ("system", "0.8.2")),
            (None, ("system", "0.8.2")),
        ]:
            with self.subTest(new=new):
                locks = lambda ref, new=new: new if ref == "HEAD" else old
                result = kind.decide("0.8.2", "", "https://example", changed_since=lambda tag: ["backend/x.go", "scripts/dev-toolchains.lock.json"], fetch=fetch, tags=TAGS, lock=locks)
                self.assertEqual(result[:2], expected)

    def test_changes_to_the_image_make_a_full_release(self):
        for path in ["build/mkosi.conf", "boot/entry.conf.in", "scripts/make-zip.sh", ".github/actions/image-tools/action.yml", "Makefile"]:
            with self.subTest(path=path):
                result = self.decide("0.8.2", ["backend/main.go", path])
                self.assertEqual(result[:2], ("system", "0.8.2"))
                self.assertIn(path, result[2])

    def test_tag_message_can_ask_for_a_full_release(self):
        self.assertEqual(self.decide("0.8.2", ["backend/x.go"], "Debian security updates [system]")[:2], ("system", "0.8.2"))

    def test_first_release_with_app_updates_is_a_full_one(self):
        self.assertEqual(self.decide("0.8.0", ["backend/x.go"])[:2], ("system", "0.8.0"))

    def test_an_unpublished_tag_is_skipped(self):
        # v0.8.3-beta.1 was tagged but never published.
        self.assertEqual(self.decide("0.8.3", ["web/x.ts"])[:2], ("app", "0.8.0"))

    def test_the_release_it_was_compared_with(self):
        # The publish job refuses the release when another one is the newest.
        before = lambda version: kind.newest_before(version, "https://example", fetch, TAGS)[0]  # noqa: E731
        self.assertEqual(before("0.8.2"), "v0.8.1")
        self.assertEqual(before("0.8.4"), "v0.8.1")  # v0.8.3-beta.1 never came out
        self.assertEqual(before("0.7.2"), "")

    def test_versions_sort_like_semver(self):
        self.assertLess(kind.key("0.8.0-beta.2"), kind.key("0.8.0-beta.10"))
        self.assertLess(kind.key("0.8.0-beta.10"), kind.key("0.8.0"))
        self.assertLess(kind.key("0.8.0"), kind.key("0.8.1"))
        self.assertIsNone(kind.key("latest"))


class ChangedFilesTest(unittest.TestCase):
    """Review 1.02: git's rename detection listed only the new path of a
    moved file; a file moved out of the image into docs/ made an app
    release."""

    def test_a_moved_file_lists_both_paths(self):
        env = {**os.environ, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
               "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"}
        with tempfile.TemporaryDirectory() as tmp:
            def git(*args):
                subprocess.run(["git", *args], cwd=tmp, env=env, check=True, capture_output=True)
            git("init", "-q")
            Path(tmp, "build/mkosi.extra/etc").mkdir(parents=True)
            Path(tmp, "docs").mkdir()
            Path(tmp, "build/mkosi.extra/etc/foo.conf").write_text("a\nb\nc\n")
            git("add", ".")
            git("commit", "-qm", "base")
            git("tag", "v0.1.0")
            git("mv", "build/mkosi.extra/etc/foo.conf", "docs/foo.conf")
            git("commit", "-qm", "move")
            cwd = os.getcwd()
            os.chdir(tmp)
            try:
                changed = kind.changed_files("v0.1.0")
                result = kind.decide("0.2.0", "", "https://example", changed_since=kind.changed_files,
                                     fetch=lambda _s, _t: {"app": {"base": "0.1.0"}}, tags=["v0.1.0"])
            finally:
                os.chdir(cwd)
        self.assertEqual(sorted(changed), ["build/mkosi.extra/etc/foo.conf", "docs/foo.conf"])
        self.assertEqual(result[0], "system")


if __name__ == "__main__":
    unittest.main()
