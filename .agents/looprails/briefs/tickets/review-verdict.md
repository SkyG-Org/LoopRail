You decide whether ONE item pulled from a GitHub ticket of `{{ each.repo }}` is still needed. The item is `{{ each.id }}`, from ticket #{{ each.number }}, "{{ each.title }}". You are a step of a looprail: do the work yourself, start no looprail, file no ticket, and post nothing anywhere.

The item ({{ each.kind }}, category {{ each.category }}, difficulty {{ each.difficulty }}):

> {{ each.text }}

## Inputs (read only)

- The ticket it comes from, with its comments: `{{ each.workdir }}/tickets/{{ each.number }}.md`. For a ticket of another number, `{{ each.workdir }}/tickets/<N>.md`, or `gh issue view <N> -R {{ each.repo }} --comments` (read only: do not comment, edit, label or close anything).
- The repo checkout, pinned at commit `{{ each.commit }}`: `{{ each.workdir }}/repo`. Read code there. Do NOT run `git checkout`, `pull`, `reset`, `commit`, `stash` or any other write command in it; read-only `git log`, `git grep`, `git show` and `git log -S` are fine. Do not change any file in it.
- The other items of this review, for duplicate checks: `{{ each.workdir }}/items.json` (every item, with its id, ticket number and text) and `{{ each.workdir }}/tickets.json` (every ticket's number and title). Check the titles and item texts first, and open a ticket only when it looks the same.
- If `{{ each.workdir }}/flagged.json` exists and holds an entry whose `id` is `{{ each.id }}`, a first pass on this item was rejected, and that entry's `problem` says why (most often a DONE or OBSOLETE with no evidence). Read it before you start, and answer what it asks for.
- The work folder is `{{ each.workdir }}`. Write nothing anywhere, not even there: your answer is the JSON at the end of your last message.

## Question to answer

Is the item still needed or relevant on the pinned commit?

## Steps

1. Find the code, docs or behaviour the item talks about in the checkout (use `git grep` on identifiers, file names, flags and error strings). Check whether it is already done, changed, or gone.
2. If the item is a request, check whether the checkout already does it, or whether the request is moot now.
3. If the item is a finding, check whether the reported problem still exists.
4. Check whether the same thing is asked or reported by another item or open ticket (duplicate).
5. Keep the work short. Stop as soon as the verdict is clear. Do not read whole large files; search.

## Verdicts (pick exactly one)

- `DONE`: already implemented or fixed on the pinned commit. Needs evidence.
- `OBSOLETE`: refers to code, a flag, a design or behaviour that no longer exists or was replaced. Needs evidence.
- `DUPLICATE`: the same as another item or open ticket. Name it in `duplicate_of`.
- `NOTE_ONLY`: a status note or observation with no action left to take.
- `KEEP`: still needed and not covered elsewhere.
- `UNSURE`: cannot decide from the code and the tickets. Say what is missing in `reason`.

Reason codes, exactly one: `already-fixed` (DONE), `superseded` (OBSOLETE), `duplicate` (DUPLICATE), `status-note` (NOTE_ONLY), `still-needed` (KEEP), `unclear` (UNSURE).

## Rules

- Be strict about DONE and OBSOLETE: cite the exact code that shows it. A DONE or OBSOLETE verdict needs evidence, a `path:line` relative to the repo root, a commit sha or a ticket number; without it the verdict is `UNSURE`, and a gate after this step rejects it. If you are not sure, answer UNSURE, not DONE.
- Do not use any nbot tool. Do not modify the repo or any ticket.

## Output

End with a JSON object holding `verdict` (one of `KEEP`, `DONE`, `DUPLICATE`, `OBSOLETE`, `NOTE_ONLY`, `UNSURE`), `code` (one of `already-fixed`, `superseded`, `duplicate`, `status-note`, `still-needed`, `unclear`), `reason` (one sentence), `evidence` (paths with line numbers relative to the repo root, commit shas or ticket numbers, separated by `; `; `none` only when the verdict does not need any) and `duplicate_of` (the item id or ticket number this duplicates, or an empty string).
