---
name: github-issues
description: Create GitHub issues for SkyG-Org/LoopRail with every required field and label filled in, as AGENTS.md asks. Use whenever a request is too big for a quick code run and must be turned into an issue for single-ticket or wave-tickets.
---

# GitHub issues for SkyG-Org/LoopRail

A quick ask runs `code.toml` in a worktree from `worktree.toml`, with no issue. A request too big for that becomes a GitHub issue, which runs through `single-ticket`; several issues run through `wave-tickets`. Every issue must be complete before it is filed.

## 1. Pick the type label (exactly one)

`bug`, `feature`, or `chore`. Never two of these on one issue.

## 2. Pick the area label and project

Add `area: repo-quality` when the work is about keeping this repo healthy. Every issue goes in the org project **nbot looprails**. Every issue is in exactly one project.

## 3. GitHub issue type (`--type`)

- `bug` -> `Bug`
- `feature` -> `Feature`
- `chore` -> `Task`

## 4. Issue body (four parts)

1. **What goes wrong** (Summary): the symptom, with a concrete example of what a user sees today.
2. **Where**: files and functions that hold the behaviour.
3. **Proposal**: shape of the fix, in numbered steps.
4. **Acceptance criteria**: what must be true when done, so anyone can check without reading the diff.

Use `## Summary`, `## Why`, `## Where`, `## Proposal`, `## Acceptance criteria` headings. Add `## Related issues` when vetting found any overlapping or related issues.

## 0. Vet against similar issues (required before filing)

Before creating anything, search GitHub for issues that overlap in topic, symptom, or proposed change — **open issues only** (never closed ones):

```
gh issue list --repo SkyG-Org/LoopRail --search "<keywords>" --state open --limit 20
```

Report the candidates to the human **with their full links** (one line each, why it might overlap). Then decide together whether to:

- file a new issue (no meaningful overlap),
- add to / comment on an existing issue instead of filing new,
- file new but explicitly reference the related issue(s) (e.g. a `## Related issues` section in the body).

Do not file until the human confirms the vetting result. Record the search query and the issues considered alongside the issue (in a `## Related issues` section of the body when any exist).

## 5. Create the issue

```
gh issue create --repo SkyG-Org/LoopRail \
  --title "<what is wrong, in one line>" \
  --label <type-label> --label area:repo-quality \
  --type <Bug|Feature|Task> \
  --project "nbot looprails" \
  --body "<body>"
```

Skip `--label area:repo-quality` when that area does not fit.

## 6. Fill the fields

Set on the project item:

- Status = `Todo`
- Issue type = matching (Bug/Feature/Task)

**Priority and Effort live in exactly one place: the repository's GitHub issue fields.** Never express them any other way: no `sev:` label, no project Priority or Effort field, no priority word in a label.

- **Priority** = `Urgent`, `High`, `Medium` or `Low`
- **Effort** = `High`, `Medium` or `Low`

Never assign `Urgent` on your own. It is the person's call: use it only when the person says so for that issue, and never change an issue that already has it.

Priority, ranked for UX and app stability above all else: `High` for a user-visible failure or UX gap, a hang, crash, leak, double run or data loss, or stability that bites often; `Medium` for a contained bug or a smaller feature; `Low` for polish, docs, chores, tests, hardening with no live bug and open decisions.

Effort: `Low` (hours, one file), `Medium` (about a day), `High` (multi-day).

`gh` has no command for issue fields, so use GraphQL: read the field and option ids, read the issue's node id, then set each value.

```
gh api graphql -H "GraphQL-Features: issue_fields" -f query='{ organization(login:"SkyG-Org") { issueFields(first:20) { nodes { ... on IssueFieldSingleSelect { id name options { id name } } } } } }'

gh api graphql -H "GraphQL-Features: issue_fields" -f query='mutation { setIssueFieldValue(input: { issueId: "<issue node id>", issueFields: [{ fieldId: "<Priority id>", singleSelectOptionId: "<option id>" }, { fieldId: "<Effort id>", singleSelectOptionId: "<option id>" }] }) { issue { number } } }'
```

As of 2026-11-10 the ids are: Priority `IFSS_kgDOAvK2_Q` (Urgent `IFSSO_kgDOBSlXVQ`, High `IFSSO_kgDOBSlXVg`, Medium `IFSSO_kgDOBSlXWA`, Low `IFSSO_kgDOBSlXWw`), Effort `IFSS_kgDOAvK3BQ` (High `IFSSO_kgDOBSlXYA`, Medium `IFSSO_kgDOBSlXYQ`, Low `IFSSO_kgDOBSlXZQ`). Re-read them with the first query if a mutation fails. Read the values back after setting them, and report what the issue now shows. If the mutation is refused (missing scope), say so and leave the fields unset rather than guessing.

Verify the type label, area, issue type, issue-field priority and effort, and the vetting result (related issues considered) with the human before filing.

## 7. Always give the full link

Whenever you report an issue to the human — a vetting candidate, a `## Related issues` entry, a created issue, or a list someone asked you to pull up — give its full link and its state, like `#14 (open) https://github.com/SkyG-Org/LoopRail/issues/14`. Never a bare number. For a pull request use `https://github.com/SkyG-Org/LoopRail/pull/<N>`. A list of issues is a list of links, one per line.

Only ever show **open** issues. Drop closed and merged ones from vetting results, `## Related issues` lists and any list someone asks for, unless the human names one. When a closed issue really is the parent of the work (e.g. the merged PR a follow-up came from), say so in one line without making it a list entry.
