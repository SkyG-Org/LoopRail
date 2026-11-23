#!/usr/bin/env python3
"""Writes the split's items to <workdir>/split.json.

save_split.py <workdir> <item-json>...

looprail hands a list reference to a shell command as one word per element,
so each argument after the work folder is one item's JSON object. One
argument holding a JSON list of items is taken too. The items are sorted by
k, and k must run from 1 without gaps.
"""
import json
import os
import sys

REQUIRED = ("k", "kind", "text", "category", "difficulty")


def parse_items(raw_args):
    items = []
    for raw in raw_args:
        try:
            value = json.loads(raw)
        except json.JSONDecodeError as err:
            raise SystemExit(f"save_split.py: not JSON: {raw[:80]!r}: {err}")
        if isinstance(value, list):
            items.extend(value)
        else:
            items.append(value)
    return items


def check(items):
    for index, item in enumerate(items):
        if not isinstance(item, dict):
            raise SystemExit(f"save_split.py: item {index} is not an object")
        missing = [field for field in REQUIRED if field not in item]
        if missing:
            raise SystemExit(f"save_split.py: item {index} lacks {', '.join(missing)}")
    items.sort(key=lambda item: int(item["k"]))
    ks = [int(item["k"]) for item in items]
    if ks != list(range(1, len(ks) + 1)):
        raise SystemExit(f"save_split.py: k must run from 1 without gaps, got {ks}")


def main() -> int:
    if len(sys.argv) < 2:
        print("usage: save_split.py <workdir> <item-json>...", file=sys.stderr)
        return 2
    workdir = sys.argv[1]
    items = parse_items(sys.argv[2:])
    check(items)
    if not items:
        print("save_split.py: the split gave no items", file=sys.stderr)
        return 1
    os.makedirs(workdir, exist_ok=True)
    path = os.path.join(workdir, "split.json")
    with open(path, "w", encoding="utf-8") as f:
        json.dump(items, f, indent=2, ensure_ascii=False)
        f.write("\n")
    print(f"{path}: {len(items)} items")
    return 0


if __name__ == "__main__":
    sys.exit(main())
