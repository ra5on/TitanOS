"""scripts/test-ui-all.mjs and the jobs of build.yml that run it: every UI
check has a group, the parts together run each of them once, and a broken
check cannot pass unnoticed."""
import json
import os
import re
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
SCRIPT = REPO / "scripts/test-ui-all.mjs"
BUILD = (REPO / ".github/workflows/build.yml").read_text()


@unittest.skipUnless(shutil.which("node"), "node not installed")
class ListTest(unittest.TestCase):
    def ask(self, code):
        script = f"import {{ groups, listProblems, shard }} from {json.dumps(SCRIPT.as_uri())};\n" \
                 f"console.log(JSON.stringify({code}));"
        result = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True, timeout=60)
        self.assertEqual(result.returncode, 0, result.stderr)
        return json.loads(result.stdout)

    def test_every_check_has_a_group(self):
        files = sorted(p.name for p in (REPO / "scripts").glob("test-ui-*.mjs"))
        self.assertEqual(self.ask(f"listProblems({json.dumps(files)})"), [])

    def test_a_new_a_missing_and_a_doubled_check_are_errors(self):
        lists = '{ chromium: ["a", "b", "b"], helper: ["all"] }'
        problems = self.ask(f'listProblems(["test-ui-a.mjs", "test-ui-new.mjs", "test-ui-all.mjs", "other.mjs"], {lists})')
        self.assertEqual(len(problems), 4, problems)
        self.assertIn("test-ui-new.mjs", problems[0])

    def test_the_parts_run_every_check_once_and_take_equally_long(self):
        times = json.loads((REPO / "scripts/test-ui-times.json").read_text())
        parts = self.ask("[1, 2, 3, 4].map((i) => shard(groups.chromium, i, 4, %s))" % json.dumps(times))
        names = self.ask("groups.chromium")
        self.assertEqual(sorted(n for part in parts for n in part), sorted(names))
        sums = [sum(times.get(n, 0) for n in part) for part in parts]
        self.assertLess(max(sums) - min(sums), 30, sums)


@unittest.skipUnless(shutil.which("node"), "node not installed")
class RunTest(unittest.TestCase):
    """The run itself, with small checks in a copy of the script."""

    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        scripts = self.tmp / "scripts"
        scripts.mkdir()
        shutil.copy(REPO / "scripts/notes-preview-static.mjs", scripts)
        text = SCRIPT.read_text()
        text = re.sub(r"const CHROMIUM = `.*?`", "const CHROMIUM = `good once bad slow`", text, flags=re.S)
        text = re.sub(r"const (WEBKIT|TITAND) = `.*?`", r"const \1 = `other-\1`", text, flags=re.S)
        text = re.sub(r"const HELPERS = `.*?`", "const HELPERS = `all`", text, flags=re.S)
        text = re.sub(r"const MANUAL = \{.*?\n\}", "const MANUAL = {}", text, flags=re.S)
        text = re.sub(r"const QUARANTINE = \{.*?\n\}", 'const QUARANTINE = { sick: "Grund" }', text, flags=re.S)
        text = re.sub(r"const LIMITS = \{.*?\}", "const LIMITS = { slow: 1 }", text)
        (scripts / "test-ui-all.mjs").write_text(text)
        (scripts / "test-ui-times.json").write_text("{}")
        (self.tmp / "dist").mkdir()
        (self.tmp / "dist/index.html").write_text("<title>UI</title>")
        checks = {
            "good": 'const r = await fetch(process.env.UI_URL + "/any/page"); if (!(await r.text()).includes("UI")) throw Error();'
                    'if (process.env.UI_LOGIN) throw Error("foreign variable");'
                    'if ((await fetch(process.env.UI_URL + "/api/v1/session")).status !== 500) throw Error();',
            "once": f'import {{ existsSync, writeFileSync }} from "node:fs"; const f = {json.dumps(str(self.tmp / "seen"))};'
                    'if (!existsSync(f)) { writeFileSync(f, ""); process.exit(3); }',
            "bad": 'console.log("what went wrong"); process.exit(1);',
            "slow": "setTimeout(() => {}, 60000);",
            "sick": "process.exit(1);", "other-WEBKIT": "", "other-TITAND": "",
        }
        for name, code in checks.items():
            (scripts / f"test-ui-{name}.mjs").write_text(code)

    def run_all(self, *args):
        env = dict(os.environ, UI_LOGIN="left:over", GITHUB_STEP_SUMMARY=str(self.tmp / "summary"))
        env.pop("GITHUB_ACTIONS", None)
        result = subprocess.run(["node", str(self.tmp / "scripts/test-ui-all.mjs"), "--dist", str(self.tmp / "dist"),
                                 "--out", str(self.tmp / "out"), *args], env=env, capture_output=True, text=True, timeout=60)
        self.output = result.stdout + result.stderr
        return result.returncode

    def test_what_fails_is_said_and_kept(self):
        self.assertEqual(self.run_all("--jobs", "2"), 1)
        summary = (self.tmp / "summary").read_text()
        self.assertIn("1 bestanden, 1 wacklig, 2 gescheitert", summary)
        self.assertRegex(summary, r"WACKLIG\*\* `test-ui-once`")
        self.assertRegex(summary, r"GESCHEITERT\*\* `test-ui-slow`: nach 1 s abgebrochen")
        self.assertRegex(summary, r"Quarantäne, nicht gelaufen: `test-ui-sick`: Grund")
        self.assertIn("what went wrong", self.output)
        kept = sorted(p.name for p in (self.tmp / "out").iterdir() if p.is_dir())
        self.assertEqual(kept, ["bad", "bad.2", "once", "once.2", "slow", "slow.2"])

    def test_all_good_is_green_and_leaves_nothing(self):
        self.assertEqual(self.run_all("good"), 0, self.output)
        self.assertEqual([p.name for p in (self.tmp / "out").iterdir()], ["results-1-1.json"])

    def test_a_check_without_a_group_stops_the_run(self):
        (self.tmp / "scripts/test-ui-new.mjs").write_text("")
        self.assertEqual(self.run_all("good"), 2)
        self.assertIn("test-ui-new.mjs", self.output)


class BuildWorkflowTest(unittest.TestCase):
    def test_every_part_of_every_group_runs(self):
        runs = re.findall(r"\{part: (\S+), browser: (\w+), run: (.+?)\}", BUILD)
        chromium = [re.search(r"--shard (\d+)/(\d+)", run).groups() for _, _, run in runs if "--group chromium" in run]
        count = {n for _, n in chromium}
        self.assertEqual(len(count), 1, chromium)
        self.assertEqual([i for i, _ in chromium], [str(i + 1) for i in range(int(count.pop()))])
        self.assertIn(("webkit", "webkit", "--group webkit"), runs)
        self.assertIn(("titand", "chromium", "--group titand"), runs)
        self.assertIn("fail-fast: false", BUILD)

    def test_the_required_check_keeps_its_name(self):
        self.assertRegex(BUILD, r"(?m)^  build:$")

    def test_one_result_for_all_parts(self):
        job = BUILD[BUILD.index("\n  ui-ok:\n"):]
        self.assertIn("if: always()", job)
        self.assertIn("needs: [ui-titand, ui]", job)
        script = re.search(r'(?m)^ +(\[ "\$RESULTS" = .*)$', job)[1]
        for results, passed in (("success success", True), ("success failure", False), ("success cancelled", False),
                                ("failure skipped", False), ("", False)):
            code = subprocess.run(["bash", "-c", script], env={"RESULTS": results}).returncode
            self.assertEqual(code == 0, passed, results)


if __name__ == "__main__":
    unittest.main()
