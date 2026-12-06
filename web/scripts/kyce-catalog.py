"""One published capability reference. Never includes personal data."""
import json
import pathlib
import re
import sys

root = pathlib.Path(__file__).resolve().parents[2]
assets = pathlib.Path(sys.argv[1]) / "app/src/main/assets"
api = root / "backend/internal/api"
rows = []
for f in sorted((assets / "playbooks").glob("*.json")):
    c = json.loads(f.read_text())
    rows.append({"platform": "Android", "id": c["id"], "title": c["title"],
                 "description": " ".join(c.get("donts", [])), "steps": c["steps"],
                 "example": next((e["in"] for e in c.get("examples", [])
                                  if e.get("event")=="nutzer" and isinstance(e.get("in"), str)), "")})
defs = (api/"personal_agent_tools.go").read_text().split("var personalToolDE = ")[1].split("\n}")[0]
for key, value in re.findall(r'"([\w-]+)":\s+("(?:[^"\\]|\\.)*")', defs):
    description = json.loads(value)
    rows.append({"platform":"TitanOS","id":key, "title":description.split(". ")[0],
                 "description":description})
for f in sorted((api.parent/"agent/knowledge").glob("*.md")):
    rows.append({"platform":"TitanOS","id":f.stem, "title":f.stem.replace("-"," "),
                 "description":f.read_text()})
text = json.dumps(rows,ensure_ascii=False,separators=(",",":"))
(assets/"capabilities.js").write_text("const capabilityCatalog = "+text+";\n")
(assets/"kyce-catalog.json").write_text(text+"\n")
(api/"kyce-catalog.json").write_text(text+"\n")
