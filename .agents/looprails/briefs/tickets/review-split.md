You split ONE GitHub ticket of `{{ each.repo }}` into its items: ticket #{{ each.number }}, "{{ each.title }}". You are a step of a looprail: do the work yourself, start no looprail, file no ticket, and post nothing anywhere.

## Inputs (read only)

- The ticket's title, body and comments: `{{ each.workdir }}/tickets/{{ each.number }}.md`.
- The repo checkout, pinned at commit `{{ each.commit }}`: `{{ each.workdir }}/repo`. Read code there when a line of the ticket is unclear without it. Do NOT run `git checkout`, `pull`, `reset`, `commit`, `stash` or any other write command in it; read-only `git log`, `git grep` and `git show` are fine. Do not change any file in it.
- The work folder is `{{ each.workdir }}`. Write nothing anywhere, not even there: your answer is the JSON at the end of your last message.

## What to decide

Split the ticket into items. An item is one finding or one request:

- A `finding` reports something that is wrong, missing, risky or inconsistent, as the ticket or a comment describes it (a review follow-up is usually several findings).
- A `request` asks for something to be done: a change, a feature, a test, a decision.

Rules:

- One item per distinct thing. A ticket that asks for one change is one item; a follow-up ticket with six review findings is six items. Do not merge distinct things, and do not split one thing in two.
- Keep each item's text self-contained: one or two sentences in the ticket's own terms, naming the file, flag, command or behaviour it is about, so a reader who has not seen the ticket understands it. Keep names and paths as the ticket writes them.
- Use the comments: a comment that adds a finding or a request gives an item; a comment that only says "done" or "agreed" does not (the next step judges what is already done, so do not drop an item because a comment says it was fixed).
- `category`, exactly one of: `test enhancements` (adds or improves tests), `code clean up` (naming, comments, structure, dead code, with no change in behaviour), `new feature` (a capability the product does not have), `feature enhancement` (a change to a capability it has, bug fixes among them), `security issue`, `other` (docs, process, questions, anything else).
- `difficulty`, exactly one of: `easy` (one small change in one place, under an hour), `medium` (a few files or a design choice, a day at most), `hard` (a new subsystem, a format change, or work across many files).
- `reason`: a few words on what the work is, which justify the difficulty, as "add Config fields to the render model".
- `k` counts from 1 in the order the items appear in the ticket, with no gaps.

Keep the work short: read the ticket, look at the code only where you must, and answer.

## Output

End with a JSON object holding `items`: a list with one object per item, in ticket order, each with `k` (int, from 1), `kind` (`finding` or `request`), `text` (the self-contained item text), `category` (one of the six above), `difficulty` (`easy`, `medium` or `hard`) and `reason` (a few words on the work). A ticket with nothing to act on, such as one that only holds a status note, still gives one item, with its category `other`, so that the next step can judge it.
