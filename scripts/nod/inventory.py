#!/usr/bin/env python3
"""Package lists of the Nod images (PLAN §149), for licenses and GPL sources.

TitanOS publishes the Nod images itself, so it distributes what is in them:
Debian packages (GPL among them), Python and npm packages, and Nod. For each
image this writes what is installed, so that scripts/third-party-licenses.py
(mode "nod") can list every component with its source:

  <out>/debian-<image>.txt   dpkg: package version source source-version
  <out>/python-workspace.txt pip: name version (all virtual environments)
  <out>/npm-<image>.txt      npm: name version license (from package.json)
  <out>/nod.json             Nod's tag, commit and source address

  python3 scripts/nod/inventory.py --out build/nod/packages --tag nod-v0.10.6 \\
      --commit <sha> --server <image> --browser <image> --workspace <image>
"""

import argparse
import json
import subprocess
from pathlib import Path

DPKG = r"dpkg-query -W -f='${Package} ${Version} ${source:Package} ${source:Version}\n'"
NPM = r"""node -e '
const fs=require("fs"),path=require("path");const seen=new Set();
function walk(d){let es;try{es=fs.readdirSync(d,{withFileTypes:true})}catch{return}
for(const e of es){if(!e.isDirectory())continue;const p=path.join(d,e.name);
if(e.name.startsWith("@")){walk(p);continue}
const f=path.join(p,"package.json");if(fs.existsSync(f)){try{const j=JSON.parse(fs.readFileSync(f));
if(j.name&&j.version){const l=typeof j.license==="string"?j.license:(j.license&&j.license.type)||"UNKNOWN";
seen.add(j.name+" "+j.version+" "+l.replace(/\s+/g,""))}}catch{}}
walk(path.join(p,"node_modules"))}}
for(const r of process.argv.slice(1))walk(r);
console.log([...seen].sort().join("\n"))' """
PIP = r"for p in /opt/*/bin/pip; do $p list --format=freeze 2>/dev/null; done | sed 's/==/ /' | sort -u"


def run(image, script):
    out = subprocess.run(["docker", "run", "--rm", "--network", "none", "--entrypoint", "sh", image, "-c", script],
                         capture_output=True, text=True, check=True).stdout
    lines = [line for line in out.splitlines() if line.strip()]
    if not lines:
        raise SystemExit(f"{image}: empty list for {script[:30]}")
    return "\n".join(lines) + "\n"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True, type=Path)
    ap.add_argument("--tag", required=True)
    ap.add_argument("--commit", required=True)
    ap.add_argument("--server", required=True)
    ap.add_argument("--browser", required=True)
    ap.add_argument("--workspace", required=True)
    args = ap.parse_args()
    args.out.mkdir(parents=True, exist_ok=True)
    images = {"server": args.server, "browser": args.browser, "workspace": args.workspace}
    for name, image in images.items():
        (args.out / f"debian-{name}.txt").write_text(run(image, DPKG), encoding="utf-8")
    (args.out / "npm-server.txt").write_text(run(args.server, NPM + "/app/node_modules"), encoding="utf-8")
    (args.out / "python-workspace.txt").write_text(run(args.workspace, PIP), encoding="utf-8")
    (args.out / "nod.json").write_text(json.dumps({
        "name": "Nod", "tag": args.tag, "commit": args.commit, "license": "Apache-2.0",
        "source": f"https://github.com/n8n-io/nod/tree/{args.commit}",
        "notice": f"https://github.com/n8n-io/nod/blob/{args.commit}/NOTICE",
    }, indent=2) + "\n", encoding="utf-8")
    for f in sorted(args.out.iterdir()):
        print(f"{f.name}: {len(f.read_text(encoding='utf-8').splitlines())} lines")


if __name__ == "__main__":
    main()
