#!/usr/bin/env python3
"""Posts one comment on the issue with the items, their placements and the suggestion.

suggest.py <workdir> <owner/repo> <issue> <suggestion> <why> --placements <json>... [--fake]

Reads <workdir>/split.json, writes the placements to <workdir>/place.json
(act.py reads it), renders the comment to <workdir>/comment.md and posts it
with gh. Prints the output comment_url as one JSON object. With --fake, the
comment is printed instead of posted, and comment_url is a placeholder.
looprail hands a list reference to a shell command as one word per element,
with the flag repeated before each, so --placements takes one JSON object
per argument; one JSON list is taken too.
"""
import argparse
import json
import os
import subprocess
import sys

MARKER = "<!-- ticket-triage: {repo} {issue} -->"

SUGGESTIONS = {
    "label-feature": "label it `feature` and add it to the roadmap project",
    "merge": "merge it into the open ticket it overlaps and close this one as a duplicate",
    "close-done": "close it as completed: main already has it",
    "leave": "leave it open as it is",
}

PLACEMENTS = {
    "new-feature": "new feature, belongs on the roadmap",
    "overlaps": "overlaps #{n}",
    "done": "done on main",
    "keep": "keep as is",
}


def cell(text):
    """One table cell: no pipes or line breaks."""
    return " ".join(str(text or "").replace("|", "\\|").split())


def parse_json_args(raw_args):
    values = []
    for raw in raw_args or []:
        try:
            value = json.loads(raw)
        except json.JSONDecodeError as err:
            raise SystemExit(f"suggest.py: not JSON: {raw[:80]!r}: {err}")
        if isinstance(value, list):
            values.extend(value)
        else:
            values.append(value)
    return values


def placement_text(placement):
    kind = placement.get("placement", "keep")
    text = PLACEMENTS.get(kind, kind)
    if kind == "overlaps":
        n = int(placement.get("overlaps_issue") or 0)
        text = text.format(n=n) if n else "overlaps an open ticket (not named)"
    evidence = placement.get("evidence") or ""
    if kind == "done" and evidence:
        text += f" ({cell(evidence)})"
    return text


def render(repo, issue, items, placements, suggestion, why):
    by_k = {int(p.get("k", 0)): p for p in placements}
    lines = [
        "## Triage",
        "",
        f"The `ticket-triage` looprail read this issue and split it into {len(items)} item{'s' if len(items) != 1 else ''}:",
        "",
        "| # | Kind | Item | Category | Difficulty | Placement | Feature | Component |",
        "|---|---|---|---|---|---|---|---|",
    ]
    for item in items:
        k = int(item.get("k", 0))
        p = by_k.get(k, {})
        lines.append(
            "| "
            + " | ".join(
                [
                    str(k),
                    cell(item.get("kind")),
                    cell(item.get("text")),
                    cell(item.get("category")),
                    cell(item.get("difficulty")),
                    cell(placement_text(p)) if p else "(no placement)",
                    cell(p.get("feature", "")),
                    cell(p.get("component", "")),
                ]
            )
            + " |"
        )
    reasons = [(int(p.get("k", 0)), p.get("reason") or "") for p in placements if p.get("reason")]
    if reasons:
        lines += ["", "Why each placement:", ""]
        for k, reason in sorted(reasons):
            lines.append(f"- {k}: {' '.join(reason.split())}")
    lines += [
        "",
        f"**Suggestion: `{suggestion}`**, {SUGGESTIONS.get(suggestion, suggestion)}.",
        "",
        " ".join(why.split()),
        "",
        "This comment changes nothing; a person picks what happens next in the looprail.",
        "",
        MARKER.format(repo=repo, issue=issue),
    ]
    return "\n".join(lines) + "\n"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("workdir")
    parser.add_argument("repo")
    parser.add_argument("issue", type=int)
    parser.add_argument("suggestion", choices=sorted(SUGGESTIONS))
    parser.add_argument("why")
    parser.add_argument("--placements", action="append", default=[])
    parser.add_argument("--fake", action="store_true")
    args = parser.parse_args()

    split_path = os.path.join(args.workdir, "split.json")
    try:
        with open(split_path, encoding="utf-8") as f:
            items = json.load(f)
    except OSError as err:
        raise SystemExit(f"suggest.py: cannot read {split_path}: {err}")
    placements = parse_json_args(args.placements)
    if len(placements) != len(items):
        print(
            f"suggest.py: {len(items)} items but {len(placements)} placements; the comment marks the missing ones",
            file=sys.stderr,
        )

    with open(os.path.join(args.workdir, "place.json"), "w", encoding="utf-8") as f:
        json.dump({"suggestion": args.suggestion, "why": args.why, "placements": placements}, f, indent=2, ensure_ascii=False)
        f.write("\n")

    body = render(args.repo, args.issue, items, placements, args.suggestion, args.why)
    comment_path = os.path.join(args.workdir, "comment.md")
    with open(comment_path, "w", encoding="utf-8") as f:
        f.write(body)

    if args.fake:
        print(f"[fake] gh issue comment {args.issue} --repo {args.repo} --body-file {comment_path}", file=sys.stderr)
        sys.stdout.write(body)
        json.dump({"comment_url": f"fake://{args.repo}/issues/{args.issue}#triage"}, sys.stdout)
        print()
        return 0

    done = subprocess.run(
        ["gh", "issue", "comment", str(args.issue), "--repo", args.repo, "--body-file", comment_path],
        capture_output=True,
        text=True,
    )
    if done.returncode != 0:
        sys.stderr.write(done.stderr)
        raise SystemExit(f"suggest.py: gh issue comment failed with {done.returncode}")
    url = done.stdout.strip().splitlines()[-1] if done.stdout.strip() else ""
    if not url:
        raise SystemExit("suggest.py: gh issue comment printed no URL")
    json.dump({"comment_url": url}, sys.stdout)
    print()
    return 0


if __name__ == "__main__":
    sys.exit(main())
