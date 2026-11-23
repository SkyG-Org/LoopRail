#!/usr/bin/env python3
"""close.py <workdir> <number> [--fake <dir>]

Posts the closing comment on one original ticket, listing every item and
where it went (resolved from created.json and the tickets found by their
marker), then closes it as not planned. An already closed ticket gets the
comment only. A failed comment is retried once. Records in closed.json."""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import common  # noqa: E402


def resolver(workdir, plan):
    created = common.read_records(os.path.join(workdir, "created.json"), "key")
    existing = plan.get("existing", {})

    def resolve(key):
        if key in created:
            return created[key]["number"]
        if key in existing:
            return existing[key]["number"]
        return None

    return resolve


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("workdir")
    ap.add_argument("number", type=int)
    ap.add_argument("--fake", default=None)
    args = ap.parse_args()
    workdir = os.path.abspath(args.workdir)
    plan = common.read_json(os.path.join(workdir, "plan.json"))
    dec = common.read_json(os.path.join(workdir, "decisions.json"))
    repo = plan["repo"]
    gh = common.Gh(repo, common.fake_dir(args.fake))
    record_path = os.path.join(workdir, "closed.json")

    planned = next((c for c in plan["closes"] if c["number"] == args.number), None)
    if planned is None:
        raise common.Problem(f"#{args.number} is not in plan.json's closes")
    resolve = resolver(workdir, plan)
    body = common.closing_comment(repo, dec, args.number, resolve)
    unresolved = [line for line in body.splitlines() if "to be filed as" in line]
    if unresolved:
        raise common.Problem(f"#{args.number}: {len(unresolved)} item(s) point at a ticket that was not created: {unresolved[0]}")
    os.makedirs(os.path.join(workdir, "comments"), exist_ok=True)
    with open(os.path.join(workdir, "comments", f"{args.number}.md"), "w", encoding="utf-8") as f:
        f.write(body)

    done = common.read_records(record_path, "number").get(args.number, {})
    if done.get("commented"):
        print(f"#{args.number}: comment already posted in this run, skipped")
    elif planned.get("commented"):
        common.append_record(record_path, {"number": args.number, "commented": True, "earlier_run": True})
        print(f"#{args.number}: closing comment found from an earlier run, skipped")
    else:
        gh.comment_retry(args.number, body)
        common.append_record(record_path, {"number": args.number, "commented": True})
        print(f"#{args.number}: closing comment posted")

    issue = gh.view(args.number)
    if issue is None:
        raise common.Problem(f"#{args.number} vanished")
    if issue["state"] == "OPEN":
        gh.close(args.number, "not planned")
        common.append_record(record_path, {"number": args.number, "commented": True, "closed": True, "was_open": True})
        print(f"#{args.number}: closed as not planned")
    else:
        common.append_record(record_path, {"number": args.number, "commented": True, "closed": True, "was_open": False})
        print(f"#{args.number}: was already closed, left as it is")
    return 0


if __name__ == "__main__":
    common.main_wrapper(main)
