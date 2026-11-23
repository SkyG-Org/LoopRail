#!/usr/bin/env python3
"""create.py <workdir> <key> <project> [--fake <dir>]

Creates the ticket plan.json holds for <key>: a feature gets the label
`feature` and goes into the project (created when missing); the marker is the
body's last line. Appends to created.json (one JSON line per ticket; a later
line for the same key updates it). Skips a key already in created.json or
already found by the marker, so a resumed run creates nothing twice."""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import common  # noqa: E402


def proposal_text(dec, entry):
    rel = entry.get("proposal")
    if not rel:
        return None
    bases = []
    if dec.get("_source"):
        bases.append(os.path.dirname(dec["_source"]))
    bases.append(os.getcwd())
    for base in bases:
        path = os.path.join(base, rel)
        if os.path.isfile(path):
            with open(path, encoding="utf-8") as f:
                return f.read()
    return None


def ensure_project(gh, workdir, title):
    """The project's number, creating it once under a lock."""
    cache = os.path.join(workdir, "project.json")
    with common.Lock(os.path.join(workdir, ".project.lock")):
        cached = common.read_json(cache, default={})
        if cached.get("title") == title and cached.get("number"):
            return cached["number"]
        number = gh.project_find(title)
        if number is None:
            number = gh.project_create(title)
            print(f"created project {title!r} as #{number}")
        common.write_json(cache, {"title": title, "number": number})
        return number


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("workdir")
    ap.add_argument("key")
    ap.add_argument("project")
    ap.add_argument("--fake", default=None)
    args = ap.parse_args()
    workdir = os.path.abspath(args.workdir)
    plan = common.read_json(os.path.join(workdir, "plan.json"))
    dec = common.read_json(os.path.join(workdir, "decisions.json"))
    repo = plan["repo"]
    gh = common.Gh(repo, common.fake_dir(args.fake))
    record_path = os.path.join(workdir, "created.json")

    item = next((c for c in plan["creates"] if c["key"] == args.key), None)
    if item is None:
        raise common.Problem(f"{args.key} is not in plan.json's creates")
    kind, entry = next(((k, e) for k, e in common.entries(dec) if e["id"] == args.key), (None, None))
    if entry is None:
        raise common.Problem(f"{args.key} is not in the decision file")

    created = common.read_records(record_path, "key")
    existing = plan.get("existing", {}).get(args.key)
    if args.key in created:
        issue = created[args.key]
        print(f"{args.key}: already created as #{issue['number']} in this run, skipped")
    elif existing:
        issue = existing
        print(f"{args.key}: already exists as #{issue['number']} (found by its marker), skipped")
    else:
        labels = ["feature"] if kind == "feature" else []
        if labels:
            gh.ensure_label("feature", description="A feature on the roadmap")
        body = common.ticket_body(repo, kind, entry, common.item_details(dec), proposal_text(dec, entry))
        issue = gh.create_issue(item["title"], body, labels)
        common.append_record(record_path, {"key": args.key, "kind": kind, "number": issue["number"], "url": issue["url"],
                                           "title": item["title"], "labels": labels, "project": False})
        print(f"{args.key}: created #{issue['number']} {issue['url']}")

    if kind == "feature" and not created.get(args.key, {}).get("project"):
        number = ensure_project(gh, workdir, args.project)
        if issue["number"] not in gh.project_items(number):
            gh.project_add(number, issue["number"], issue["url"])
            print(f"{args.key}: added #{issue['number']} to project {args.project!r} (#{number})")
        common.append_record(record_path, {"key": args.key, "kind": kind, "number": issue["number"], "url": issue["url"],
                                           "title": item["title"], "labels": ["feature"], "project": True})
    return 0


if __name__ == "__main__":
    common.main_wrapper(main)
