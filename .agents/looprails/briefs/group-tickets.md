Group GitHub tickets of SkyG-Org/LoopRail into batches. Each batch becomes one change, one pull request and one run of the single-ticket looprail.

The tickets to group are the issue numbers in the file `kept.txt` in the folder named by the environment variable NBOT_LR_RUN_DIR, one per line. If the file is missing or empty, there is nothing to group: end with an empty `batches` list. Read each with `gh issue view <number> --comments`, then read the code on `origin/main` (`git show origin/main:<path>`, `git grep <pattern> origin/main`) to find the files and packages each ticket touches. Change nothing.

Group by the area of code the tickets touch, with two aims:

1. Batches run in parallel, so two batches should not edit the same files or the same package. Tickets that touch the same files go in one batch. Keep tickets that would conflict out of different batches, even when that makes one batch large.
2. Put tickets together when one change can fix more than one of them: the same root cause, the same function, or a feature and the bug it exposes.

A ticket on its own is a batch of one. Do not pad a batch with tickets that share only a theme. Every ticket in `kept.txt` appears in exactly one batch.

Each batch has:

- `type`: `bug`, `feature` or `chore`, by what most of its tickets are.
- `slug`: a short lowercase name with hyphens, at most 40 characters, for the branch and worktree.
- `title`: the title of the batch issue, naming what the batch fixes.
- `children`: the ticket numbers of the batch, separated by spaces, such as `12 15 19`.
- `body`: the body of the batch issue in Markdown, with `## Summary` (what the batch fixes and why these tickets go together), `## Where` (the files and functions), `## Tickets` (one line per ticket, `- #12 title`) and `## Acceptance criteria` (what must be true when every ticket is fixed).

End with a JSON object: `batches` is the list.
