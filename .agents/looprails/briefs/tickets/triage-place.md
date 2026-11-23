You place the items of GitHub issue #{{ inputs.issue }} of `{{ inputs.repo }}`, "{{ steps.fetch.outputs.title }}", against the roadmap, the open fix tickets and main. You are a step of a looprail: do the work yourself, start no looprail, file no ticket, call no `gh` command that writes, and commit or push nothing.

The work folder is `{{ steps.fetch.outputs.workdir }}`. The directory you run in is a checkout of the repo on main: read it as much as you need, run read-only commands such as `git log` and `grep`, and change nothing in it. Write nothing anywhere: your answer is your last message.

Read first:

- `{{ steps.fetch.outputs.workdir }}/ticket.md`: the issue with its body and comments.
- `{{ steps.fetch.outputs.workdir }}/split.json`: the issue's items, each with `k`, `kind`, `text`, `category` and `difficulty`.
- `{{ steps.fetch.outputs.workdir }}/open.json`: `features`, the open issues labelled `feature`; `fixes`, the open issues titled `Fix: ...`; and `project`, the roadmap project's items when the project exists. Each lists number, title and labels.

For each item, decide one placement:

- `new-feature`: it asks for something the repo does not have and no open feature ticket covers, so it belongs on the roadmap.
- `overlaps`: an open feature or fix ticket in `open.json` already covers it. Set `overlaps_issue` to that ticket's number. Prefer the ticket whose title or body names the same thing; do not stretch a ticket to cover an item it does not mention.
- `done`: main already has it. Set `evidence` to what shows it: a `path:line`, a commit, or a merged pull request or closed ticket number. Without evidence, the placement is `keep`, not `done`.
- `keep`: none of the above, or you are not sure: the item stays as it is on this issue.

Set `overlaps_issue` to 0 and `evidence` to an empty string when they do not apply. Give every item a `reason`, one or two sentences, and name in words the `feature` the item belongs to (a capability a user would name, such as "human steps" or "the render page") and the `component` it touches (the part of the code, such as "the validator" or "the web UI"), reusing names the repo's docs and open tickets already use.

Then suggest one action for the whole issue:

- `label-feature` when the items are new features, or the main one is: the issue gets the `feature` label and goes on the roadmap.
- `merge` when the items overlap one open ticket: the issue is closed as a duplicate of it, with a link.
- `close-done` when every item is done on main, with evidence.
- `leave` otherwise: a mix, or a plain fix that stands on its own.

Give `why` in one or two sentences a person can read as the question "should we do this?".

End with a JSON object holding `placements`: a list with one entry per item, each with `k`, `placement`, `overlaps_issue`, `evidence`, `reason`, `feature` and `component`; `suggestion`: one of `label-feature`, `merge`, `close-done` or `leave`; and `why`: the sentence or two behind it.
