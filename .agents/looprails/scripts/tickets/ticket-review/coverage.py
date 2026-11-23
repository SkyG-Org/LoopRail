#!/usr/bin/env python3
"""The coverage gate: coverage.py <workdir>.

Every KEEP or UNSURE item with a high or medium confidence must appear exactly
once across the features and groups of final-review.json, and every
low-confidence item (low.json) must appear in none. Exits 1 and writes the
problems to coverage.txt otherwise; exits 0 and removes coverage.txt when all
is well.
"""
import json
import os
import sys


def load(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def problems_of(workdir):
    kept = {row["id"] for row in load(os.path.join(workdir, "keep.json"))}
    low = {row["id"] for row in load(os.path.join(workdir, "low.json"))}
    review = load(os.path.join(workdir, "final-review.json"))
    problems = []
    counts = {}
    ids = set()
    for kind, key in (("feature", "features"), ("group", "groups")):
        for entry in review.get(key) or []:
            eid = str(entry.get("id", ""))
            if not eid:
                problems.append(f"a {kind} has no id: {entry}")
            elif eid in ids:
                problems.append(f"the id {eid} is used twice")
            ids.add(eid)
            if not entry.get("items"):
                problems.append(f"{kind} {eid} has no items")
            for item_id in entry.get("items") or []:
                counts[item_id] = counts.get(item_id, 0) + 1
            if kind == "group" and entry.get("kind") not in ("test", "nice-to-have"):
                problems.append(f"group {eid} has the kind {entry.get('kind')!r}, not test or nice-to-have")
            if kind == "group":
                proposal = entry.get("proposal") or ""
                if proposal and not os.path.isfile(os.path.join(workdir, proposal)):
                    problems.append(f"group {eid} names the proposal {proposal}, which does not exist")
    for item_id in sorted(kept, key=lambda s: [int(p) for p in s.split("-")]):
        n = counts.get(item_id, 0)
        if item_id in low:
            if n:
                problems.append(f"{item_id} is low confidence (low.json) but appears {n} time(s)")
        elif n == 0:
            problems.append(f"{item_id} appears in no feature or group")
        elif n > 1:
            problems.append(f"{item_id} appears {n} times; it must appear exactly once")
    for item_id in sorted(set(counts) - kept):
        problems.append(f"{item_id} is not a KEEP or UNSURE item (not in keep.json)")
    return problems


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: coverage.py <workdir>", file=sys.stderr)
        return 2
    workdir = os.path.abspath(sys.argv[1])
    problems = problems_of(workdir)
    note = os.path.join(workdir, "coverage.txt")
    if problems:
        text = "The coverage check of final-review.json failed:\n" + "".join(f"- {p}\n" for p in problems)
        with open(note, "w", encoding="utf-8") as f:
            f.write(text)
        print(text, end="")
        return 1
    if os.path.isfile(note):
        os.remove(note)
    print("every kept item is covered exactly once, or set aside as low confidence")
    return 0


if __name__ == "__main__":
    sys.exit(main())
