#!/usr/bin/env python3
"""validate.py <decisions> <repo> [--allow-unset true|false] [--fake <dir>]

Checks the decision file (version 2): every item once, every decision one of
reject/fix/other/unset, unset only with --allow-unset, every ticket it names
in the repo. Makes the work folder $LOOPRAIL_CURRENT_RUN_DIR/tickets, writes
the decision file into it as decisions.json, and outputs `workdir`.
Exits 1 with the exact problem."""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import common  # noqa: E402


def check(dec, repo, allow_unset):
    problems = []
    if dec.get("version") != 2:
        problems.append(f"version is {dec.get('version')!r}, this looprail takes version 2")
    if dec.get("repo") and dec["repo"] != repo:
        problems.append(f"the decision file is for {dec['repo']}, not {repo}")
    for field in ("pruned", "kept", "features", "groups", "lowConfidence"):
        if field in dec and not isinstance(dec[field], list):
            problems.append(f"{field} must be a list")
    if problems:
        return problems

    seen = {}
    for field in ("pruned", "kept", "lowConfidence"):
        for item in dec.get(field) or []:
            if not isinstance(item, str) or not common.ITEM_RE.match(item):
                problems.append(f"{field}: item {item!r} is not <ticket>-<k>")
                continue
            if item in seen:
                problems.append(f"item {item} appears twice: in {seen[item]} and {field}")
            seen[item] = field
    ids = set()
    for kind, entry in common.entries(dec):
        where = "features" if kind == "feature" else "groups"
        key = entry.get("id")
        if not key or not isinstance(key, str):
            problems.append(f"{where}: an entry has no id")
            continue
        if key in ids:
            problems.append(f"{where}: id {key} appears twice")
        ids.add(key)
        if not (entry.get("title") or "").strip():
            problems.append(f"{key}: has no title")
        decision = entry.get("decision", "unset")
        if decision not in common.DECISIONS:
            problems.append(f"{key}: decision {decision!r} is not one of {', '.join(common.DECISIONS)}")
        elif decision == "unset" and not allow_unset:
            problems.append(f"{key}: decision is unset; decide it in the report, or run with allow_unset = true to skip it")
        elif decision == "other" and not (entry.get("note") or "").strip():
            problems.append(f"{key}: decision other needs a note to post on its tickets")
        items = entry.get("items") or []
        if not items:
            problems.append(f"{key}: has no items")
        for item in items:
            if not isinstance(item, str) or not common.ITEM_RE.match(item):
                problems.append(f"{key}: item {item!r} is not <ticket>-<k>")
                continue
            if item in seen:
                problems.append(f"item {item} appears twice: in {seen[item]} and {key}")
            seen[item] = key
        for n in entry.get("originalTickets") or []:
            if not isinstance(n, int) or n < 1:
                problems.append(f"{key}: originalTickets holds {n!r}, not a ticket number")
    if not seen:
        problems.append("the decision file names no items")
    return problems


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("decisions")
    ap.add_argument("repo")
    ap.add_argument("--allow-unset", default="false")
    ap.add_argument("--fake", default=None)
    args = ap.parse_args()
    allow_unset = args.allow_unset.lower() == "true"

    dec, source = common.load_decisions(args.decisions)
    problems = check(dec, args.repo, allow_unset)
    if problems:
        for p in problems:
            print(f"error: {p}", file=sys.stderr)
        print(f"{source}: {len(problems)} problem(s)", file=sys.stderr)
        return 1

    gh = common.Gh(args.repo, common.fake_dir(args.fake))
    live = {}
    missing = []
    for number in common.originals(dec):
        issue = gh.view(number)
        if issue is None:
            missing.append(number)
        else:
            live[str(number)] = issue
    if missing:
        for n in missing:
            print(f"error: ticket #{n} does not exist in {args.repo}", file=sys.stderr)
        return 1

    workdir = os.path.join(common.run_dir(), "tickets")
    os.makedirs(workdir, exist_ok=True)
    dec.setdefault("repo", args.repo)
    if source != "<inline>":
        dec.setdefault("_source", os.path.abspath(source))
    common.write_json(os.path.join(workdir, "decisions.json"), dec)
    common.write_json(os.path.join(workdir, "live.json"), live)

    unset = [e["id"] for _, e in common.entries(dec) if e.get("decision", "unset") == "unset"]
    n_fix = sum(1 for _, e in common.entries(dec) if e.get("decision") == "fix")
    print(f"decision file ok: {len(common.originals(dec))} original tickets, {len(common.item_destinations(dec))} items, "
          f"{len(dec.get('features') or [])} features, {len(dec.get('groups') or [])} groups, {n_fix} decided fix"
          + (f", {len(unset)} unset skipped: {', '.join(unset)}" if unset else ""))
    print(f"work folder: {workdir}")
    common.write_outputs({"workdir": workdir})
    return 0


if __name__ == "__main__":
    common.main_wrapper(main)
