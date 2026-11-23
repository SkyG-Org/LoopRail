#!/usr/bin/env python3
"""Saves one issue and the open tickets it may overlap to the work folder.

fetch.py <owner/repo> <issue> [--project <title>] [--workdir <dir>] [--fake]

Makes $LOOPRAIL_CURRENT_RUN_DIR/tickets (or --workdir), writes ticket.md
with the issue's title, body and comments, and open.json with the open
issues labelled `feature`, the open issues titled `Fix: ...` and the
project's items when the project exists. Prints the step's outputs,
workdir and title, as one JSON object. --fake calls no gh and fills in
placeholders, for a dry run.
"""
import argparse
import json
import os
import subprocess
import sys

LIST_LIMIT = "500"


def gh(args, fake=False):
    """Runs gh with the arguments and returns its stdout, or fails."""
    cmd = ["gh", *args]
    if fake:
        print("gh " + " ".join(args), file=sys.stderr)
        return ""
    done = subprocess.run(cmd, capture_output=True, text=True)
    if done.returncode != 0:
        sys.stderr.write(done.stderr)
        raise SystemExit(f"fetch.py: {' '.join(cmd)} failed with {done.returncode}")
    return done.stdout


def gh_json(args, fake=False, default=None):
    out = gh(args, fake)
    if not out.strip():
        return default
    return json.loads(out)


def ticket_markdown(issue):
    lines = [f"# #{issue['number']}: {issue['title']}", ""]
    labels = ", ".join(label["name"] for label in issue.get("labels") or [])
    author = (issue.get("author") or {}).get("login", "")
    lines.append(f"- URL: {issue.get('url', '')}")
    lines.append(f"- State: {issue.get('state', '')}")
    lines.append(f"- Author: {author}")
    lines.append(f"- Labels: {labels or '(none)'}")
    lines.append(f"- Created: {issue.get('createdAt', '')}")
    lines += ["", "## Body", "", (issue.get("body") or "").rstrip() or "(empty)", ""]
    comments = issue.get("comments") or []
    lines += ["## Comments", ""]
    if not comments:
        lines.append("(none)")
    for comment in comments:
        who = (comment.get("author") or {}).get("login", "")
        lines.append(f"### {who} on {comment.get('createdAt', '')}")
        lines.append("")
        lines.append((comment.get("body") or "").rstrip() or "(empty)")
        lines.append("")
    return "\n".join(lines).rstrip() + "\n"


def slim(issue):
    return {
        "number": issue["number"],
        "title": issue["title"],
        "url": issue.get("url", ""),
        "labels": [label["name"] for label in issue.get("labels") or []],
        "body": (issue.get("body") or "")[:2000],
    }


def open_issues(repo, number, fake):
    fields = "number,title,url,labels,body"
    base = ["issue", "list", "--repo", repo, "--state", "open", "--limit", LIST_LIMIT, "--json", fields]
    features = gh_json([*base, "--label", "feature"], fake, default=[])
    searched = gh_json([*base, "--search", '"Fix:" in:title'], fake, default=[])
    fixes = [i for i in searched if i["title"].startswith("Fix:")]
    features = [slim(i) for i in features if i["number"] != number]
    fixes = [slim(i) for i in fixes if i["number"] != number]
    return features, fixes


def project_items(owner, title, fake):
    """The project's number and items, or exists false when there is none."""
    result = {"title": title, "exists": False, "number": 0, "items": []}
    if fake:
        return result
    done = subprocess.run(
        ["gh", "project", "list", "--owner", owner, "--format", "json", "--limit", "100"],
        capture_output=True,
        text=True,
    )
    if done.returncode != 0:
        result["error"] = done.stderr.strip()
        print(f"fetch.py: gh project list failed, going on without the project: {done.stderr.strip()}", file=sys.stderr)
        return result
    projects = (json.loads(done.stdout) or {}).get("projects") or []
    match = next((p for p in projects if p.get("title") == title and not p.get("closed")), None)
    if match is None:
        return result
    result["exists"] = True
    result["number"] = match["number"]
    items = gh_json(
        ["project", "item-list", str(match["number"]), "--owner", owner, "--format", "json", "--limit", LIST_LIMIT],
        default={},
    )
    for item in (items or {}).get("items") or []:
        content = item.get("content") or {}
        result["items"].append(
            {
                "number": content.get("number", 0),
                "title": item.get("title") or content.get("title", ""),
                "url": content.get("url", ""),
                "repository": content.get("repository", ""),
                "status": item.get("status", ""),
                "type": content.get("type", item.get("type", "")),
            }
        )
    return result


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("repo")
    parser.add_argument("issue", type=int)
    parser.add_argument("--project", default="Looprails Roadmap")
    parser.add_argument("--workdir", default="")
    parser.add_argument("--fake", action="store_true")
    args = parser.parse_args()

    if args.issue < 1:
        print("fetch.py: the issue number is at least 1", file=sys.stderr)
        return 2
    if "/" not in args.repo:
        print("fetch.py: the repo is owner/name", file=sys.stderr)
        return 2
    owner = args.repo.split("/", 1)[0]

    workdir = args.workdir
    if not workdir:
        run_dir = os.environ.get("LOOPRAIL_CURRENT_RUN_DIR", "")
        if not run_dir:
            print("fetch.py: LOOPRAIL_CURRENT_RUN_DIR is not set and --workdir was not given", file=sys.stderr)
            return 2
        workdir = os.path.join(run_dir, "tickets")
    workdir = os.path.abspath(workdir)
    os.makedirs(workdir, exist_ok=True)

    fields = "number,title,body,url,state,labels,author,createdAt,comments"
    issue = gh_json(["issue", "view", str(args.issue), "--repo", args.repo, "--json", fields], args.fake)
    if issue is None:
        issue = {"number": args.issue, "title": f"(fake) issue {args.issue}", "body": "", "comments": [], "labels": []}

    with open(os.path.join(workdir, "ticket.md"), "w", encoding="utf-8") as f:
        f.write(ticket_markdown(issue))

    features, fixes = open_issues(args.repo, args.issue, args.fake)
    project = project_items(owner, args.project, args.fake)
    payload = {
        "repo": args.repo,
        "issue": args.issue,
        "title": issue["title"],
        "url": issue.get("url", ""),
        "labels": [label["name"] for label in issue.get("labels") or []],
        "features": features,
        "fixes": fixes,
        "project": project,
    }
    with open(os.path.join(workdir, "open.json"), "w", encoding="utf-8") as f:
        json.dump(payload, f, indent=2, ensure_ascii=False)
        f.write("\n")

    json.dump({"workdir": workdir, "title": issue["title"]}, sys.stdout)
    print()
    return 0


if __name__ == "__main__":
    sys.exit(main())
