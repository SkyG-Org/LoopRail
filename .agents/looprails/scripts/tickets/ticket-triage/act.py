#!/usr/bin/env python3
"""Does the one action a person chose for the issue.

act.py <workdir> <owner/repo> <issue> <action> [--project <title>] [--fake]

Actions:
  label-feature  adds the `feature` label and adds the issue to the project,
                 creating the project when the owner has none of that title.
  merge          comments on the overlapped issue with a link to this one and
                 closes this one as a duplicate of it.
  close-done     closes the issue as completed, with the evidence in a comment.
  leave          does nothing.

The overlapped issue and the evidence come from <workdir>/place.json, which
suggest.py wrote. --fake prints each gh command instead of running it.
"""
import argparse
import json
import os
import subprocess
import sys

MARKER = "<!-- ticket-triage: {repo} {issue} -->"


class Gh:
    def __init__(self, fake):
        self.fake = fake

    def run(self, args, check=True):
        """Runs gh; returns (code, stdout, stderr). --fake prints and returns success."""
        if self.fake:
            print("[fake] gh " + " ".join(_quote(a) for a in args))
            return 0, "", ""
        done = subprocess.run(["gh", *args], capture_output=True, text=True)
        if check and done.returncode != 0:
            sys.stderr.write(done.stderr)
            raise SystemExit(f"act.py: gh {' '.join(args)} failed with {done.returncode}")
        return done.returncode, done.stdout, done.stderr

    def json(self, args, default=None):
        _, out, _ = self.run(args)
        if not out.strip():
            return default
        return json.loads(out)


def _quote(arg):
    if any(c.isspace() for c in arg) or not arg:
        return "'" + arg.replace("'", "'\\''") + "'"
    return arg


def load_place(workdir):
    path = os.path.join(workdir, "place.json")
    try:
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except OSError as err:
        raise SystemExit(f"act.py: cannot read {path}, which suggest.py writes: {err}")


def overlapped_issue(place):
    """The open ticket the items overlap: the most named one, the first on a tie."""
    counts = {}
    order = []
    for p in place.get("placements") or []:
        if p.get("placement") != "overlaps":
            continue
        n = int(p.get("overlaps_issue") or 0)
        if n < 1:
            continue
        if n not in counts:
            order.append(n)
        counts[n] = counts.get(n, 0) + 1
    if not order:
        return 0
    return max(order, key=lambda n: (counts[n], -order.index(n)))


def done_evidence(place):
    lines = []
    for p in place.get("placements") or []:
        k = p.get("k", "?")
        evidence = " ".join((p.get("evidence") or "").split())
        reason = " ".join((p.get("reason") or "").split())
        if p.get("placement") == "done" or evidence:
            lines.append(f"- {k}: {evidence or '(no evidence given)'}" + (f", {reason}" if reason else ""))
    return lines


def label_feature(gh, repo, issue, project):
    owner = repo.split("/", 1)[0]
    gh.run(["issue", "edit", str(issue), "--repo", repo, "--add-label", "feature"])
    projects = gh.json(["project", "list", "--owner", owner, "--format", "json", "--limit", "100"], default={})
    match = next((p for p in (projects or {}).get("projects") or [] if p.get("title") == project and not p.get("closed")), None)
    if match is None:
        created = gh.json(["project", "create", "--owner", owner, "--title", project, "--format", "json"], default={})
        number = (created or {}).get("number", 0)
        if not number and not gh.fake:
            raise SystemExit(f"act.py: gh project create gave no number for {project!r}")
        print(f"act.py: created project {project!r} as #{number}")
    else:
        number = match["number"]
    issue_url = f"https://github.com/{repo}/issues/{issue}"
    gh.run(["project", "item-add", str(number or 0), "--owner", owner, "--url", issue_url])
    print(f"act.py: #{issue} labelled feature and added to project {project!r}")


def merge(gh, repo, issue, place):
    target = overlapped_issue(place)
    if target < 1:
        raise SystemExit("act.py: merge needs an overlapped issue, and no placement names one")
    if target == issue:
        raise SystemExit("act.py: the overlapped issue is this issue")
    why = " ".join((place.get("why") or "").split())
    on_target = (
        f"#{issue} overlaps this ticket and was closed as a duplicate of it by the `ticket-triage` looprail."
        + (f"\n\n{why}" if why else "")
        + "\n\n"
        + MARKER.format(repo=repo, issue=issue)
    )
    gh.run(["issue", "comment", str(target), "--repo", repo, "--body", on_target])
    on_issue = f"Closed as a duplicate of #{target}, which covers what this issue asks for." + (f"\n\n{why}" if why else "")
    code, _, err = gh.run(
        ["issue", "close", str(issue), "--repo", repo, "--reason", "duplicate", "--comment", on_issue],
        check=False,
    )
    if code != 0:
        # Older gh accepts only completed and not planned.
        print(f"act.py: closing as duplicate failed ({err.strip()}), closing as not planned", file=sys.stderr)
        gh.run(["issue", "close", str(issue), "--repo", repo, "--reason", "not planned", "--comment", on_issue])
    print(f"act.py: #{issue} merged into #{target}")


def close_done(gh, repo, issue, place):
    lines = done_evidence(place)
    why = " ".join((place.get("why") or "").split())
    body = "Closed as completed: main already has this."
    if why:
        body += f"\n\n{why}"
    if lines:
        body += "\n\nEvidence per item:\n\n" + "\n".join(lines)
    gh.run(["issue", "close", str(issue), "--repo", repo, "--reason", "completed", "--comment", body])
    print(f"act.py: #{issue} closed as completed")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("workdir")
    parser.add_argument("repo")
    parser.add_argument("issue", type=int)
    parser.add_argument("action", choices=["label-feature", "merge", "close-done", "leave"])
    parser.add_argument("--project", default="Looprails Roadmap")
    parser.add_argument("--fake", action="store_true")
    args = parser.parse_args()

    if "/" not in args.repo:
        print("act.py: the repo is owner/name", file=sys.stderr)
        return 2
    gh = Gh(args.fake)
    if args.action == "leave":
        print(f"act.py: leaving #{args.issue} as it is")
        return 0
    if args.action == "label-feature":
        label_feature(gh, args.repo, args.issue, args.project)
        return 0
    place = load_place(args.workdir)
    if args.action == "merge":
        merge(gh, args.repo, args.issue, place)
    else:
        close_done(gh, args.repo, args.issue, place)
    return 0


if __name__ == "__main__":
    sys.exit(main())
