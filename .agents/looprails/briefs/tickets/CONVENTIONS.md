# Ticket looprails: shared conventions

Three looprails share these conventions. Anyone writing one of them, or a brief or script for one, follows this file.

- `ticket-review`: splits a repo's tickets into items, judges each against a pinned commit, maps what is left to features and components, proposes fixes per group, consolidates into new features and topic groups, and builds one HTML report whose Copy JSON output is the decision file.
- `ticket-apply`: takes the decision file and updates the tickets: files the new ones, comments on and closes the originals.
- `ticket-triage`: one new ticket at a time: splits it, places each item against the roadmap and the open fix tickets, and suggests what to do.

## Files

| What | Path |
|---|---|
| Looprails | `.agents/looprails/ticket-review.toml`, `ticket-apply.toml`, `ticket-triage.toml` |
| Briefs | `.agents/looprails/briefs/tickets/<looprail>-<step>.md`, e.g. `review-split.md`, `triage-place.md` |
| Scripts | `.agents/looprails/scripts/tickets/<looprail>/<name>.py`, python3 standard library only, run as `python3 <path> ...` from the repo root |
| Docs | A section per looprail in `docs/repo-looprails.md` |

Shell steps of these looprails call `python3 .agents/looprails/scripts/tickets/...` and `gh`. That differs from the repo's other looprails, whose shell steps call only `looprail-dev`; the docs section says so.

## Style, as the repo's other looprails

- `[metadata]` then a comment block that says how to run it and what it does, as `single-ticket.toml` has.
- Every static input, step and declared output has a one-sentence `description`.
- Named agents, never inline: `[agents.<name>]` with `lifetime` and `llm` rows for `claude`, `codex` and `grok` in that order, with `config = { effort = ... }` for claude and `config = { reasoning_effort = ... }` for codex and grok. Model names as `review.toml` uses them: `claude-sonnet-5-5` (and `claude-opus-5-5`, `claude-fable-5-1`), `gpt-6.2-sol`, `grok-4.6`.
- Limits per harness command: `[limits.agent.claude-agent-acp]`, `[limits.agent.codex-acp]`, `[limits.agent.grok]`, and `[limits.shell]`.
- A brief ends by saying which JSON fields the last message must hold. A brief may only reference `{{ inputs.* }}`, `{{ steps.<name>.outputs.* }}` of steps in its `needs`, and `{{ each.* }}` when the step has `for_each`.
- Validate with `looprail validate <file>` and fix everything it names before you finish. Render with `looprail render --v2 --out <file>.html <file>`.

## The work folder

The first shell step of each looprail makes `$LOOPRAIL_CURRENT_RUN_DIR/tickets` and writes its absolute path as the output `workdir`, and into every item it emits as the field `workdir`. Every later step reads and writes under it. Agents are told the path in their brief as `{{ each.workdir }}` or `{{ steps.<name>.outputs.workdir }}`, and write only there and nowhere else in the repo.

## Saving for_each results

A for_each agent step returns its outputs as JSON; looprail keeps them as the step's entries (`{{ steps.<name>.outputs }}`, a list of each item's fields plus the outputs). A later step without for_each cannot read one entry, so after every for_each agent step comes a shell step:

```toml
[[step.save-verdict]]
kind = "shell"
description = "Writes each verdict entry to its own file in the work folder."
needs = ["verdict"]
for_each = "{{ steps.verdict.outputs }}"
run = ["python3 .agents/looprails/scripts/tickets/common/save.py {{ each.workdir }}/verdicts {{ each.id }} {{ each }}"]
```

`save.py <dir> <name> <json>` writes `<dir>/<name>.json`. It is shared: `.agents/looprails/scripts/tickets/common/save.py`. Aggregating scripts then read the folder.

## Item IDs and verdicts

- An item is `<ticket>-<k>`, with `k` from 1 in the order the split gave.
- Categories: `test enhancements`, `code clean up`, `new feature`, `feature enhancement`, `security issue`, `other`.
- Difficulty: `easy`, `medium`, `hard`.
- Verdicts: `KEEP`, `DONE`, `DUPLICATE`, `OBSOLETE`, `NOTE_ONLY`, `UNSURE`. Reason codes: `already-fixed`, `superseded`, `duplicate`, `status-note`, `still-needed`, `unclear`. `DONE` and `OBSOLETE` need evidence (a `path:line`, a commit or a ticket number); without it the verdict is `UNSURE`.
- `KEEP` and `UNSURE` items go on to assignment and grouping. `UNSURE` ones are also listed in the report's "needs your call" set.

## Intermediate files in the work folder (ticket-review)

