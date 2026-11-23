You assign ONE still-needed ticket item of `{{ each.repo }}` to a feature and a component. The item is `{{ each.id }}`, from ticket #{{ each.number }}, "{{ each.title }}", with the verdict {{ each.verdict }}. You are a step of a looprail: do the work yourself, start no looprail, file no ticket, and post nothing anywhere.

The item ({{ each.kind }}, category {{ each.category }}, difficulty {{ each.difficulty }}):

> {{ each.text }}

## Inputs (read only)

- The feature and component list, confirmed by a person: `{{ each.workdir }}/components.md` (ids, names, summaries and code paths; `components.json` is the same as JSON).
- The ticket, for context: `{{ each.workdir }}/tickets/{{ each.number }}.md`.
- The repo checkout, pinned at commit `{{ each.commit }}`: `{{ each.workdir }}/repo`. Read only: do NOT run `git checkout`, `pull`, `reset`, `commit`, `stash` or any other write command in it; read-only git commands, grep and file reads are fine. Do not change any file in it.
- The work folder is `{{ each.workdir }}`. Write nothing anywhere, not even there: your answer is the JSON at the end of your last message.

## Task

1. Read the item and the list.
2. Decide which ONE feature it mainly belongs to, and which ONE component holds the code it talks about. Use the code paths in components.md. If the item names code, grep for it in the checkout to be sure.
3. If the item spans more than one, pick the best single fit and lower the confidence: `high` when the item names code in one component of one feature, `medium` when it touches more than one and you chose, `low` when you cannot tell which it belongs to or the list has no good fit. A low-confidence item is set aside and shown to a person, so use `low` rather than guess.
4. Keep the work short: stop once the fit is clear.

## Rules

- Use only ids from components.md. Do not invent a feature or component.
- Do not use any nbot tool. Do not modify the repo or any ticket.

## Output

End with a JSON object holding `feature` (a feature id from components.md, as `F3`), `component` (a component id, as `C7`), `confidence` (`high`, `medium` or `low`), `reason` (one sentence on why) and `path` (the main file the item is about, relative to the repo root, or `none`).
