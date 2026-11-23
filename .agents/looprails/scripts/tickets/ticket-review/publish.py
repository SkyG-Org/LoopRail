#!/usr/bin/env python3
"""Publishes the review: publish.py <workdir> <owner/name> <discussion>.

Uploads report/, proposals/*.md and final-review.json to one secret gist
(gists have no folders, so files are prefixed report- and proposal-), and,
when <discussion> is not 0, posts a comment with the links on that discussion
of the repo. Prints {"gist_url": ...} for $LOOPRAIL_OUTPUTS.
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile

DISCUSSION_QUERY = """query($owner: String!, $name: String!, $n: Int!) {
  repository(owner: $owner, name: $name) { discussion(number: $n) { id } }
}"""
COMMENT_MUTATION = """mutation($id: ID!, $body: String!) {
  addDiscussionComment(input: {discussionId: $id, body: $body}) { comment { url } }
}"""


def run(args, cwd=None):
    proc = subprocess.run(args, cwd=cwd, capture_output=True, text=True)
    if proc.returncode != 0:
        sys.stderr.write(f"{' '.join(args)}\n{proc.stderr}")
        sys.exit(1)
    return proc.stdout.strip()


def gather(workdir, staging):
    """Copies the files to publish into staging with flat names; returns them."""
    names = []

    def add(src, name):
        if os.path.isfile(src) and os.path.getsize(src) > 0:
            shutil.copyfile(src, os.path.join(staging, name))
            names.append(name)

    report = os.path.join(workdir, "report")
    if os.path.isdir(report):
        for entry in sorted(os.listdir(report)):
            add(os.path.join(report, entry), f"report-{entry}")
    proposals = os.path.join(workdir, "proposals")
    if os.path.isdir(proposals):
        for entry in sorted(os.listdir(proposals)):
            if entry.endswith(".md"):
                add(os.path.join(proposals, entry), f"proposal-{entry}")
    add(os.path.join(workdir, "final-review.json"), "final-review.json")
    return names


def comment_body(repo, commit, gist_url, names, workdir):
    lines = [f"## Ticket review of `{repo}` at `{commit}`", "",
             f"The report, the proposals and the decision file are in a secret gist: {gist_url}", "",
             "- `report-review-report.html` is the report: download it and open it in a browser; "
             "a gist shows it as text. Its Copy JSON button gives the decision file for `ticket-apply`.",
             "- `final-review.json` is that file with every decision unset.",
             "- `proposal-<F>-<C>.md` is the fix proposal of one feature x component group.", "",
             f"Files: {', '.join(f'`{n}`' for n in names)}", "",
             f"The run's work folder is `{workdir}`."]
    return "\n".join(lines)


def main() -> int:
    if len(sys.argv) != 4:
        print("usage: publish.py <workdir> <owner/name> <discussion>", file=sys.stderr)
        return 2
    workdir, repo, discussion = os.path.abspath(sys.argv[1]), sys.argv[2], int(sys.argv[3])
    commit = ""
    tickets = os.path.join(workdir, "tickets.json")
    if os.path.isfile(tickets):
        with open(tickets, encoding="utf-8") as f:
            rows = json.load(f)
        if rows:
            commit = rows[0].get("commit", "")

    staging = tempfile.mkdtemp(prefix="ticket-review-gist-")
    try:
        names = gather(workdir, staging)
        if not names:
            print("nothing to publish: no report, proposals or final-review.json", file=sys.stderr)
            return 1
        # A gist is secret unless --public is given.
        out = run(["gh", "gist", "create", "--desc", f"ticket-review of {repo} at {commit}"] + names,
                  cwd=staging)
    finally:
        shutil.rmtree(staging, ignore_errors=True)
    gist_url = [l for l in out.splitlines() if l.startswith("https://")][-1]

    if discussion:
        owner, name = repo.split("/", 1)
        node = run(["gh", "api", "graphql", "-f", f"query={DISCUSSION_QUERY}", "-F", f"owner={owner}",
                    "-F", f"name={name}", "-F", f"n={discussion}", "--jq", ".data.repository.discussion.id"])
        body = comment_body(repo, commit, gist_url, names, workdir)
        url = run(["gh", "api", "graphql", "-f", f"query={COMMENT_MUTATION}", "-F", f"id={node}",
                   "-f", f"body={body}", "--jq", ".data.addDiscussionComment.comment.url"])
        print(f"commented on discussion #{discussion}: {url}", file=sys.stderr)

    print(json.dumps({"gist_url": gist_url}))
    return 0


if __name__ == "__main__":
    sys.exit(main())
