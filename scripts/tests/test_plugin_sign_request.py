"""Run the release monitor's actual shell with a fake clock and GitHub API."""
import json
import os
import shutil
import subprocess
import tempfile
import textwrap
import unittest
from pathlib import Path

WORKFLOWS = Path(__file__).resolve().parents[2] / ".github/workflows"
WATCH = (WORKFLOWS / "plugin-sign-request.yml").read_text()
RELEASE = (WORKFLOWS / "release.yml").read_text()
STEP = "Plugin sets for the kernel of this image"

# Each poll takes one answer, including simulated network errors. No real
# network access, sleeping, token or workflow dispatch, even on a test failure.
FAKES = r"""
sleep() { SECONDS=$((SECONDS + $1)); }
gh() {
  test "$GH_TOKEN" = local-actions || return 80
  if [[ "$1" == api ]]; then
    [[ "$2" == repos/test/TitanOS/actions/runs/99/attempts/2/jobs && "$3" == --jq ]] || return 81
    read -r reply || return 82
    [[ "$reply" != error ]] || return 83
    jq -r "$4" <<<"$reply"
  elif [[ "$*" == "workflow run plugin-sign.yml --repo test/TitanOS --ref main" ]]; then
    echo request
    return "$DISPATCH_CODE"
  else
    echo "unexpected call: $*" >&2
    return 84
  fi
}
"""


def job(status, build="in_progress"):
    steps = [{"name": STEP, "status": status}] if status else []
    return json.dumps({"jobs": [{"name": "Release image", "status": build, "steps": steps}]})


class RequestTest(unittest.TestCase):
    def test_isolated_from_pull_requests_and_signing_credentials(self):
        for condition in ("head_repository.full_name == github.repository", "path == '.github/workflows/release.yml'",
                          "startsWith(github.event.workflow_run.head_branch, 'v')",
                          "event == 'push'", "event == 'workflow_dispatch'", "types: [in_progress]",
                          "actions: write", "GH_TOKEN: ${{ github.token }}"):
            self.assertIn(condition, WATCH)
        for forbidden in ("secrets.", "checkout@", "download-artifact@", "auto=true", "pull_request"):
            self.assertNotIn(forbidden, WATCH)
        self.assertIn("name: " + STEP, RELEASE)
        self.assertIn("gh api repos/ra5on/TitanOS-Plugins/dispatches", RELEASE)
        self.assertNotIn("gh workflow run plugin-sign.yml", RELEASE)

    def simulate(self, answers, dispatch_code=0, expected=0):
        script = textwrap.dedent(WATCH.split("        run: |\n", 1)[1])
        env = dict(os.environ, GH_TOKEN="local-actions", GITHUB_REPOSITORY="test/TitanOS",
                   RUN_ID="99", ATTEMPT="2", DISPATCH_CODE=str(dispatch_code))
        with tempfile.TemporaryDirectory() as cwd:
            result = subprocess.run(["bash", "-c", FAKES + script], cwd=cwd, env=env,
                                    input="\n".join(answers) + "\n", text=True, capture_output=True, timeout=5)
        self.assertEqual(result.returncode, expected, result.stderr + result.stdout)
        self.assertNotIn("unexpected call:", result.stderr)
        return result.stdout.splitlines()

    @unittest.skipUnless(shutil.which("jq"), "jq evaluates the workflow's job query")
    def test_only_during_plugin_wait_and_at_most_every_ten_minutes(self):
        requests = self.simulate(['{"jobs":[]}', job("pending")] + [job("in_progress")] * 6 + [job("completed")])
        self.assertEqual(requests, ["request", "request"])

    @unittest.skipUnless(shutil.which("jq"), "jq evaluates the workflow's job query")
    def test_skipped_or_finished_build_never_dispatches(self):
        for end in (job("completed"), job(None, "completed"), job("in_progress", "completed"),
                    '{"jobs":[{"name":"publish","status":"in_progress"}]}'):
            self.assertEqual(self.simulate([end]), [])

    @unittest.skipUnless(shutil.which("jq"), "jq evaluates the workflow's job query")
    def test_transient_api_error_and_rejected_dispatch_do_not_flood(self):
        lines = self.simulate(["error"] + [job("in_progress")] * 5 + [job("completed")], dispatch_code=1)
        self.assertEqual(lines.count("request"), 1)
        self.assertTrue(any("dispatch failed" in line for line in lines))

    def test_repeated_api_errors_stop(self):
        lines = self.simulate(["error"] * 5, expected=1)
        self.assertNotIn("request", lines)


if __name__ == "__main__":
    unittest.main()
