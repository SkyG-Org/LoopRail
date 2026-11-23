#!/usr/bin/env python3
"""Checks out the repo read-only and lists its tickets: fetch.py <owner/name> <open|all> <commit>.

Makes $LOOPRAIL_CURRENT_RUN_DIR/tickets, the work folder, and in it:
  repo/            the repo, at <commit> or at the head of its default branch
  tickets.json     [{number, title, workdir, repo, commit}]
  tickets/<N>.md   each ticket's title, body and comments
Prints one JSON object with workdir, commit and tickets for $LOOPRAIL_OUTPUTS.
"""
import json
import os
import subprocess
import sys

FIELDS = "number,title,body,state,url,labels,comments,createdAt,closedAt"


def run(args, cwd=None):
    proc = subprocess.run(args, cwd=cwd, capture_output=True, text=True)
    if proc.returncode != 0:
        sys.stderr.write(f"{' '.join(args)}\n{proc.stderr}")
        sys.exit(1)
    return proc.stdout.strip()


def checkout(repo, commit, workdir):
    path = os.path.join(workdir, "repo")
    if os.path.isdir(os.path.join(path, ".git")):
        run(["git", "-C", path, "fetch", "--quiet", "origin"])
    else:
        run(["gh", "repo", "clone", repo, path, "--", "--quiet"])
    if commit:
        if subprocess.run(["git", "-C", path, "cat-file", "-e", f"{commit}^{{commit}}"],
                          capture_output=True).returncode != 0:
            run(["git", "-C", path, "fetch", "--quiet", "origin", commit])
        target = commit
    else:
        branch = run(["gh", "repo", "view", repo, "--json", "defaultBranchRef",
                      "--jq", ".defaultBranchRef.name"])
        target = f"origin/{branch}"
    run(["git", "-C", path, "checkout", "--quiet", "--detach", target])
    return run(["git", "-C", path, "rev-parse", "HEAD"])


def ticket_md(t):
    labels = ", ".join(l.get("name", "") for l in t.get("labels") or [])
    lines = [f"# #{t['number']} {t['title']}", "",
             f"- State: {t.get('state', '')}",
             f"- URL: {t.get('url', '')}",
             f"- Labels: {labels or 'none'}",
             f"- Created: {t.get('createdAt', '')}", "",
             "## Body", "", (t.get("body") or "").strip() or "(empty)", ""]
    comments = t.get("comments") or []
    lines += ["## Comments", ""]
    if not comments:
        lines.append("(none)")
    for c in comments:
        author = (c.get("author") or {}).get("login", "unknown")
        lines += [f"### {author} on {c.get('createdAt', '')}", "", (c.get("body") or "").strip(), ""]
    return "\n".join(lines) + "\n"


def main() -> int:
    if len(sys.argv) != 4:
        print("usage: fetch.py <owner/name> <open|all> <commit>", file=sys.stderr)
        return 2
    repo, state, commit = sys.argv[1:]
    if state not in ("open", "all"):
        print(f"state must be open or all, not {state!r}", file=sys.stderr)
        return 2
    run_dir = os.environ.get("LOOPRAIL_CURRENT_RUN_DIR")
    if not run_dir:
        print("LOOPRAIL_CURRENT_RUN_DIR is not set", file=sys.stderr)
        return 2
    workdir = os.path.abspath(os.path.join(run_dir, "tickets"))
    os.makedirs(os.path.join(workdir, "tickets"), exist_ok=True)

    sha = checkout(repo, commit, workdir)

    raw = run(["gh", "issue", "list", "-R", repo, "--state", state, "--limit", "1000",
               "--json", FIELDS])
    issues = sorted(json.loads(raw), key=lambda t: t["number"])
    tickets = []
    for t in issues:
        with open(os.path.join(workdir, "tickets", f"{t['number']}.md"), "w", encoding="utf-8") as f:
            f.write(ticket_md(t))
        tickets.append({"number": t["number"], "title": t["title"], "workdir": workdir,
                        "repo": repo, "commit": sha})
    with open(os.path.join(workdir, "tickets.json"), "w", encoding="utf-8") as f:
        json.dump(tickets, f, indent=2, ensure_ascii=False)
        f.write("\n")
    print(json.dumps({"workdir": workdir, "commit": sha, "tickets": tickets}))
    return 0


if __name__ == "__main__":
    sys.exit(main())
