#!/usr/bin/env python3
"""verify.py <workdir> [--fake <dir>]

Recounts after the apply: every original closed, every created ticket open
with its label and marker, and the project holding every feature ticket the
plan adds. Exits 1 naming each mismatch."""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import common  # noqa: E402


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("workdir")
    ap.add_argument("--fake", default=None)
    args = ap.parse_args()
    workdir = os.path.abspath(args.workdir)
    plan = common.read_json(os.path.join(workdir, "plan.json"))
    dec = common.read_json(os.path.join(workdir, "decisions.json"))
    kinds = {e["id"]: k for k, e in common.entries(dec)}
    repo = plan["repo"]
    gh = common.Gh(repo, common.fake_dir(args.fake))
    created = common.read_records(os.path.join(workdir, "created.json"), "key")
    closed = common.read_records(os.path.join(workdir, "closed.json"), "number")
    mismatches = []

    for c in plan["closes"]:
        n = c["number"]
        issue = gh.view(n)
        if issue is None:
            mismatches.append(f"original #{n} does not exist any more")
            continue
        if issue["state"] != "CLOSED":
            mismatches.append(f"original #{n} is still {issue['state']}")
        if not closed.get(n, {}).get("commented"):
            mismatches.append(f"original #{n} has no record of its closing comment")

    drift_closed = {d["number"] for d in plan["drift"] if d["kind"] == "created-closed"}
    tickets = {}
    for key, ex in plan.get("existing", {}).items():
        tickets[key] = {"number": ex["number"], "kind": kinds.get(key)}
    for key, rec in created.items():
        tickets[key] = {"number": rec["number"], "kind": rec.get("kind") or kinds.get(key)}
    expected_create = [c["key"] for c in plan["creates"] if c["action"] == "create"]
    for key in expected_create:
        if key not in created:
            mismatches.append(f"{key} was planned for creation but created.json has no record of it")
    features_in_project = []
    for key, t in sorted(tickets.items()):
        n = t["number"]
        issue = gh.view(n)
        if issue is None:
            mismatches.append(f"created #{n} ({key}) does not exist")
            continue
        if issue["state"] != "OPEN" and n not in drift_closed:
            mismatches.append(f"created #{n} ({key}) is {issue['state']}, not open")
        last = issue["body"].rstrip().splitlines()[-1] if issue["body"].strip() else ""
        if last.strip() != common.marker(repo, key):
            mismatches.append(f"created #{n} ({key}) does not end with its marker")
        if t["kind"] == "feature":
            if "feature" not in issue["labels"]:
                mismatches.append(f"created #{n} ({key}) lacks the feature label")
            if key in plan["project_adds"] or created.get(key, {}).get("project"):
                features_in_project.append((key, n))

    if features_in_project:
        number = gh.project_find(plan["project"])
        if number is None:
            mismatches.append(f"project {plan['project']!r} does not exist")
        else:
            items = set(gh.project_items(number))
            missing = [f"#{n} ({key})" for key, n in features_in_project if n not in items]
            if missing:
                mismatches.append(f"project {plan['project']!r} lacks {len(missing)} of {len(features_in_project)} feature tickets: {', '.join(missing)}")
            else:
                print(f"project {plan['project']!r} holds all {len(features_in_project)} feature tickets of the plan")

    if mismatches:
        for m in mismatches:
            print(f"mismatch: {m}", file=sys.stderr)
        return 1
    n_drift = sum(1 for t in tickets.values() if t["number"] in drift_closed)
    print(f"verified: {len(plan['closes'])} originals closed, {len(tickets) - n_drift} created tickets open with label and marker"
          + (f", {n_drift} closed by someone else (drift)" if n_drift else ""))
    return 0


if __name__ == "__main__":
    common.main_wrapper(main)
