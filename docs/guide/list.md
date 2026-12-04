# Starting a run from the list

[`looprail list`](../reference/cli/list.md) at a terminal opens the looprails of the project and of your home as a table, and starts a run from it. Piped, or with `--json`, it prints the list as before.

- Each row shows a looprail's name, scope, its inputs and how many are required, its steps as one letter per kind, and its status: `ready`, `not valid`, `name clash` or `running`.
- Space opens a row in place, with the description, each input with its schema and each step. `/` filters, `f` cycles the scope, `s` the sort, `e` opens the file in `$VISUAL` or `$EDITOR`, and `r` reads the files again.
- A file that does not load shows its errors, and cannot start. A name that clashes starts by the file's path, so `run` cannot pick the other file.
- Enter opens the run form inside the row: one field per input, checked against its schema as the confirmation checks it, then the run mode, `unattended` and the overrides. Under it is the exact `looprail run` command it starts, which changes as you edit.
- The modes are attach TUI (`--tui --yes`), web (`--web --yes`) and detach (`--detach`). The form is the confirmation, so the run does not ask again. A detached run goes on in the background, and the table comes back with its run id.
- Ctrl-S starts from any field, and the first field in error gets the keys instead.

**Overrides.** Enter on the `overrides` row, or Ctrl-O from any field, opens what one run may change, in tabs. Each change adds a flag to the command. The file is never written, and nothing is kept for the next run.

| Tab | What it changes | Flag |
| --- | --------------- | ---- |
| Agents | Each named agent: Failover or Pin model, as the confirmation offers them. An agent with one model is shown, and cannot change. | `--set @<agent> llm=<index>` |
| Decision models | Each `[decision-models.<name>]`: Failover or Pin model, the same way. | `--set @<name> llm=<index>` |
| Limits | The caps on this run per key, and the kind limits, which every run in your home shares. | `--limit <key>=N`, `--kind-limit <kind>=N` |
| Steps | `idle_limit` for every agent step, `*`, or one, and `env.NAME=value`, one variable per row. | `--set <step> idle_limit=<limit>`, `--set <step> env.NAME=value` |
| Notify | The desktop notifications of this run: events, or none. | `--notify <events>`, `--no-notify` |
| Run | Update an older file without asking, and the run folder. | `--migrate`, `--dir <path>` |

- The Agents tab also shows `LOOPRAIL_MODELS` and `LOOPRAIL_MCP_SERVERS` from your environment, which cannot change here.
- A value is checked as `run` checks its flag: a cap is a whole number of at least 1, an idle limit a duration or `unlimited`, and `PATH`, `PWD` and `LOOPRAIL_*` are refused. One that fails stays in its editor with the reason.
- An env variable whose name holds `TOKEN`, `KEY`, `SECRET` or `PASSWORD` is a secret. It goes to `run` through `--set-file` on a pipe, shown as `--set-file /dev/fd/<pipe>`, and its value is never in the arguments or on the screen.
- An edited row is marked `edited`, and each tab counts its edits. `d` resets a row, `X` resets them all, and Esc goes back to the form.
