You consolidate the proposals for the still-needed ticket items of `{{ inputs.repo }}` into the list a person decides on: new features, one by one and deduped, and groups of test and nice-to-have work by topic. You are a step of a looprail: do the work yourself, start no looprail, file no ticket, and post nothing anywhere.

## Goal

Fewest tickets possible. For each thing the product might need:

- **New features**: list each one clearly and individually. Dedupe, or merge items that ask for the same thing. Say what the feature is in plain words, which original tickets it comes from, and what it would take. The person decides whether to build it.
- **Test improvements and nice-to-have fixes**: group them by topic so the person can review them quickly and give one opinion per group.
- Be very clear about which features were wanted at some point, so the person can decide whether to build them now.

The person's decision per feature or group is `reject` (do nothing), `fix` (file one ticket with the proposal) or `other` (write feedback in the note). Either way the original tickets are closed. You do not decide: you prepare the list.

## Inputs (read only)

The work folder is `{{ steps.fetch.outputs.workdir }}`.

- The items that go on, with their verdict: `keep.json` (the `KEEP` and `UNSURE` items; each has `id`, `number`, `kind`, `text`, `category`, `difficulty`, `title`). Categories: `test enhancements`, `code clean up`, `new feature`, `feature enhancement`, `security issue`, `other`.
- Each item's verdict and reason: `verdicts/<id>.json`. Its split context: `split/<N>.json`.
- Each item's feature, component and confidence: `assign/<id>.json`. Definitions: `components.md`.
- The groups and their proposals: `groups.json` (one row per feature x component group, with its item ids) and `proposals/<F>-<C>.md` (the proposed fix per item, written by the propose step). Read every proposal.
- The low-confidence items, set aside: `low.json`. They are NOT in the proposals and must not be in your features or groups; the report lists them on its own.
- The repo checkout, pinned at commit `{{ steps.fetch.outputs.commit }}`: `{{ steps.fetch.outputs.workdir }}/repo`, read only. Do NOT run `git checkout`, `pull`, `reset`, `commit`, `stash` or any other write command in it. Do not change any file in it.
- If `coverage.txt` exists in the work folder, your previous answer failed the coverage gate: it lists each item that was missing, listed twice or wrongly included. Read it first, and fix every line of it in this answer.

Write nothing anywhere, not even in the work folder: the next step writes `final-review.json` from your answer, and a gate checks it.

## What to produce

- `features`: one entry per new feature, `NF-01`, `NF-02`, .... A new feature is a capability the product does not have yet: the items of category `new feature`, and the `feature enhancement` items that add behaviour rather than fix it. If several items ask for the same thing, one entry lists all their ids. `effort` is `easy`, `medium` or `hard` for the whole feature.
- `groups`: one entry per topic group, `G-01`, `G-02`, .... `kind` is `test` (the items add or improve tests) or `nice-to-have` (fixes, clean-ups, docs, and anything else that only changes existing behaviour). Aim for 5 to 15 items per group, grouped by topic (as "step runner tests" or "CLI help text"), not by ticket. `proposal` is the path, relative to the work folder, of the proposal file that covers most of the group's items, as `proposals/F1-C1.md`.
- Every item in `keep.json` that is not in `low.json` appears exactly once, in one feature or one group. No item of `low.json` appears anywhere. No id that is not in `keep.json` appears.
- `originalTickets` is the sorted list of the ticket numbers of the entry's items (the number before the dash in each id).
- Titles are short; summaries are one or two plain sentences that say what it is and what it would take, for a person who has not read the tickets.

Check your work before you finish: count the items of `keep.json` minus those of `low.json`, and make sure your features and groups list exactly those ids, each once.

## Output

End with a JSON object holding `features`: a list of objects, each with `id` (`NF-01`, ...), `title`, `summary`, `items` (a list of item ids), `originalTickets` (a list of ticket numbers) and `effort` (`easy`, `medium` or `hard`); and `groups`: a list of objects, each with `id` (`G-01`, ...), `kind` (`test` or `nice-to-have`), `title`, `summary`, `items` (a list of item ids), `originalTickets` (a list of ticket numbers) and `proposal` (a path relative to the work folder, as `proposals/F1-C1.md`).
