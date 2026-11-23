#!/usr/bin/env python3
"""comment_other.py <workdir> <key> [--fake <dir>]

Posts the note of a feature or group decided `other` as a comment on each of
its original tickets. Records each in commented.json, so a resumed run does
not post one twice."""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import common  # noqa: E402


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("workdir")
    ap.add_argument("key")
    ap.add_argument("--fake", default=None)
    args = ap.parse_args()
    workdir = os.path.abspath(args.workdir)
    plan = common.read_json(os.path.join(workdir, "plan.json"))
    dec = common.read_json(os.path.join(workdir, "decisions.json"))
    gh = common.Gh(plan["repo"], common.fake_dir(args.fake))
    record_path = os.path.join(workdir, "commented.json")

    other = next((o for o in plan["others"] if o["key"] == args.key), None)
    if other is None:
        raise common.Problem(f"{args.key} is not in plan.json's others")
    kind, entry = next(((k, e) for k, e in common.entries(dec) if e["id"] == args.key), (None, None))
    if entry is None:
        raise common.Problem(f"{args.key} is not in the decision file")
    body = common.other_comment(plan["repo"], kind, entry)
    done = common.read_records(record_path, "id")
    for number in other["tickets"]:
        rid = f"{args.key}:{number}"
        if rid in done:
            print(f"{args.key}: note already on #{number}, skipped")
            continue
        if number in other.get("done", []):
            common.append_record(record_path, {"id": rid, "key": args.key, "number": number, "earlier_run": True})
            print(f"{args.key}: note found on #{number} from an earlier run, skipped")
            continue
        gh.comment_retry(number, body)
        common.append_record(record_path, {"id": rid, "key": args.key, "number": number})
        print(f"{args.key}: note posted on #{number}")
    return 0


if __name__ == "__main__":
    common.main_wrapper(main)