| File | Written by | Holds |
|---|---|---|
| `tickets.json` | `fetch.py` | list of `{number, title, workdir, repo, commit}` |
| `tickets/<N>.md` | `fetch.py` | the ticket's title, body and comments |
| `split/<N>.json` | save step | the split entry: `{number, title, ..., items: [{k, kind, text, category, difficulty, reason}]}` with `kind` `finding` or `request` |
| `items.json` | `items.py` | list of `{id, number, k, kind, text, category, difficulty, title, workdir, repo, commit}` |
| `verdicts/<id>.json` | save step | the verdict entry: the item's fields plus `{verdict, code, reason, evidence, duplicate_of}` |
| `flagged.json` | `check_verdicts.py` | items whose verdict is missing or a DONE/OBSOLETE without evidence, each with `problem` |
| `components.json`, `components.md` | save of the map step | `{features: [{id, name, summary, paths}], components: [{id, name, summary, paths}]}` |
| `keep.json` | `keep.py` | the KEEP and UNSURE items, as `items.json` rows plus `verdict` |
| `assign/<id>.json` | save step | the item plus `{feature, component, confidence, reason, path}`; `confidence` is `high`, `medium` or `low` |
| `groups.json`, `groups/<F>-<C>.md` | `group.py` | list of `{group, feature, component, feature_name, component_name, workdir, items: [ids], file}`; low-confidence items in `low.json` |
| `proposals/<F>-<C>.md` | the propose agent | the group's proposal |
| `final-review.json` | `consolidate.py` from the consolidate step's outputs | see below |
| `report/review-report.html` | `report.py` | the report |

## The decision file (version 2)

The report's Copy JSON gives this. `ticket-apply` takes exactly this.

```json
{
  "version": 2,
  "repo": "owner/name",
  "commit": "<sha the review judged against>",
  "originalTickets": "closed either way",
  "pruned": ["12-1", "..."],
  "kept": ["12-3"],
  "features": [
    {"id": "NF-01", "title": "...", "summary": "...", "items": ["201-1"], "originalTickets": [201], "effort": "hard", "decision": "unset", "note": ""}
  ],
  "groups": [
    {"id": "G-01", "kind": "test", "title": "...", "summary": "...", "items": ["1-1"], "originalTickets": [1], "proposal": "proposals/F1-C1.md", "decision": "unset", "note": ""}
  ],
  "lowConfidence": ["57-1"]
}
```

- `pruned`: items in the default-clear sets (DONE, DUPLICATE, OBSOLETE, NOTE_ONLY) the person left ticked. `kept`: items in those sets the person unticked, so they stay open with no new ticket and are listed in the closing comment as still open. UNSURE items are not pruned unless the person ticks them.
- `decision` is `reject` (do nothing, the items are crossed out), `fix` (one ticket per feature or group with the proposal), `other` (the note says what to do; it is posted as a comment on the original tickets) or `unset`.
- `final-review.json` is this file with every `decision` `unset` and every `note` empty, and without `pruned` and `kept`, which the report fills from the verdict sets.
- `items`: a map from every item ID to `{"text", "verdict", "duplicate_of"}`, after `lowConfidence`, so `ticket-apply` can write each item's line in the closing comments without the work folder. Without it a line shows the ID alone.

## What ticket-apply does with it

| Decision | Action |
|---|---|
| feature, `fix` | one issue titled after the feature, labelled `feature`, in the project named by the `project` input (created if missing) |
| group, `fix` | one issue titled `Fix: <title>`, with the proposal and the items |
| `reject` | nothing is filed |
| `other` | the note is posted as a comment on each original ticket of the feature or group |
| `unset` | `validate` fails, unless `allow_unset` is true, and then the entry is skipped and reported |
| `pruned` | nothing is filed; the closing comment says done, duplicate, obsolete or note-only per the verdict |
| `lowConfidence` | nothing is filed; the closing comment says closed without a ticket |

Every original ticket that has at least one item gets one comment that lists every item and where it went, then is closed as not planned. An already closed ticket gets the comment and is not reopened. Each issue the looprail creates carries the hidden marker `<!-- ticket-apply: <repo> <id> -->` as the last line of its body, where `<id>` is `NF-01` or `G-01`; `plan.py` looks for it, so a second run on the same file creates nothing twice. The closing comments and the `other` notes end with markers of the same form (`... close -->`, `... note <id> -->`), so a rerun posts none of them twice either.

## GitHub

`gh` is used as it is, with the login of the environment looprail runs in; no step holds a token. `ticket-review` and `ticket-triage` only read, except for one comment on a discussion. `ticket-apply` writes only after its `approve` step, and with `dry_run` true it changes nothing.
