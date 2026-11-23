#!/usr/bin/env python3
"""Lists the items that go on to assignment: keep.py <workdir>.

The KEEP and UNSURE items, as items.json rows plus `verdict`. Writes keep.json
and prints {"items": [...]} for $LOOPRAIL_OUTPUTS.
"""
import json
import os
import sys

from check_verdicts import read_verdict

KEEP = ("KEEP", "UNSURE")


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: keep.py <workdir>", file=sys.stderr)
        return 2
    workdir = os.path.abspath(sys.argv[1])
    with open(os.path.join(workdir, "items.json"), encoding="utf-8") as f:
        items = json.load(f)
    kept = []
    for it in items:
        entry = read_verdict(workdir, it["id"])
        if entry is None:
            print(f"{it['id']} has no verdict; run the verdict steps first", file=sys.stderr)
            return 1
        verdict = str(entry.get("verdict", "")).strip()
        if verdict in KEEP:
            row = dict(it)
            row["verdict"] = verdict
            kept.append(row)
    with open(os.path.join(workdir, "keep.json"), "w", encoding="utf-8") as f:
        json.dump(kept, f, indent=2, ensure_ascii=False)
        f.write("\n")
    print(json.dumps({"items": kept}))
    return 0


if __name__ == "__main__":
    sys.exit(main())
