#!/usr/bin/env python3
"""plan_report.py <workdir>

Renders plan.json as plan.md in the work folder and prints it: one table per
action, the drift, and every comment as it will be posted."""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import common  # noqa: E402


def cell(text):
    return (text or "").replace("|", "\\|").replace("\n", " ")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("workdir")
    args = ap.parse_args()
    workdir = os.path.abspath(args.workdir)
    plan = common.read_json(os.path.join(workdir, "plan.json"))
    dec = common.read_json(os.path.join(workdir, "decisions.json"))
    repo = plan["repo"]
    existing = plan.get("existing", {})
    by_key = {e["id"]: (k, e) for k, e in common.entries(dec)}

    def resolve(key):
        ex = existing.get(key)
        return ex["number"] if ex else None

    out = [f"# ticket-apply plan for {repo}", "", f"Acting as `{plan['login']}`. {plan['summary']}", ""]

    out += ["## Create", "", "| Key | Kind | Title | Action |", "|---|---|---|---|"]
    for c in plan["creates"]:
        action = "create, label feature, add to project" if c["kind"] == "feature" and c["action"] == "create" else (
            "create" if c["action"] == "create" else f"add #{resolve(c['key'])} to project '{plan['project']}'")
        out.append(f"| {c['key']} | {c['kind']} | {cell(c['title'])} | {action} |")
    if not plan["creates"]:
        out.append("| - | - | nothing to create | - |")
    out.append("")
    if existing:
        out += ["### Already created by an earlier run", "", "| Key | Ticket | State |", "|---|---|---|"]
        for key, ex in sorted(existing.items()):
            out.append(f"| {key} | [#{ex['number']}]({ex['url']}) | {ex['state']} |")
        out.append("")
    project = plan.get("project_number")
    out.append(f"Project `{plan['project']}`: " + (f"#{project}, {len(plan['project_adds'])} to add." if project else
               (f"missing, will be created, {len(plan['project_adds'])} to add." if plan["project_adds"] else "missing, nothing to add.")))
    out.append("")

    out += ["## Comment (decision other)", "", "| Key | Tickets | Note |", "|---|---|---|"]
    for o in plan["others"]:
        tickets = ", ".join(f"#{n}" + (" (posted already)" if n in o.get("done", []) else "") for n in o["tickets"])
        out.append(f"| {o['key']} | {tickets} | {cell(common.short(o['note'], 200))} |")
    if not plan["others"]:
        out.append("| - | - | no notes to post |")
    out.append("")

    out += ["## Close", "", "| Ticket | Title | State now | Items | Action |", "|---|---|---|---|---|"]
    dest = common.item_destinations(dec)
    for c in plan["closes"]:
        n = sum(1 for i in dest if common.item_ticket(i) == c["number"])
        action = ("comment and close" if c["state"] == "OPEN" else "comment only, stays closed") if not c.get("commented") else (
            "close" if c["state"] == "OPEN" else "nothing, done by an earlier run")
        out.append(f"| #{c['number']} | {cell(c['title'])} | {c['state']} | {n} | {action} |")
    out.append("")

    out += ["## Drift", ""]
    for d in plan["drift"]:
        out.append(f"- {d['detail']}")
    if not plan["drift"]:
        out.append("- none")
    out.append("")
    if plan.get("skipped_unset"):
        out += ["## Skipped (decision unset)", ""] + [f"- {k}: {cell(by_key[k][1].get('title'))}" for k in plan["skipped_unset"]] + [""]

    out += ["## Comments as they will be posted", ""]
    for o in plan["others"]:
        kind, entry = by_key[o["key"]]
        out += [f"### Note on {', '.join(f'#{n}' for n in o['tickets'])} ({o['key']})", "", "```", common.other_comment(repo, kind, entry).rstrip(), "```", ""]
    for c in plan["closes"]:
        if c.get("commented"):
            continue
        out += [f"### Closing comment on #{c['number']}", "", "```", common.closing_comment(repo, dec, c["number"], resolve).rstrip(), "```", ""]

    text = "\n".join(out) + "\n"
    with open(os.path.join(workdir, "plan.md"), "w", encoding="utf-8") as f:
        f.write(text)
    print(text)
    return 0


if __name__ == "__main__":
    common.main_wrapper(main)
