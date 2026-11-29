---
name: github-issues
description: Write and present GitHub issues for SkyG-Org/Looprail.
---

# GitHub issues for SkyG-Org/Looprail

Check for open duplicates before filing. Reserve the Urgent priority for issues the person designates as urgent.

## Write the body

Write the body for an agent that has only the issue. Use these headings, in order:

1. `## Summary`: what goes wrong, with a concrete example of what a user sees today.
2. `## Why`: what it costs the user or the repo, so the priority can be judged.
3. `## Where`: the files and functions that hold the behaviour.
4. `## Proposal`: the shape of the fix, in numbered steps.
5. `## Acceptance criteria`: what must be true when it is done, so anyone can check without reading the diff.

Name the user-visible symptom, how often it occurs and how much code it reaches. Link related issues.

## Always give the full link

Whenever you report an issue to the human, whether a created issue, a related one or a list someone asked you to pull up, give its full link and its state, like `#14 (open) https://github.com/SkyG-Org/Looprail/issues/14`. Never a bare number. For a pull request use `https://github.com/SkyG-Org/Looprail/pull/<N>`. A list of issues is a list of links, one per line.

Only ever show **open** issues, unless the human names a closed one. When a closed issue really is the parent of the work, such as the merged PR a follow-up came from, say so in one line without making it a list entry.

## The project and its Status

Every issue is tracked on the [Looprails: Roadmap project](https://github.com/orgs/SkyG-Org/projects/15) through its `Status`.

| Status | When to use it |
| --- | --- |
| Follow Up | Work identified while reviewing or implementing a ticket. |
| Needs Scoping | An idea needs clarification. |
| Ready for Work | The scope is clear and the ticket awaits scheduling or a dependency. |
| Planned Next (Simple) | A person schedules a ticket one coder can complete in one pull request. |
| Planned Next (Complex) | A person schedules a larger ticket that will land in one pull request. |

A `needs-scoping` or `follow-up` issue still takes the body headings above, as far as what is known allows. Say in `## Summary` what is not known yet.
