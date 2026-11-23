#!/usr/bin/env python3
"""Lists the items whose verdict needs another pass: check_verdicts.py <workdir>.

An item is flagged when verdicts/<id>.json is missing or holds no known
verdict, or when its verdict is DONE or OBSOLETE with no evidence. Writes
flagged.json (the items.json rows plus `problem`) and prints {"flagged": [...]}
for $LOOPRAIL_OUTPUTS. verdict_final.py imports find_flagged from here.
"""
import json
import os
import sys

VERDICTS = ("KEEP", "DONE", "DUPLICATE", "OBSOLETE", "NOTE_ONLY", "UNSURE")
NEED_EVIDENCE = ("DONE", "OBSOLETE")
NO_EVIDENCE = ("", "none", "n/a", "-", "null")


def load(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def read_verdict(workdir, item_id):
    """Returns the verdict entry, or None when the file is missing or broken."""
    path = os.path.join(workdir, "verdicts", f"{item_id}.json")
    if not os.path.isfile(path):
        return None
    try:
        data = load(path)
    except ValueError:
        return None
    return data if isinstance(data, dict) else None


def problem_of(entry):
    """Returns what is wrong with a verdict entry, or an empty string."""
    if entry is None:
        return "no verdict was saved for this item"
    verdict = str(entry.get("verdict", "")).strip()
    if verdict not in VERDICTS:
        return f"the verdict {verdict!r} is not one of {', '.join(VERDICTS)}"
    evidence = str(entry.get("evidence", "") or "").strip()
    if verdict in NEED_EVIDENCE and evidence.lower() in NO_EVIDENCE:
        return (f"the verdict is {verdict} but it has no evidence: cite a path:line, a commit "
                "or a ticket number, or answer UNSURE")
    return ""


def find_flagged(workdir):
    items = load(os.path.join(workdir, "items.json"))
    flagged = []
    for it in items:
        problem = problem_of(read_verdict(workdir, it["id"]))
        if problem:
            row = dict(it)
            row["problem"] = problem
            flagged.append(row)
    return flagged


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: check_verdicts.py <workdir>", file=sys.stderr)
        return 2
    workdir = os.path.abspath(sys.argv[1])
    flagged = find_flagged(workdir)
    with open(os.path.join(workdir, "flagged.json"), "w", encoding="utf-8") as f:
        json.dump(flagged, f, indent=2, ensure_ascii=False)
        f.write("\n")
    for row in flagged:
        print(f"{row['id']}: {row['problem']}", file=sys.stderr)
    print(json.dumps({"flagged": flagged}))
    return 0


if __name__ == "__main__":
    sys.exit(main())
