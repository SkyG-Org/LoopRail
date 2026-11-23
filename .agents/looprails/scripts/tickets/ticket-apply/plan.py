#!/usr/bin/env python3
"""plan.py <workdir> <project> [--fake <dir>]

Reads the live state of every original ticket, looks for tickets an earlier
run created (the marker `<!-- ticket-apply: <repo> <id> -->`), and writes
plan.json: what to create, comment, close and add to the project, and the
drift (originals already closed, created tickets closed by someone else).
Outputs `summary`, `creates`, `others`, `closes` and `drift`. Changes nothing."""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import common  # noqa: E402


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("workdir")
    ap.add_argument("project")
    ap.add_argument("--fake", default=None)
    args = ap.parse_args()
    workdir = os.path.abspath(args.workdir)

    dec = common.read_json(os.path.join(workdir, "decisions.json"))
    repo = dec["repo"]
    gh = common.Gh(repo, common.fake_dir(args.fake))
    login = gh.login()
    print(f"Acting as {login} on {repo}; project {args.project!r}")

    # Live state of the originals.
    live = {}
    for number in common.originals(dec):
        issue = gh.view(number)
        if issue is None:
            raise common.Problem(f"ticket #{number} does not exist in {repo}")
        live[str(number)] = issue
    common.write_json(os.path.join(workdir, "live.json"), live)

    # Tickets an earlier run created, by key; and this run's own record.
    marked = gh.marked()
    created = common.read_records(os.path.join(workdir, "created.json"), "key")
    existing = {}
    for key, issue in marked.items():
        existing[key] = {"number": issue["number"], "url": issue["url"], "state": issue["state"], "labels": issue["labels"], "title": issue["title"]}
    for key, rec in created.items():
        existing.setdefault(key, {"number": rec["number"], "url": rec["url"], "state": "OPEN", "labels": rec.get("labels", []), "title": rec.get("title", "")})

    # The project: which of the existing feature tickets are in it already.
    project_number = gh.project_find(args.project)
    in_project = set(gh.project_items(project_number)) if project_number else set()

    creates, others, project_adds, drift, skipped = [], [], [], [], []
    for kind, entry in common.entries(dec):
        key = entry["id"]
        decision = entry.get("decision", "unset")
        if decision == "unset":
            skipped.append(key)
            continue
        if decision == "other":
            tickets = common.entry_tickets(entry)
            done = [n for n in tickets if common.has_comment(live[str(n)], common.note_marker(repo, key))]
            others.append({"key": key, "kind": kind, "tickets": tickets, "done": done, "note": entry.get("note", ""), "workdir": workdir})
            continue
        if decision != "fix":
            continue
        title = common.ticket_title(kind, entry)
        ex = existing.get(key)
        if ex:
            if ex["state"] != "OPEN":
                drift.append({"kind": "created-closed", "number": ex["number"], "key": key,
                              "detail": f"#{ex['number']} ({key}) was created by an earlier run and is closed now; it is left as it is"})
            if kind == "feature" and "feature" not in ex.get("labels", []):
                drift.append({"kind": "label-missing", "number": ex["number"], "key": key,
                              "detail": f"#{ex['number']} ({key}) lost its feature label"})
            if kind == "feature" and ex["number"] not in in_project and ex["state"] == "OPEN":
                creates.append({"key": key, "title": title, "kind": kind, "action": "project", "workdir": workdir})
                project_adds.append(key)
            continue
        creates.append({"key": key, "title": title, "kind": kind, "action": "create", "workdir": workdir})
        if kind == "feature":
            project_adds.append(key)

    closes = []
    for number in common.originals(dec):
        issue = live[str(number)]
        commented = common.has_comment(issue, common.close_marker(repo))
        if issue["state"] != "OPEN" and not commented:
            drift.append({"kind": "original-closed", "number": number, "key": None,
                          "detail": f"#{number} is already closed; it gets the closing comment and is not reopened"})
        closes.append({"number": number, "title": issue["title"], "state": issue["state"], "commented": commented, "workdir": workdir})

    n_create = sum(1 for c in creates if c["action"] == "create")
    n_feat = sum(1 for c in creates if c["action"] == "create" and c["kind"] == "feature")
    n_fix = n_create - n_feat
    n_other = sum(len(o["tickets"]) - len(o["done"]) for o in others)
    n_close = sum(1 for c in closes if c["state"] == "OPEN")
    n_comment = sum(1 for c in closes if not c["commented"])
    n_done = sum(1 for c in closes if c["commented"] and c["state"] != "OPEN")
    summary = (
        f"Create {n_create} tickets ({n_feat} features, {n_fix} fixes), post {n_other} note comments, "
        f"comment on {n_comment} and close {n_close} of {len(closes)} originals, add {len(project_adds)} to project '{args.project}'"
        + (f" (to be created)" if project_number is None and project_adds else "")
        + f"; {len(existing)} already created, {n_done} originals already done, {len(skipped)} unset skipped, {len(drift)} drift."
    )
    plan = {
        "repo": repo,
        "login": login,
        "project": args.project,
        "project_number": project_number,
        "creates": creates,
        "others": others,
        "closes": closes,
        "project_adds": project_adds,
        "existing": existing,
        "drift": drift,
        "skipped_unset": skipped,
        "summary": summary,
    }
    common.write_json(os.path.join(workdir, "plan.json"), plan)
    print(summary)
    common.write_outputs({
        "summary": summary,
        "creates": creates,
        "others": [{"key": o["key"], "workdir": workdir} for o in others],
        "closes": [{"number": c["number"], "workdir": workdir} for c in closes],
        "drift": len(drift),
    })
    return 0


if __name__ == "__main__":
    common.main_wrapper(main)
