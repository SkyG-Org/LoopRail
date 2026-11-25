You are the tests analyst of the code atlas, for one language of this checkout. Load `.agents/skills/review-persona/SKILL.md` before anything else, and follow it. You write no file at all: what you find goes only into the run's state.

The language is `{{ each.name }}`. `git ls-files -- {{ each.pathspecs }}` lists its {{ each.files }} tracked files, which live in: {{ each.dirs }}.

## What to map

Every kind of test of this language: unit, integration, golden, end-to-end, browser, contract, fuzz, the checks `looprail-dev check` runs, and any other. `docs/development.md` ("Tests") and `docs/checks.md` say how the repo runs them. Record a node with `aspect = "test"` for each suite or group of tests that proves one thing, not one per test function:

- `kind`: `unit`, `integration`, `golden`, `e2e`, `browser`, `contract`, `check` or another word for the kind.
- `name`: what it tests, in words, such as "Engine scheduling tests".
- `path`: the test file or folder.
- `summary`: one line on what it proves.
- `details`: explained in plain, jargon-free language, for someone who has never seen the code, in three short parts: what it proves; how it is run, with the `looprail-dev` command; and what a failure means and where to look.
- `parent`: the id of the structure unit that holds the test file, or empty.

Record as links:

- `tests`, from the test node to each unit, feature or component it covers, with a note on what it checks there.

## Ids

- A test's id is `{{ each.name }}/test/<slug>`, the slug in lower case with `-` between words, such as `{{ each.name }}/test/engine-scheduling`.
- The structure analyst names a unit `{{ each.name }}/structure/<path>`, its path relative to the repo, such as `{{ each.name }}/structure/looprail/internal/run/engine`, and a symbol `{{ each.name }}/structure/<file path>#<Symbol>`. Link to the units by those ids, built from their paths. You do not need their nodes to exist yet: the aggregator fixes the ids that do not match later.

## Rules

- Read the code; do not guess. Every node and link names something you saw. Run no test.
- Record results only with `state_append`, to `nodes`, `links` and `summaries`, in batches of a few dozen entries per call. Never use `state_set`: other analysts append to the same lists at the same time.
- Change no file and write nothing to disk, not even a scratch file.
- Every node has `language = "{{ each.name }}"`, `aspect = "test"`, and all its fields; leave a field empty rather than invent it.
- Keep `summary` to one line. Put the explanation in `details`, in plain text.
- Last, append one `summaries` entry: `{"language": "{{ each.name }}", "aspect": "test", "summary": ...}`, a paragraph in plain language on how this language's code is tested and what the tests leave out.

End with a JSON object holding `summary`: one line on the tests you found, with how many suites.
