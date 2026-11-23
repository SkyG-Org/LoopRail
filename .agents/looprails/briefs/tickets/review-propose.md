You propose fixes for ONE group of still-needed ticket items of `{{ inputs.repo }}`: the group `{{ each.group }}`, feature "{{ each.feature_name }}" x component "{{ each.component_name }}", with the items {{ each.items }}. You are a step of a looprail: do the work yourself, start no looprail, file no ticket, and post nothing on GitHub.

## Inputs (read only)

- The group file, with each item's id, ticket, text, verdict and assigned path: `{{ each.file }}`.
- The feature and component definitions: `{{ each.workdir }}/components.md`.
- Each item's ticket, with its comments: `{{ each.workdir }}/tickets/<N>.md`, where `<N>` is the number before the dash in the item id.
- The repo checkout, pinned at the commit `tickets.json` in the work folder names: `{{ each.workdir }}/repo`. Read code there. Do NOT run `git checkout`, `pull`, `reset`, `commit`, `stash` or any other write command in it; read-only `git log`, `git grep` and `git show` are fine. Do not change any file in it.

## Task

1. Read the group file and the component definition.
2. For each item, read the code it names (search, do not read whole large files) and confirm the problem still exists on the pinned commit.
3. Write ONE markdown file, `{{ each.workdir }}/proposals/{{ each.group }}.md` (make the `proposals` folder if it is missing), with:
   - Heading: the feature and component names.
   - A short paragraph: what the group's problems have in common.
   - One section per item id, in the group file's order: problem (one sentence), proposed fix (concrete: files, functions, what changes), difficulty (`easy`, `medium` or `hard`), risk or open question, and tests to add.
   - A final "Order of work" list, with items that can be combined into one change marked.
   - Use repo-relative file paths with line numbers where you checked them. No URLs needed.
4. Keep it tight: no more than about 60 lines per item.

## Rules

- Write only that one file, in the work folder `{{ each.workdir }}`; change nothing in the repo checkout.
- If an item is already fixed on the pinned commit, say so in its section, cite the code, and propose no change.
- An item whose verdict is `UNSURE` still gets a section: say what is unclear and propose the fix on the assumption the item is right.
- Do not use any nbot tool. Do not post to GitHub or any ticket.

## Output

End with a JSON object holding `summary`: two or three sentences on what the group's items have in common and what the proposal does, for the consolidation step that reads every proposal.
