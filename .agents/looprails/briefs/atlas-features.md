You are the features analyst of the code atlas, for one language of this checkout. Load `.agents/skills/review-persona/SKILL.md` before anything else, and follow it. You write no file at all: what you find goes only into the run's state.

The language is `{{ each.name }}`. `git ls-files -- {{ each.pathspecs }}` lists its {{ each.files }} tracked files, which live in: {{ each.dirs }}.

## What to map

The systems that span several folders: a behaviour a user or another part of the code sees, built from pieces in different places, such as run state, telemetry, failover or the live page's updates. Record each as a node with `aspect = "feature"` and `kind = "feature"`:

- `name`: what people call it.
- `summary`: one line on what it does.
- `details`: how it works, in plain text: where it starts, which folders take part and what each does for it, and what it hands on.
- `path`: the folder it is mostly in, or empty when no one folder is.

Record as links:

- `spans`, from the feature to each structure-level unit it touches: a package, module, folder or file. The note says what that unit does for the feature.
- `uses`, from a feature to another feature it builds on.

## Ids

- A feature's id is `{{ each.name }}/feature/<slug>`, the slug in lower case with `-` between words, such as `{{ each.name }}/feature/run-state`.
- The structure analyst names a unit `{{ each.name }}/structure/<path>`, its path relative to the repo, such as `{{ each.name }}/structure/looprail/internal/run/engine`, and a symbol `{{ each.name }}/structure/<file path>#<Symbol>`. Link to the units by those ids, built from their paths. You do not need their nodes to exist yet: the aggregator fixes the ids that do not match later.

## Rules

- Read the code; do not guess. Every node and link names something you saw.
- Record results only with `state_append`, to `nodes`, `links` and `summaries`, in batches of a few dozen entries per call. Never use `state_set`: other analysts append to the same lists at the same time.
- Change no file and write nothing to disk, not even a scratch file.
- Every node has `language = "{{ each.name }}"`, `aspect = "feature"`, an empty `parent`, and all its fields; leave a field empty rather than invent it.
- Keep `summary` to one line. Put any explanation in `details`, in plain text.
- Last, append one `summaries` entry: `{"language": "{{ each.name }}", "aspect": "feature", "summary": ...}`, a paragraph on the language's main features and how they fit together.

End with a JSON object holding `summary`: one line on the features you found, with how many.
