#!/usr/bin/env python3
"""Writes final-review.json: save_consolidate.py <workdir> <repo> <commit> --feature <json>... --group <json>...

Each --feature takes one {id, title, summary, items, originalTickets, effort}
and each --group one {id, kind, title, summary, items, originalTickets,
proposal}; a looprail shell step repeats the flag before each element of a
list. The file is the decision file (version 2) with every decision unset and
every note empty, without pruned and kept, which the report fills.
"""
import json
import os
import re
import sys


def parse(argv):
    features, groups = [], []
    i = 0
    while i < len(argv):
        flag = argv[i]
        if flag not in ("--feature", "--group") or i + 1 >= len(argv):
            print(f"unexpected argument {flag!r}", file=sys.stderr)
            sys.exit(2)
        (features if flag == "--feature" else groups).append(json.loads(argv[i + 1]))
        i += 2
    return features, groups


def tickets_of(items):
    numbers = set()
    for item_id in items:
        m = re.match(r"^(\d+)-\d+$", str(item_id))
        if m:
            numbers.add(int(m.group(1)))
    return sorted(numbers)


def finish(entry, keys):
    out = {k: entry.get(k, "") for k in keys}
    out["items"] = [str(i) for i in entry.get("items") or []]
    out["originalTickets"] = tickets_of(out["items"])
    out["decision"] = "unset"
    out["note"] = ""
    return out


def main() -> int:
    if len(sys.argv) < 4:
        print("usage: save_consolidate.py <workdir> <repo> <commit> --feature <json>... --group <json>...",
              file=sys.stderr)
        return 2
    workdir, repo, commit = os.path.abspath(sys.argv[1]), sys.argv[2], sys.argv[3]
    features, groups = parse(sys.argv[4:])
    low_path = os.path.join(workdir, "low.json")
    low = []
    if os.path.isfile(low_path):
        with open(low_path, encoding="utf-8") as f:
            low = [row["id"] for row in json.load(f)]
    data = {
        "version": 2,
        "repo": repo,
        "commit": commit,
        "originalTickets": "closed either way",
        "features": [finish(e, ("id", "title", "summary", "items", "originalTickets", "effort"))
                     for e in features],
        "groups": [finish(e, ("id", "kind", "title", "summary", "items", "originalTickets", "proposal"))
                   for e in groups],
        "lowConfidence": low,
    }
    with open(os.path.join(workdir, "final-review.json"), "w", encoding="utf-8") as f:
        json.dump(data, f, indent=2, ensure_ascii=False)
        f.write("\n")
    print(f"final-review.json: {len(data['features'])} features, {len(data['groups'])} groups, "
          f"{len(low)} low-confidence items")
    return 0


if __name__ == "__main__":
    sys.exit(main())
