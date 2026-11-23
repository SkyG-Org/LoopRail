#!/usr/bin/env python3
"""Buckets the assigned items by feature x component: group.py <workdir>.

Reads keep.json, assign/<id>.json and components.json. Items with a high or
medium confidence go into groups/<F>-<C>.md and groups.json; the low ones, and
any whose feature or component is not in the map, go to low.json. Prints
{"groups": [...]} for $LOOPRAIL_OUTPUTS.
"""
import json
import os
import re
import sys


def load(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def natural(key):
    return [int(p) if p.isdigit() else p for p in re.split(r"(\d+)", key)]


def group_md(group, feature, component, rows):
    lines = [f"# {group['group']}: {feature['name']} x {component['name']}", "",
             f"- Feature {feature['id']}: {feature['summary']}",
             f"- Component {component['id']}: {component['summary']}",
             f"- Component paths: {', '.join('`' + p + '`' for p in component.get('paths') or []) or 'none'}",
             f"- Items: {len(rows)}", ""]
    for row in rows:
        lines += [f"## {row['id']} (#{row['number']}: {row['title']})", "",
                  f"- Kind: {row.get('kind', '')}; category: {row.get('category', '')}; "
                  f"difficulty: {row.get('difficulty', '')}; verdict: {row.get('verdict', '')}",
                  f"- Text: {row.get('text', '')}",
                  f"- Assigned path: {row.get('path') or 'none'} (confidence {row.get('confidence', '')})",
                  f"- Why: {row.get('reason', '')}", ""]
    return "\n".join(lines)


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: group.py <workdir>", file=sys.stderr)
        return 2
    workdir = os.path.abspath(sys.argv[1])
    kept = load(os.path.join(workdir, "keep.json"))
    cmap = load(os.path.join(workdir, "components.json"))
    features = {f["id"]: f for f in cmap["features"]}
    components = {c["id"]: c for c in cmap["components"]}

    buckets, low = {}, []
    for it in kept:
        path = os.path.join(workdir, "assign", f"{it['id']}.json")
        if not os.path.isfile(path):
            print(f"{it['id']} has no assignment file {path}", file=sys.stderr)
            return 1
        a = load(path)
        row = dict(it)
        for key in ("feature", "component", "confidence", "reason", "path"):
            row[key] = a.get(key, "")
        f, c = str(row["feature"]).strip(), str(row["component"]).strip()
        if row["confidence"] == "low":
            low.append(row)
            continue
        if f not in features or c not in components:
            print(f"{it['id']}: {f} x {c} is not in components.json; set aside as low confidence",
                  file=sys.stderr)
            row["confidence"] = "low"
            row["reason"] = f"{row['reason']} (feature or component not in the map)".strip()
            low.append(row)
            continue
        buckets.setdefault((f, c), []).append(row)

    os.makedirs(os.path.join(workdir, "groups"), exist_ok=True)
    groups = []
    for f, c in sorted(buckets, key=lambda k: (natural(k[0]), natural(k[1]))):
        rows = sorted(buckets[(f, c)], key=lambda r: natural(r["id"]))
        name = f"{f}-{c}"
        file = os.path.join(workdir, "groups", f"{name}.md")
        group = {"group": name, "feature": f, "component": c,
                 "feature_name": features[f]["name"], "component_name": components[c]["name"],
                 "workdir": workdir, "items": [r["id"] for r in rows], "file": file}
        with open(file, "w", encoding="utf-8") as out:
            out.write(group_md(group, features[f], components[c], rows))
        groups.append(group)

    with open(os.path.join(workdir, "groups.json"), "w", encoding="utf-8") as out:
        json.dump(groups, out, indent=2, ensure_ascii=False)
        out.write("\n")
    with open(os.path.join(workdir, "low.json"), "w", encoding="utf-8") as out:
        json.dump(sorted(low, key=lambda r: natural(r["id"])), out, indent=2, ensure_ascii=False)
        out.write("\n")
    print(json.dumps({"groups": groups}))
    return 0


if __name__ == "__main__":
    sys.exit(main())
