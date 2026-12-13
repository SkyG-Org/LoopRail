# Running a looprail

This page covers a run as you see it: the ways to start one and what each shows. How to answer it, and what you can change for one run, are in [Run control](run-control.md). Each command's arguments and exit codes are in [Command line](../../docs/reference/cli/README.md), and what a run leaves on disk is in [The run folder](run-folder.md).

## Ways to run one

A run is a background process, the [runner](glossary.md#runner), in a session of its own. What you see is a front end attached to it: the runner appends its events to the run folder's `events.jsonl` and takes replies from `replies.jsonl`, and a front end reads the one and writes the other. Every mode runs the same [looprail](glossary.md#looprail) file through the same runner, and only the front end differs, and so who answers its questions.

<img src="../../assets/diagrams/runs.svg" alt="One looprail file goes to the runner, which runs it in a terminal with looprail run, in a browser with looprail run --web, for a program in JSON lines with looprail run --std, or for an agent through MCP tools with looprail mcp.">

[Pick how to run it](../docs/#modes) gives each mode's flag, who answers its questions and what it is for. In the browser, `--web` serves the [Simple page](glossary.md#simple-page), to see what the run does at a glance, and the [Expert page](glossary.md#expert-page), with the Line, as [The Simple and Expert pages](#the-simple-and-expert-pages) says. An agent through the [MCP](glossary.md#mcp) tools can also cancel and [resume](glossary.md#resume) runs, and `--detach` is in [leaving a run](#leaving-a-run).

- `run` starts a runner and attaches to it. `looprail runs status <run-id>`, `runs status --watch` and `runs status --web` attach to one that exists, however it started. [Watching a run](run-folder.md#watching-a-run) says which front end each is, and [Old names](configuration.md#old-names) what these commands were called before.
- Any number of front ends attach to one run. Each shows the same run, and a question one answers closes on the others.
- With an [operator](glossary.md#operator), every mode shows its latest [status update](glossary.md#status-update), estimate and confidence. It shows in the terminal UI's run bar and Operator view, on `--web` the header's Ask Operator control and the Ask Operator view it opens on both pages, `looprail runs status` and `runs status --watch`, the `operator` events of `--std`, and `get_looprail_status`. [Where each run mode shows it](operator.md#where-each-run-mode-shows-it) says how.
- With `--std`, events are JSON lines on stdout and replies are JSON lines on stdin. The [protocol reference](../../docs/reference/protocol/README.md) lists them, and the stream is the run's `events.jsonl`, byte for byte. `looprail spec --std` prints the JSON Schema of every line, to generate a client's types from.
- With `looprail mcp`, the agent calls the [MCP tools](../../docs/reference/mcp/README.md). A run it started stops on its own soon after the server dies.
- At a terminal, `looprail list` shows the project's and your home's looprails as a table and starts a run from a row's run form. See [Starting a run from the list](list.md).
- To find errors before a run, use [`validate`](../../docs/reference/cli/validate.md) or [`doctor`](../../docs/reference/cli/doctor.md). No step runs.
- With none of `--web`, `--tui`, `--std` and `--detach`, at a terminal, `run` asks `Follow the run how [1-3, Enter for web]?` before it starts the runner. `1` or Enter alone runs it as `--web` does, `2` as `--tui` and `3` as `--detach`. Anything else, the end of stdin or Ctrl-C is exit 2, and no runner starts.
- A call passes at most one mode flag. The choice is not remembered, so a script at a terminal passes one, such as `--tui`.
- It asks once, after the pick of a looprail when a name matches two, after the offer to [update an older file](#updating-an-older-file), and before the [Nix shell](nix-shell.md). `run --continue`, `run --fresh` and `runs resume` ask too, and `runs resume` passes its mode flag to `run`.
- It asks nothing when `CI` is set or the looprail comes from stdin. With `CI` set at a terminal, `run` opens the terminal UI. A looprail on stdin is exit 2 with no mode flag, since the terminal UI needs a file: pass `--std`, as in `cat x.toml | looprail run --std`.
- It asks nothing either when stdin or stdout is not a terminal, such as a pipe or `/dev/null`. Then `run` with no mode flag exits 2 and says to pass `--std`.

## Updating an older file

A looprail of an older spec major does not load. When the file you run, or a file its `looprail` steps run at any depth, declares one, or is of the current major and loads only once moved, `run` offers to update them all, by the automatic steps of each [migrator](glossary.md#migrator). It offers before the [confirmation](#confirming-a-new-run) and before any step, and [`looprail migrate`](../../docs/reference/cli/migrate.md) makes the same update with no run.

A file of the current major that does not load gets the same offer when moving it by the migration guides makes it load. A file moves by the guides up to the current spec, and ends at the last guide's version, which may be below the current spec: a 1.0.0 file whose decision model names `jev`, which 1.1.0 renamed `typesafe`, loads once moved to 1.1.0, its last guide. `looprail migrate` moves any file of an older spec, of either major.

- The offer lists each file with the step that runs it, its counts of automatic steps and steps by hand, and what git knows of it.
- After those files, it names each file the run loads that still will not load once updated, with why: one above the spec, one that could not be read or planned, and one that is rewritten and still fails to load. In the `migrate` event they are its `warnings`, apart from its `files`. A run that does not offer names them on stderr too.
- Its choices are **update the files and start the run** (`u`), **show the diff** (`d`) and **cancel** (`c`). Cancel writes nothing and ends the run, exit 130.
- With a [fix](glossary.md#fix) left by hand, the first choice is **update what is automatic and stop**: it writes the automatic steps, and the run does not start, exit 2. Each place left by hand is named with its file, line, field and the guide's step; change each, then run the looprail again.
- Each file is written whole or not at all. Undo a file git tracks with git, such as `git restore <file>`. Any other first gets a copy beside it, `<file>.<version>.bak`, which stderr names.
- In [`looprail migrate --json`](../../docs/reference/cli/migrate.md), a file's `run_by` holds the `file` and `step` that run it, and each of its `changes` and `by_hand` holds `fix`, `key`, `line` and `note`.

| How the run starts | The offer |
| ------------------ | --------- |
| `--web`, `--tui`, with stdin a terminal | In the front end: a modal on the page, the box of the terminal UI. |
| No mode flag, at a terminal | As text, before the mode prompt. With `CI` set, the text offer is skipped, as the mode prompt is, and the run goes on to the terminal UI, which offers in its box as `--tui` does. `--web`, `--tui` and `--std --offer-migrate` ask for the offer, so `CI` does not stop it. |
| `--std` with [`--offer-migrate`](../../docs/reference/cli/run.md#flags) | As a [`migrate` event](../../docs/reference/protocol/events/migrate.md), before any step and any `inputs` event, for the program driving the run to show a person. The run waits for the [`migrate` reply](../../docs/reference/protocol/replies/migrate.md). A looprail on stdin gets none, exit 2. |
| [`--migrate`](../../docs/reference/cli/run.md#flags) | Never asked: the files are updated in any mode, and the run starts. With a step left by hand nothing is written, exit 2, and `--web` opens no page. |
| `--std` without `--offer-migrate`, `--detach`, `--yes`, [`--unattended`](run-control.md#running-unattended), no terminal, a run of an MCP server | Never, and nothing is written: the run fails, exit 2, naming the files, their counts and `looprail migrate --write <file>`. A looprail on stdin is never rewritten either. |
| `--continue`, `runs resume` | Never: a run does not continue across a major, so the error names `looprail run --fresh`. |

- On `--std`, the reply `{"migrate": {"update": true}}` writes the files, and the same run goes on. With a step left by hand it writes the automatic steps and ends, exit 2, naming each place.
- `{"migrate": {"update": false}}` changes nothing and ends the run, exit 130.

### With no run

`validate`, `doctor` and `render` load a file without running it. They offer to update it when it, or a file it runs, is of an older spec major, or of the current major and loads only once moved by the guides toward the current spec, ending at the last guide's version, which may be below it. The offer needs stdin and stdout to be terminals, and no flag that prints for a program. It shows each file with its counts, then `[u] update the files   [d] show the diff   [c] cancel`.

- `u` writes the files as `migrate --write` does, and the command goes on with them. `d` prints the diff and asks again. `c`, the end of stdin or Ctrl-C changes nothing, and the command ends as it did before, exit 2.
- With a step left by hand, the offer lists each place, and `u` is `update what is automatic and stop`: it writes the automatic steps, and the command ends, exit 2.
- This text offer, and the one of `run` with no mode flag, also names each file it leaves as it is: one above the spec, or one that could not be read or planned, with why. It lists what still fails to load in a file once it is updated. With no terminal, the files it leaves are named before the line naming `looprail migrate`.
- The offer says when a file git tracks has changes not yet committed, and names a file that cannot be written. On a folder, `render` makes one offer for the files that do not load.
- With no terminal, the command asks nothing and writes nothing, and in text adds a line that names `looprail migrate <file>`. A file is never rewritten without a `u`, `--write` or `run --migrate`.

## Confirming a new run

A new run in the terminal UI or on the page, unless it is [unattended](run-control.md#running-unattended), shows what it is about to start with, and waits. Nothing runs, and no agent is started, until you confirm: no step, no gate, no check of a harness.

- A looprail of an older spec major, or one it runs, or a same-major file that loads only once moved, first gets [the offer to update](#updating-an-older-file). The run waits for its answer before this confirmation, and nothing runs before either.
- It shows every static input with the value the run would take and where it comes from: `given` on the command line, its `default`, or `required` when nothing gave it. It also shows the models of each named agent, and the limits.
- It is the same on the page and in the terminal UI. It asks for a required input that nothing gave, so a run it shows never asks for its inputs after.
- A run with no confirmation that still needs a [static input](glossary.md#static-input), missing or not valid, asks for its inputs. On the page that is the same modal with only its Inputs section, titled "The run needs its inputs", and the page has no other inputs form. In the terminal UI it is the inputs form.
- Cancel, beside Start in both, ends the run before any step, with exit 130 and the end `cancelled`, as an inputs reply with `"cancel": true` does on `--std`. MCP's `provide_looprail_input` cancels the confirmation with `confirm` `{"start": false}`, and the offer to update with `action` `cancel`. It has no cancel for the inputs request, since `cancel_looprail` already ends a run that waits for its inputs.
- **Inputs.** The confirmation and the inputs request pick each field's control from the input's [schema](../../docs/LRPS/types.md), and show its `description` as one line under it. A menu serves an `enum` or a `boolean`, a text area a `string`, JSON an `array` or an `object`, and a line anything else, with the keyboard a number takes on the page.
- In the terminal UI a string is a text area. On the page it is a line unless its value already has a line break, and only an array or an object is always a text area. A boolean written as text is `true` or `false`.
- A value that does not fit its schema is refused beside its field. The page itself refuses only an empty text of a required input, which holds Start. The server checks the rest of the text as the terminal's confirmation checks it, and answers beside the field before the run starts.
- **Models.** An agent with more than one `llm` row has a menu with exactly two choices. **Failover** uses its models in the order the file gives. **Pin model** shows a menu of that agent's configured models, by name, and uses only the one you pick, with no failover, as `--set @<agent> llm=<index>` does.
- An agent with one model is shown, and cannot be changed. There is no way to type a model, replace one or change a row's options here.
- A model the harness then refuses ends the run with an error that names the step, and no other model is offered in its place. Change it in the looprail, or with `--set` on the command line.
- **Limits.** The caps on this run, per key, such as `shell` or `agent.claude-agent-acp`, each with where it comes from: the looprail, a looprail it runs, or `--limit`. Under them are the kind limits that cap steps of a kind across every run in your home, with `built in` or `--kind-limit` as their source.
- A key with no cap can be given one, and a cap must be a whole number of at least 1. A change here is as `--limit` and `--kind-limit` set it.
- An edited field is marked `edited` and resets on its own, and a section resets as a whole. In the terminal UI, what is wrong blocks Start, and the keys go to the first field in error. The run checks the choice again, and says what it finds wrong beside the field too.
- With nothing changed, one click on Start the run, or Enter, starts the run. Cancel ends it before any step, with exit 130 and the end `cancelled`.
- On the page, each of Inputs, Models and Limits is a summary with Change, which opens its editors in place. Copy as command line shows the `looprail run` command with the confirmed choices, and copies it.
- That command holds each input as the run reads its text, and the `--limit`, `--kind-limit` and `--set @<agent> llm=<index>` that differ from the file. It holds none of the `--set` or `--set-file` the command line gave, which may hold a secret. The run folder's `state.json` keeps the `--set @<agent>` sets alone, as given, for `runs ask` and `runs reflect`, so a secret in a `command=` or `config.*` value is stored there; [the run folder](run-folder.md#what-a-run-folder-holds) says what it holds.
- For a looprail read from stdin, the command names it `path/to/looprail.toml`: put the file's path there. The note that Copy gives is not kept: it is gone once the modal closes and opens again.
- In the terminal UI, the summary lists the three sections, Start the run and Cancel, with the keys on Start. ↑ and ↓ move, Enter on a section opens its editor, `i`, `m` and `l` open Inputs, Models and Limits, and Esc goes back.
- In an editor, Enter and ↓ go to the next field, ←/→ pick, Ctrl-R resets the field, and Reset and Done are at its foot. It fits 80 columns by 24 lines and marks every edit and error in words, so it reads with `NO_COLOR` set.
- `--yes` skips the confirmation: `run --web --yes` and `run --tui --yes` start at once, as before, for a script. It never answers the offer to [update an older file](#updating-an-older-file): on a looprail that gets the offer the run starts nothing and fails, exit 2, naming `looprail migrate --write`. [`--migrate`](../../docs/reference/cli/run.md#flags) updates the files unasked.
- None shows for a run that continues from a checkpoint (`--continue`, `runs resume`), `--std`, `--detach`, an unattended run ([`--unattended`](run-control.md#running-unattended), which needs no `--yes`) or the runs of an MCP server. `--std` sends no `confirm` event, and a program that wants one never sees it.
- A run started from [`looprail list`](list.md) at a terminal shows none either: the list's run form is its confirmation, with the inputs checked the same way and the models and limits among its overrides, and it passes `--yes`.

## In a terminal

`run --tui` starts the runner and attaches the terminal UI to it, and so does `run` with no mode flag where it asks for none, as [Ways to run one](#ways-to-run-one) says. It needs a terminal on stdin and stdout, and a looprail file, and exits 2 otherwise. `looprail runs status <run-id>` at a terminal opens the same UI on a run that exists, such as one `run --std`, `run --detach` or `looprail mcp` started.

The checks that come before the run stay in `run` itself, as with `--std`: the pick of a looprail when a name matches two, the [telemetry](../../docs/reference/telemetry.md) notice, the [update notice](install.md#keep-it-current), the [install notice](install.md#keep-it-current), and the refusal away from a terminal. The header shows "update available" beside the version when a newer release is out.

- What the run waits for opens in a box above the footer, and takes the keys by itself. Its border is bright while it has the keys. The tab line counts what waits, as `● 2 need you`, and Ctrl-N shows the next.
- The box holds the offer to [update an older file](#updating-an-older-file), then the [confirmation](#confirming-a-new-run) of a new run. It also holds the form of each [static input](glossary.md#static-input) that is missing or wrong, a step's question, a failed step's question, and whether to continue from a [checkpoint](glossary.md#checkpoint).
- The offer, the confirmation, the inputs form, the checkpoint question and whether to proceed from a checkpoint that no longer matches come one at a time, before the first step. In every front end, the next one replaces the one you answered, and the questions open beside it stay.
- An answer counts only for the question it was given to, so a late or repeated answer to the checkpoint question never proceeds. Over MCP the mismatch is the request `proceed`, which `provide_looprail_input` answers only when its `id` names it. Over `--std` a `continue` reply answers the question its `question` names, and one that names none answers whichever is open, so only a reply that names `checkpoint` is sure never to proceed.
- The offer is a screen of its own with `u`, `d` and `c`. Its `d` shows each file's diff, `<` and `>` move between files, and Esc goes back to the offer.
- The inputs form never asks for a [derived input](glossary.md#derived-input), which looprail works out from the static ones. The checkpoint question shows when the run folder holds one and you passed neither `--continue` nor `--fresh`.
- For 800 ms after the box opens by itself it drops every key but `q` and Ctrl-C, so a key meant for the screen never answers it. It never takes the keys while you type on a line of a view or have `?` or Ctrl-P open: it takes them once you are done.
- Esc answers later: the box shrinks to one dim line and the keys go back to the screen. `a` or Enter brings it back. While it waits dim, `o` opens what is selected in a view, as Enter does when nothing waits.
- A revised request, such as a failure the operator has answered, keeps the choice you moved to and the line you are typing.
- Enter confirms, everywhere. In the form, Enter goes to the next field, and from the last to the buttons, where Enter on Start the run now? sends the form. Enter on Cancel, beside it, declines the inputs event instead. The run ends before any step, with exit 130 and the end `cancelled`, as the confirm's Cancel does.
- Tab or ↓ and Shift-Tab or ↑ also move between the fields and the buttons. Alt-Enter or Ctrl-J adds a line to a string, an array or an object field, the array and the object entered as JSON. Pasted text keeps its lines.
- A menu field, an `enum` (or a `const`) or a `boolean`, is picked with ← and →. A value that does not convert, or one the run refuses, keeps the form, with the error under its field and the keys on the first such field.
- Every other answer is a list of choices: ↑ and ↓ move, Enter confirms, and a number picks. A question lists its choices, then Type another answer…, which opens a line that Enter sends and Esc leaves.
- A checkpoint offers Continue from the checkpoint or Start over, and one that does not match Proceed or Stop. A failure lists [its choices](run-control.md#answering-a-failure). The kill confirm and the leave prompt of `run` are the same list, with the choice that changes nothing selected first.
- An [agent question](agent-questions.md), and a `human` step's [typed question](glossary.md#typed-question) (`input`), shows its kind's control, with its default filled in. A confirm takes `y` or `n`, and a choice shows numbered options, a number or Enter sending one. In a multi_choice, a number or Space ticks one, and Enter sends them. Options show under their `group` headings, those with no group first, numbered across the groups, the `selected` ones picked. ↑ and ↓, Home and End reach every option, a number the first nine, and the box keeps the option you are on in view.
- A form shows its fields as the inputs form does, with the button Send the answer, and a text box is sent with Enter. Its files are listed with their label and size. A kind the screen does not know, one a newer looprail asks, takes the text box of a text question, with the default filled in.
- On an agent question, Ctrl-G lets the agent decide, and Ctrl-O answers with the operator's proposed answer, shown with its evidence. Ctrl-L takes the path of a file to send with the answer, stored in the run folder under `questions/<id>/`. A `human` step's question has none of the three: it takes its value alone, and Ctrl-C asks whether the run keeps going, as [leaving a run](#leaving-a-run) says.
- A field that is wrong keeps the form, and what the run refuses shows in the box, which still waits. A refusal that names a form field shows once, under that field, with the keys on the first field the run refused.
- The run bar shows the tokens and what the agents changed and read, as in `+12 -3, 4 files read`. The counts come from their tool calls, not git.
- Once the run is over, the screen closes by itself. It stays while the operator asks whether to finish its queued turns or close the run ([details](operator.md#when-the-run-ends-with-turns-queued)).
- `run` then prints how it ended: each step and its state, the error of each step that failed, the run's errors, and `looprail: exit <code>`. A run that ends at the offer to update says so on a `looprail:` line: cancelled with nothing written, each place left by hand with its guide's step, or, ended any other way, that the update was never confirmed, and to check the files.
- Then come the looprail's own outputs, those its `[outputs]` declare and its steps set, as a table of each name and its value. A run that failed has them too, those of its passed steps. A value that does not fit a line ends in `...` there, and is printed whole under the table.
- A looprail with no `[outputs]` shows, when it passed, every step's outputs instead. A run that passed then adds the banner, and a run that stopped with its checkpoint kept prints the command that continues it on stderr. The exit codes are the same as with `--std`.
- In `run`, `q` or Ctrl-C asks on the screen whether the run keeps going, as [leaving a run](#leaving-a-run) says. In `runs status`, `q` or Ctrl-C only stops watching, and the run goes on.
- A signal sent to `run` stops the run, which keeps its checkpoint.

The screen shows one view at a time, named on the tab line under the header: Steps, the steps with the selected step's detail beside them, then Trail, Operator and Setup. They are those of [the page](#in-a-browser), each [described under Watching a run](run-folder.md#watching-a-run). A view with nothing to show, as Operator for a looprail with no operator, is left off the tab line, and Tab and Shift-Tab cycle the rest.

- In a view, ↑ and ↓, or `j` and `k`, move, Enter opens what is selected, and Esc goes back one level. Esc never leaves the screen.
- The footer names the few keys that matter where you are, and ends with `? keys · ctrl+p actions`. On a narrow terminal it drops the keys of the view first, so Tab, `p`, `K` and `q` stay.
- `?` lists every key. Ctrl-P lists every action that applies, those with no key such as Show Trail among them: type to filter the list, and Enter does the one selected. On a line you type on, `?` is typed and the footer ends with Ctrl-P.
- `p` pauses the run and resumes it, and `K` kills it after a confirm, while the run takes controls.

## In a browser

`run --web` runs the looprail from your browser, on two pages of one server, as [The Simple and Expert pages](#the-simple-and-expert-pages) says. It takes `run`'s flags and arguments and needs no terminal. `--web` with another mode flag is exit 2.

The run goes in a [runner](glossary.md#runner), as with `--std`, and `run --web` only serves the page and attaches to it. The page draws the looprail from the run's `design` event, so it needs no looprail file, and reads from the run folder what the events do not carry: the log records, a shell step's output and the operator's turns. Each answer, input, control and question to the operator goes to the runner as a reply, and [`runs status --web`](run-folder.md#watching-a-run) serves the same page for a run that exists, even once its looprail file changed or is gone.

- It serves on a free port of `127.0.0.1`, and prints the address on stderr. `--addr` picks another port or address, for this machine only: `8080`, `:8080`, `localhost:8080` or `[::1]:8080`. An address other machines could reach, such as `0.0.0.0:8080` or a LAN address, is exit 2.
- On a file that gets the offer (an older spec major, or a same-major file that loads only once moved), the page opens before the file loads and first shows the offer to [update it](#updating-an-older-file), in a dialog of its own, as [The `--web` server](web-server.md#before-the-file-loads) says. `--yes` never skips the offer.
- A new run then shows its [confirmation](#confirming-a-new-run) in the page's request modal, and waits for you; `--yes` skips it. The modal opens by itself once per page: at once when no other modal or dialog is open, and otherwise once the page is free and its turn comes.
- Start, Cancel and Copy as command line sit in the modal's foot, always in view. Start has the keys when the modal opens, and Enter in a line, or Ctrl or Cmd with Enter in a box, presses Start.
- Esc or the close button closes the modal without answering, leaving the run waiting. The request's row in Questions opens it again as it was left, with what was typed and the errors kept.
- While an answer is on its way, the modal is busy and the row says `Sending…`. Once the run takes the answer, the modal moves on to the next open request, in arrival order, and the page's toast says what was sent. It closes, with focus back to what had it, only when none waits.
- It opens the page as [`render`](../../docs/reference/cli/render.md) does. If nothing opens it, it says so and keeps serving.
- While the run goes, and for a looprail with no outputs, the page shows nothing of the run's outputs, those its `[outputs]` declare and its steps set. Once the run is over, the run bar gets an `Outputs (n)` button beside the words that say the run is over, at the start of the run bar's end on the Simple page. It stays for as long as the page is open, also once looprail stopped serving the page.
- The button opens the Outputs modal: a row per output with its name, a Copy button and its value. A string that is mostly text agent steps gave, in any try or item, renders as Markdown, such as an output a template makes of several replies. Every other output, a log, a path or a value that is not a string, shows as a [JSON value](looprail-page.md#json-values): its line, or a chip that opens it whole.
- Copy all copies every output as one JSON object keyed by name. Copy and Copy all copy each secret, whole or nested, as the mask; the [value viewer](glossary.md#value-viewer)'s Copy copies what you revealed in it. Focus lands on Close, and goes back to the button from there.
- When the page sees the run end with outputs, the modal opens by itself, at most once per page: at once when no modal or dialog is open, and otherwise once the page is free and its turn comes. A page opened on a run that was already over shows the button only.
- A run that did not pass, being failed, cancelled or interrupted, shows the outputs of its passed steps. The terminal that ran `run --web` prints the same table to stderr when the run ends, so they outlive the page. With `--std`, the [`done` event](../../docs/reference/protocol/events/done.md) carries them in `outputs`.
- The address holds a random token, and the server refuses a post from another site. So only a page on this machine that knows the address can answer.
- What an agent or the operator writes shows as Markdown, with tables, lists, line breaks and code: a question, a step's output and messages, a failure's last reply and explanation, and the operator's diagnosis, notes and turns. Raw HTML shows as text and an image as its alt text. A link opens in a new tab, and only to the web, a section or a relative path. A bare address is a link only with its scheme, so a file name such as `README.md` stays text.
- A brief shows the values the run has for its `{{ }}` references, and marks the rest. JSON, ids, paths and logs show as they are.
- An [agent question](agent-questions.md)'s control goes by its kind: Yes and No, a radio button or a checkbox per option, the form's fields, or a text box, with its default filled in. Options show under a heading per `group`, ungrouped ones first, and `selected` ones start picked. A `human` step's [typed question](glossary.md#typed-question) (`input`) has the same control and files, worded for the step, but takes its value alone: no note, Add files, proposal or Let the agent decide, and Stop… stops the run.
- A form's list is a grid, a row per item and a column per key, each naming its type. The arrows move, Enter moves down and adds an item, Delete removes the item of a cell whose text is selected, or an empty item, but does nothing in an empty cell beside other values, and a block pasted from a spreadsheet adds many.
- When a list's items allow keys their properties do not name, Add column adds one to name. You set its type when the schema leaves it open. Auto reads each cell from what is typed, so 3 is a number and true a boolean. The others are Text, Number, Yes/No, JSON, whose cell opens in the JSON editor on Alt+Down, and Choice, whose allowed values you edit.
- A wrong type, a value outside the enum or the schema's bounds, a value that breaks the column's `pattern`, a repeat under `uniqueItems` and a column with no key or a repeated one are flagged in place, and nothing goes until they are fixed. Edit as JSON, like an object or a list input of the confirmation, uses the JSON editor: numbered lines, coloured tokens, the line and column of an error, and Format.
- The page checks a `pattern` only when it is cheap to run. It leaves to the run a pattern whose repeat holds a repeat or a `|`, a value the check would take too many tries on, and the cells past the tries that one check of the whole list may spend. The run refuses such a value on send, and the request modal shows the refusal.
- Its files show by name, an image previewed, and Add files sends yours with the answer, stored in the run folder under `questions/<id>/`.
- The operator's proposed answer shows with its evidence and Use this answer, and nothing goes until you click. Let the agent decide leaves the answer to the agent. The page checks the answer before it goes, and what the run refuses shows in the request modal, which stays open.
- A step's question with choices, as a `human` step's, shows a button per choice and an optional note. Only a question about a failed step goes to the failure bar.
- Every request that can be answered opens by itself once per page, through the page's one queue, in arrival order. A failure opens the failure modal, as [Answering a failure](run-control.md#answering-a-failure) says, and every other request the request modal.
- The request modal's requests are the confirmation of a new run, the inputs a run asks for, a step's or an agent's question, the operator's [question of its queued turns](operator.md#when-the-run-ends-with-turns-queued), a checkpoint and a mismatch. Only one modal is open at a time.
- Answering one request moves on to the next open request of any kind, and one a person closed opens again only from its row.
- `runs status --web` shows each request read-only, a request answered elsewhere as a row with Show, which opens it read-only in the request modal. It never opens one by itself, and there is no card.
- Commands' output goes to stderr, as with `--std`. A step keeps its first attempt and its latest four.
- A looprail step that runs more than once, as one a gate sends the run back to, shows one group per loop, `loop 1` on. Each says how it ended, how many `for_each` items it ran, and when it started and ended.
- The latest group is open and the ones before are folded, and each opens to its steps, their logs and outputs. Once the step runs again, the steps of its new loop wait until they start, and never show the loop before's state. A looprail step that ran once shows no groups.
- A step's Files lists stop at 200 entries and say how many they left out. A link such as `#step-w.ci` opens a step.
- The server's routes under the address are in [The `--web` server](web-server.md), with every reply and content the pages use.
- When the run ends, looprail waits up to five seconds for open pages to get the last event. Then it exits with the run's exit code.
- A run that ends with operator turns still queued writes its exit code and outputs first. Its runner then stays up, and a front end stays attached, to answer the operator's question to finish them or close the run, for 30 seconds if no one answers. See [When the run ends with turns queued](operator.md#when-the-run-ends-with-turns-queued).
- At a terminal, Ctrl-C asks whether the run keeps going, as [leaving a run](#leaving-a-run) says. Away from one, Ctrl-C stops the run and keeps its checkpoint.

The page's icon in the browser tab shows how the run is doing, so a tab in the background still tells you. The first row below that holds picks it, and once the run ended the tab's text starts with how. The icon changes without a reload, [`runs status --web`](run-folder.md#watching-a-run) shows the same for a run that already ended, and every other page, as `render`'s, keeps the bot.

| Icon | When |
| ---- | ---- |
| Green disc | The run passed. |
| Red octagon | The run failed. |
| Brown square | The run was cancelled. |
| Amber triangle | The run was interrupted. |
| Orange bot | While the page connects or reconnects, or once looprail stopped following the run and its exit is not known. |
| Orange shield | The run waits for a person, even with other steps running: an open question, failed step, offer to update, confirmation, inputs or checkpoint, even one answerable only where the run started. Also while a person pauses the run, and while it waits only on `wait` steps. |
| Green arrow | The run goes. |

- While the run goes, the bot's pupil circles its eye. While a request is open, the bot looks out, shrinks twice and blinks.
- It moves 4 frames a second while the tab shows and 1 a second while it is hidden. A pausing or paused run's shield holds still. The tab icon animates even when your system asks for reduced motion, which the rest of the page respects.

| On the Expert page | What it is |
| ------------------ | ---------- |
| Header | The header both pages share, as [The header, live](looprail-page.md#the-header-live) says: the run's [title](operator.md#the-runs-title), the `toml`, `run` and `checkpoint` chips, the looprail's name and run id, the description, the run bar, the inputs and the status bar. |
| Run bar | The run's state, then one meter per [limit](glossary.md#limits) that caps, TOKENS and CODE, then the run time. Once the run is over, it says how the run ended. |
| Questions | At the top of both views, rows only: the [offer to update](#updating-an-older-file) a looprail of an older spec major, as a card that opens it again, then one slim row per open request under "The run asks". |
| Line | The opening view: each stop's state, the stop the run is at, its runs, and a [`for_each`](glossary.md#for_each) step's rows, as [Line, live](looprail-page.md#line-live) says. |
| Trail | A panel beside the Line with the run's log records grouped by step run, each group under a header, nested as the Line nests. Drag its edge to resize it on a desktop; on a phone it is a bottom sheet. |
| State | A view the header's selector opens after Setup, for a looprail that declares [run state](glossary.md#run-state) or runs one that does, with state chips on the Line and a State part in a step's In and out. [The State view](state-view.md) describes them. |
| Setup | The named agents and [limits](glossary.md#limits) the run's design gives, with each limit's [slots](glossary.md#slot) in use and waiting, as [Setup, live](looprail-page.md#setup-live) says. |
| Step detail | A step's output from its log records, outputs, tokens, files and attempts, beside the step list, which shows each [step's state](glossary.md#step-state). A shell step's whole `output.log` is a button away, while it runs and once it passed or failed. |
| Failure bar | A row for each open failure, which opens the failure modal, as [Answering a failure](run-control.md#answering-a-failure) says. |
| Failure modal | Opened by a row of the failure bar: the whole error, tabs for the output, the session error, the agent's last reply and the explanation, the log path, the operator's column and a decision bar. See [Answering a failure](run-control.md#answering-a-failure). |
| Request modal | Opened by a request row's Open or Show, and by itself once per page when its turn comes and nothing else is open. It shows every request but a failure, read-only as "Answer it where the run was started" when the request is answered elsewhere. |
| Controls | Pause, which reads Resume while the run is paused, and Stop…, in the status bar while the run goes. Stop… asks "Stop the run?" in a modal of the page, which Keep running (as Esc and the scrim) closes and Stop the run answers. The pill reads `pausing`, then `paused`. |
| Operator | With an [operator](glossary.md#operator), a line under a stop holds its latest [note](glossary.md#note) on the step, cut to 300 characters; a tap opens the whole note and the issues it saw. Everything the operator wrote is marked `operator`. |
| Ask Operator | The operator control in the title row, for a run with an operator, the same on both pages, as [The operator](simple-page.md#the-operator) describes it. It opens the Ask Operator view, where it reads Close Operator, and what the view shows counts as seen. |
| Stop | A `✕ stop` on each turn the operator takes, is starting or has queued ends that turn, or drops it, without waiting for its budget. Stop investigating in the failure modal does the same for an investigation. A stopped question shows `stopped`. |
| Operator's response | While the operator investigates a failure, its work shows on the failure's row and in the failure modal's operator column, and its response goes in that column. [Where each run mode shows it](operator.md#where-each-run-mode-shows-it) lists what each shows. |

The header and the run bar:

- A header chip shows its path relative to the folder the run started in while you point at it or it has the focus. A click copies the absolute path.
- A meter shows its limit's name without `agent.`, its [slots](glossary.md#slot) in use out of its cap, and `+N` while N steps wait. A limit that is full or has steps waiting is amber and comes first, and an idle one is dimmed.
- Beside the meters, TOKENS counts the tokens in, out and in context. The status bar's progress bar shows the steps. A turn that was cut off, by a stop or a time limit, has tokens its harness never reported: they show as `unknown (cut off)`, or `+ unknown` after the counts, there and wherever status shows tokens. CODE counts the lines the agents added and removed and the files they edited and read.
- Once the run is over, the header takes the colour of how it ended, the done event's `end`, with a strip across its top. The pill becomes a badge that names the end with an icon of its own: `passed` green, `failed` red, `cancelled` brown and `interrupted` amber. A run that recorded no `end` is passed or failed by its exit.
- The words say how it ended, its exit and why, naming the step that failed or was stopped, and the command that continues it, with a Copy button. The clock says how long it took, and the groups stay.
- The steps then say `stopped` for a step still running and `not run` for one still waiting. A run looprail stopped following keeps the quiet pill `not followed`.
- A request row in Questions holds what asks, one line of the ask, and Open, or Show when the request is answered elsewhere. The failure bar holds the failure rows.

The Trail:

- A quiet group folds, and a running, asking or failed one stays open, by the Line's own rules. A `for_each` folds its quiet items into one line, and a send-back is a divider before the next run.
- It follows the run live until you scroll up, and a pill counts what is new. A crumb scopes the trail to a node, and clicking a row or a header opens its node on the Line.
- A jump bar counts the failures and send-backs on one line, and opens their index, a list grouped by step that scrolls within itself. Clicking an entry jumps to it and flashes it. An item named by JSON says its step or branch, with `{…}` to show the raw value. A string the run cut short says its item name, as `item 3`, never its cut value.
- Its search looks through every record of the run within the scope, not only those the page holds, and says which hit of how many it shows.
- A **flat** toggle shows the plain chronological table instead: the time, type, step.kind, step.name, step.id, inputs and text, all seven at 640 px or wider.
- Its keys work on the Line, outside a field. `/` searches, `Enter` confirms, `n` and `N` walk the hits, and `Esc` clears the search, then the selection. `j` and `k` move the selection, `gg` and `G` go to the top and the bottom, and `G` follows the run again.
- `o` or `Enter` opens the selected row's node, `[` and `]` move between groups, `za` folds or opens one, and `t` collapses or opens the panel. A desktop lists the keys at the panel's foot.

The step detail:

- Each line of a shell step's output shows after the command whose `$ <command>` line comes before it in `output.log`, and before the next command. So every page shows the same order, however late it read the file.
- Of what a step reads and writes, the page shows only the [run state](glossary.md#run-state) entries it references or was seen to change, in its state chips and its State part.
- The page does not show what else the design does not say, such as the inputs and outputs a step reads and writes or its scripts. [`render`](../../docs/reference/cli/render.md) draws those from the file.

The Ask Operator view shows, top to bottom:

- the operator's state and its note on the run;
- its latest [status update](glossary.md#status-update), between the note and Now: its headline, its detail as Markdown, what worries it, and its estimate with its confidence and what the estimate rests on. The estimate is the time left in words as of now, "about 12 to 20 min more", "unknown" with none, or "finished" once the run ended, whatever end the update gave. The earlier updates fold under "Earlier updates" with their count, newest first, each whole with its estimate as the times it gave, as "ends 14:05 to 14:20". Nothing shows before the first update;
- beside the confidence, who made the estimate, "operator's own" or "computed", and, on the operator's own, the check, a sentence that gives looprail's computed range, when the middles of the two ranges are more than about 3 times apart, on the latest and each earlier update;
- Now, every turn it takes at once, since it takes questions, investigations and notes side by side, each with its live trail of thoughts, messages and tool calls and its own Stop. A note turn on several steps shows those steps, and with no turn Now says the operator is idle;
- Queued, the turns waiting behind them;
- the box to ask it a question and, once the run ended, Self-reflect, each with a one-line status until the answer comes. The ask box shows nowhere else;
- Past questions, newest first, and History, its other turns. Each finished turn opens to what it gave, with its transcript folded under "How the operator got there".

How the controls differ from Ctrl-C:

- [Pause](glossary.md#pause) lets the running steps finish and starts no new step, `for_each` item, retry or nested step. The run stays in its process, its agent sessions live, and Resume goes on from there. Questions can still be answered.
- Stop… ends the run at once, as `K` does in the terminal UI: shell and MCP steps get SIGKILL, never the SIGTERM a step's [`timeout`](../../docs/LRPS/failure.md#timeouts-and-retries) sends first, and an agent's [harness](glossary.md#harness) is killed with no grace for `session/cancel`.
- After a kill, looprail prints `looprail: a person killed the run` on stderr and exits with the run's exit code, as [`run`](../../docs/reference/cli/run.md#exit-codes) gives it, with no code of its own for a kill. The run keeps its checkpoint, as Ctrl-C does, and the page shows the command that continues it.
- Ctrl-C is the graceful stop: it cancels the steps, and gives a harness five seconds to end its turn.
- A SIGKILL of looprail itself, from the OOM killer or another process, also ends its steps. Each shell command, MCP server and harness runs in a process group led by a small `sh` guard, which kills the whole group once looprail is gone.
- The kill reaches the process group only. A descendant that leaves the group with `setsid` or `setpgid`, such as a tool that daemonizes, is not killed, by a stop, a [timeout](../../docs/LRPS/failure.md#timeouts-and-retries) or the guard.
- A step that runs past its [`timeout`](../../docs/LRPS/failure.md#timeouts-and-retries) is stopped by its process group. looprail sends SIGTERM to the group, waits up to 5 seconds for the command to exit, then sends SIGKILL to what of the group is still running.
- The group's guard ignores the SIGTERM. The step's log records the attempt as `timed out after <duration>`, and whether SIGKILL was needed.
- The controls also work from `runs status --web` (see [watching a run](run-folder.md#watching-a-run)), for any run a runner runs.

The operator on the page once the run ended:

- Once the run ended, its runner is gone: an ask or a Self-reflect opens the operator on the run folder in the page's process, as [`looprail runs ask`](../../docs/reference/cli/runs-ask.md) and `looprail runs reflect` do.
- Once a run with an operator ended, the server stays up while a page of it is open, whose events stay open after the end, and while an ask or a Self-reflect runs. With no page open, it waits two minutes for one to connect or reconnect, then exits. looprail says so on stderr, and Ctrl-C ends it at once.
- Once looprail stopped serving it, as when the process exited or was killed, the page says so in the run bar. It greys out Self-reflect, the ask box and the title, with a tooltip and a note to run `looprail runs reflect <run folder>` (or `looprail runs ask`) instead, and does not reconnect.
- `runs status --web` offers the same ask, Self-reflect and Stop, and on a run that ended stays up the same way once its page connects. For a run folder an older looprail wrote, with no `events.jsonl`, it shows the notes, the operator's state, its responses and its turns read-only, and does not stay up.

### The Simple and Expert pages

`run --web`, `runs status --web` and `runs resume --web` serve both pages of the run on one server. [The Simple page](simple-page.md) says what the run does now and how long it will take. The Expert page is the page this section describes, with the Line, the Trail and every view.

- The Simple page answers the run in the Expert page's own modals, drawn by the same scripts from the run's events: the requests, the failures, the offer to update, Pause and Stop…, the Outputs modal and the Ask Operator view. So it needs its script to show a request.

- The page's address serves the page [`web.first_page`](configuration.md#every-setting) names, `simple` by default, and the browser opens there. `<address>simple` and `<address>expert` serve each page whatever the setting, and the selector of the views in each header links to them.
- If you ran `--web` before, you now land on the Simple page. To keep the Expert page first, run `looprail config set web.first_page expert`, or set `LOOPRAIL_WEB_FIRST_PAGE=expert`.
- `--web2` is the old name of `--web`. It does the same and warns, as [Old names](configuration.md#old-names) says.

## Leaving a run

The runner is in a session of its own, so leaving a front end does not signal it. What happens to the run depends on how you leave, and a run started by hand still ends with its terminal unless you keep it or started it with `run --detach`. [Stop now, resume later](../docs/#stop) shows the choices, and how to resume.

- At a terminal, Ctrl-C in `run --std` or `run --web` says the run is still going and asks `Should the run keep going? [y/N]`. Only `y` or `yes` keeps it.
- In the terminal UI of `run`, `q` or Ctrl-C asks on the screen, with three choices: Stay here, selected first, Leave with the run going in the background, which keeps it, or Leave and kill the run. Esc stays.
- A run kept prints the command that follows it again, such as `looprail runs status a-028aac4ddb2f` after the terminal UI, `--watch` after `run --std` or `--web` after `run --web`, and exits 0 while the run goes on.
- At the `[y/N]` prompt anything else kills the run, a bare Enter and 30 seconds with no answer included, as Leave and kill the run does. looprail asks the runner to kill the run, waits for it to end, and kills the runner itself 10 seconds later if it has not. The run keeps its checkpoint, as with the page's Stop… or the terminal UI's `K`.
- A second Ctrl-C while the prompt asks stops the run, as Ctrl-C did before. In the terminal UI it leaves the question open.
- A terminal that closes, or a `run` process killed with SIGKILL, cannot ask. That counts as no answer: the runner sees the process that started it gone and stops the run itself, unless the run was kept.
- Away from a terminal, `run --std` asks nothing: the end of its stdin or a signal stops the run. `run --web` asks nothing either, and a signal stops the run.
- Leaving `runs status`, with `q` or Ctrl-C, `runs status --watch` or `runs status --web` never ends the run: it stops following it, and says the run goes on.

`run --detach` starts the runner, keeps the run, prints its run id once the run has its folder, and returns at once. The run goes on with nothing attached until it ends, and [`runs`](../../docs/reference/cli/runs.md) lists it.

- It takes every other flag of `run` but the other mode flags, and shows nothing but the run id.
- `looprail runs status <run-id>` attaches to it, and [`looprail runs answer`](run-control.md#answering-from-another-terminal) answers its questions. They include the operator's [question of its queued turns](operator.md#when-the-run-ends-with-turns-queued), which closes after 30 seconds with no answer.
- Nothing can answer the run, so `--detach` ends it before any step, with exit 2, where it would ask. Inputs it was not given: pass them as the argument after the looprail. A [checkpoint](glossary.md#checkpoint) with neither `--continue` nor `--fresh`: add `--fresh` to start over, or `--continue` to pick up from it. A checkpoint `--continue` [no longer matches](run-folder.md#checkpoints): add `--fresh`, or `--force` to continue anyway.
- A file that does not load is exit 2, with the errors on stderr.
- No field is deprecated in spec 1.2.5, as [`validate`](../../docs/reference/cli/validate.md) says.

## From an agent

`looprail mcp` is the MCP server. [Ask my agent for status](../docs/#mcp) registers it with a harness and lists the tools an agent calls. Each run it starts is a runner the server attaches to as any front end does, so you can attach another, such as `looprail runs status <run-id>` or `runs status --web`, while it goes.

- How an agent finds, starts, watches, answers and resumes runs is the MCP guide, which the tool `get_looprail_guide` returns.
- Every tool, with its arguments and its answer, is in the [MCP reference](../../docs/reference/mcp/README.md).
- When a newer looprail release is out, the `update` field of the first `start_looprail` or `get_looprail_status` answer that knows of it says so, as [Knowing a newer release is out](install.md#keep-it-current) says. The first answer after the session's install check finishes carries the install notice, that the install is outdated or, with auto-update on, that it was updated or the update failed, as [Keeping the install current](install.md#keep-it-current) says. Each line shows once a session, and no answer waits for the check.

## Desktop notifications

On Linux, a run notifies the desktop when it needs a person, fails or ends, however it was started. Anywhere, it can also run [a notify command of your own](notifications.md#running-a-command-for-each-notification), which [Watch and answer a run](../docs/#watch) sets up. [Notifications](notifications.md) covers what each shows, how to turn them off and where nothing is sent, and [Configuration](configuration.md) which source wins.
