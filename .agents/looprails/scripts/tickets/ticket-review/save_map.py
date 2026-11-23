#!/usr/bin/env python3
"""Writes the feature and component map: save_map.py <workdir> <repo> <commit> --feature <json>... --component <json>...

Each --feature and --component takes one JSON object {id, name, summary,
paths}; a looprail shell step repeats the flag before each element of a list.
Writes components.json and components.md to the work folder.
"""
import json
import os
import sys


def parse(argv):
    features, components = [], []
    i = 0
    while i < len(argv):
        flag = argv[i]
        if flag not in ("--feature", "--component") or i + 1 >= len(argv):
            print(f"unexpected argument {flag!r}", file=sys.stderr)
            sys.exit(2)
        entry = json.loads(argv[i + 1])
        (features if flag == "--feature" else components).append(entry)
        i += 2
    return features, components


def check(kind, rows):
    seen = set()
    for row in rows:
        for key in ("id", "name", "summary"):
            if not str(row.get(key, "")).strip():
                print(f"a {kind} has no {key}: {row}", file=sys.stderr)
                sys.exit(1)
        if row["id"] in seen:
            print(f"the {kind} id {row['id']} appears twice", file=sys.stderr)
            sys.exit(1)
        seen.add(row["id"])
        paths = row.get("paths") or []
        if isinstance(paths, str):
            paths = [p.strip() for p in paths.split(",") if p.strip()]
        row["paths"] = [str(p) for p in paths]


def cell(text):
    return str(text).replace("|", "\\|").replace("\n", " ").strip()


def table(title, kind, rows):
    lines = [f"## {title}", "", f"| # | {kind} | Description | Main code paths |", "|---|---|---|---|"]
    for row in rows:
        paths = ", ".join(f"`{p}`" for p in row["paths"]) or "none"
        lines.append(f"| {cell(row['id'])} | {cell(row['name'])} | {cell(row['summary'])} | {paths} |")
    return lines


def main() -> int:
    if len(sys.argv) < 4:
        print("usage: save_map.py <workdir> <repo> <commit> --feature <json>... --component <json>...",
              file=sys.stderr)
        return 2
    workdir, repo, commit = os.path.abspath(sys.argv[1]), sys.argv[2], sys.argv[3]
    features, components = parse(sys.argv[4:])
    if not features or not components:
        print("the map needs at least one feature and one component", file=sys.stderr)
        return 1
    check("feature", features)
    check("component", components)

    with open(os.path.join(workdir, "components.json"), "w", encoding="utf-8") as f:
        json.dump({"features": features, "components": components}, f, indent=2, ensure_ascii=False)
        f.write("\n")

    lines = [f"# {repo}: features and components", "",
             f"Source: `{repo}` at `{commit}`. Paths are relative to the repo root. "
             "Every product area sits in exactly one feature and one component. "
             "Draft, to be confirmed by a person.", ""]
    lines += table("Features", "Feature", features) + [""]
    lines += table("Components", "Component", components) + [""]
    with open(os.path.join(workdir, "components.md"), "w", encoding="utf-8") as f:
        f.write("\n".join(lines))
    print(f"{len(features)} features and {len(components)} components written to {workdir}/components.md")
    return 0


if __name__ == "__main__":
    sys.exit(main())
