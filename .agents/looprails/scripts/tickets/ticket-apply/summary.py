#!/usr/bin/env python3
"""summary.py <workdir> <repo> [--discussion N] [--dry-run true|false] [--fake <dir>]

Writes summary.md with every link, prints it, and posts it to the discussion
when --discussion is not 0 and the run was not a dry run. Reads only
plan.json, created.json, commented.json and closed.json from the work folder,
so it works whether or not the apply steps ran. Outputs `created` and `closed`."""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import common  # noqa: E402


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("workdir")
    ap.add_argument("repo")
    ap.add_argument("--discussion", type=int, default=0)
    ap.add_argument("--dry-run", default="true")
    ap.add_argument("--fake", default=None)
    args = ap.parse_args()
    dry_run = args.dry_run.lower() == "true"
    workdir = os.path.abspath(args.workdir)
    plan = common.read_json(os.path.join(workdir, "plan.json"))
    created = common.read_records(os.path.join(workdir, "created.json"), "key")
    commented = common.read_records(os.path.join(workdir, "commented.json"), "id")
    closed = common.read_records(os.path.join(workdir, "closed.json"), "number")
    repo = args.repo
    url = f"https://github.com/{repo}/issues"

    out = [f"# ticket-apply on {repo}", ""]
    if dry_run:
        out += ["Dry run: nothing was changed. The plan was:", "", plan["summary"], "", f"Plan: `{os.path.join(workdir, 'plan.md')}`", ""]
    else:
        out += [f"Applied as `{plan['login']}`. {plan['summary']}", ""]

    out += [f"## Created ({len(created)})", ""]
    for key, rec in sorted(created.items()):
        proj = " (in the project)" if rec.get("project") else ""
        out.append(f"- {key} {rec['kind']}: [#{rec['number']}]({rec['url']}) {rec.get('title', '')}{proj}")
    if not created:
        out.append("- none" + ("" if dry_run else " (nothing to create)"))
    if dry_run and plan["creates"]:
        out += ["", "Planned:", ""] + [f"- {c['key']} {c['kind']}: {c['title']} ({c['action']})" for c in plan["creates"]]
    out.append("")
    if plan.get("existing"):
        out += [f"## Already created by an earlier run ({len(plan['existing'])})", ""]
        out += [f"- {key}: [#{ex['number']}]({ex['url']}) {ex.get('title', '')} ({ex['state']})" for key, ex in sorted(plan["existing"].items())]
        out.append("")

    out += [f"## Notes posted ({len(commented)})", ""]
    for rid, rec in sorted(commented.items()):
        out.append(f"- {rec['key']} on [#{rec['number']}]({url}/{rec['number']})")
    if not commented:
        out.append("- none")
        if dry_run and plan["others"]:
            out += [f"- planned: {o['key']} on {', '.join(f'#{n}' for n in o['tickets'])}" for o in plan["others"]]
    out.append("")

    n_closed = sum(1 for r in closed.values() if r.get("closed"))
    out += [f"## Originals closed ({n_closed} of {len(plan['closes'])})", ""]
    for c in plan["closes"]:
        rec = closed.get(c["number"], {})
        state = "closed" if rec.get("was_open") else ("already closed, commented" if rec.get("closed") else ("planned" if dry_run else "not done"))
        out.append(f"- [#{c['number']}]({url}/{c['number']}) {c['title']}: {state}")
    out.append("")

    out += ["## Drift", ""] + ([f"- {d['detail']}" for d in plan["drift"]] or ["- none"]) + [""]
    if plan.get("skipped_unset"):
        out += ["## Skipped (decision unset)", ""] + [f"- {k}" for k in plan["skipped_unset"]] + [""]

    text = "\n".join(out) + "\n"
    with open(os.path.join(workdir, "summary.md"), "w", encoding="utf-8") as f:
        f.write(text)
    print(text)

    if args.discussion and not dry_run:
        gh = common.Gh(repo, common.fake_dir(args.fake))
        link = gh.discussion_comment(args.discussion, text)
        print(f"posted to discussion #{args.discussion}: {link}")
    common.write_outputs({"created": len(created), "closed": n_closed})
    return 0


if __name__ == "__main__":
    common.main_wrapper(main)
