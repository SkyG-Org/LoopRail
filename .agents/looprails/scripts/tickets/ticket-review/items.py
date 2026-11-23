#!/usr/bin/env python3
"""Flattens the split files into items: items.py <workdir>.

Reads tickets.json and split/<N>.json, writes items.json and prints
{"items": [...]} for $LOOPRAIL_OUTPUTS. An item is <ticket>-<k>, with k from 1
in the order the split gave.
"""
import json
import os
import sys

ITEM_KEYS = ("id", "number", "k", "kind", "text", "category", "difficulty",
             "title", "workdir", "repo", "commit")


def load(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: items.py <workdir>", file=sys.stderr)
        return 2
    workdir = os.path.abspath(sys.argv[1])
    tickets = load(os.path.join(workdir, "tickets.json"))
    items = []
    missing = []
    for t in tickets:
        path = os.path.join(workdir, "split", f"{t['number']}.json")
        if not os.path.isfile(path):
            missing.append(path)
            continue
        split = load(path)
        for k, it in enumerate(split.get("items") or [], start=1):
            items.append({
                "id": f"{t['number']}-{k}",
                "number": t["number"],
                "k": k,
                "kind": it.get("kind", ""),
                "text": it.get("text", ""),
                "category": it.get("category", ""),
                "difficulty": it.get("difficulty", ""),
                "title": t["title"],
                "workdir": workdir,
                "repo": t.get("repo", ""),
                "commit": t.get("commit", ""),
            })
    if missing:
        print("no split file for: " + ", ".join(missing), file=sys.stderr)
        return 1
    with open(os.path.join(workdir, "items.json"), "w", encoding="utf-8") as f:
        json.dump(items, f, indent=2, ensure_ascii=False)
        f.write("\n")
    print(json.dumps({"items": items}))
    return 0


if __name__ == "__main__":
    sys.exit(main())
