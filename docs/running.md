# Running a looprail

This page covers a run as you see it: the ways to start one, what each shows, how to answer it, and what you can change for one run. Each command's arguments and exit codes are in [Command line](cli.md). What a run leaves on disk is in [The run folder](run-folder.md).

## Ways to run one

A run is a background process, the [runner](glossary.md#runner), in a session of its own. What you see is a front end attached to it: the runner appends its events to the run folder's `events.jsonl` and takes replies from `replies.jsonl`, and a front end reads the one and writes the other. Every mode runs the same [looprail](glossary.md#looprail) file through the same runner. The difference is the front end, and so who answers its questions.

<img src="../assets/diagrams/runs.svg" alt="One looprail file goes to the runner, which runs it in a terminal with looprail run, in a browser with looprail run --web, for a program in JSON lines with looprail run --std, or for an agent through MCP tools with looprail mcp.">

| Mode     | Command                        | Who answers                       | Use it for                                                        |
| -------- | ------------------------------ | --------------------------------- | ----------------------------------------------------------------- |
| Terminal | `looprail run --tui tidy.toml` | You, in the terminal UI.          | Running a looprail by hand and watching it.                       |
| Browser  | `looprail run --web tidy.toml` | You, on the page it opens.        | Running by hand with the Line in view, or with no terminal.      |
| Program  | `looprail run --std tidy.toml` | The program, in JSON lines.       | A program that drives runs.                                       |
| Agent    | `looprail mcp`                 | The agent, through the [MCP](glossary.md#mcp) tools. | An agent that starts, watches, answers, cancels and [resumes](glossary.md#resume) runs. |
| Nothing  | `looprail run --detach tidy.toml` | Whoever attaches later.        | A run that goes on with no front end, as [leaving a run](#leaving-a-run) says. |

- `run` starts a runner and attaches to it. `looprail status <run-id>`, `status --watch` and `status --web` attach to one that exists, however it started: the terminal UI, the page, a followed stream, or a client of `--std` or `looprail mcp`. [Watching a run](run-folder.md#watching-a-run) says which front end each is.
- Any number of front ends attach to one run. Each shows the same run, and a question one answers closes on the others.
- With `--std`, events are JSON lines on stdout and replies are JSON lines on stdin. [PROTOCOL.md](../looprail/PROTOCOL.md) lists them, and the stream is the run's `events.jsonl`, byte for byte.
- With `looprail mcp`, the agent calls the tools in [MCP.md](../looprail/MCP.md). A run it started stops on its own soon after the server dies.
- To find errors before a run, use [`validate`](cli.md#validate) or [`doctor`](cli.md#doctor). No step runs.
- With none of `--web`, `--tui`, `--std` and `--detach`, at a terminal, `run` asks `Follow the run how [1-3, Enter for web]?` before it starts the runner: `1` or Enter alone runs it as `--web` does, `2` as `--tui` and `3` as `--detach`. Anything else, the end of stdin or Ctrl-C is exit 2, and no runner starts. A call passes at most one mode flag.
- It asks once, after the pick of a looprail when a name matches two, after the offer to [update an older file](#updating-an-older-file), and before the [Nix shell](cli.md#the-nix-dev-shell). `run --continue`, `run --fresh` and `runs resume` ask too, and `runs resume` passes its mode flag to `run`. The choice is not remembered, so a script at a terminal passes one, such as `--tui`.
- It asks nothing when stdin or stdout is not a terminal, when `CI` is set, or when the looprail comes from stdin, and `run` goes to the terminal UI as before.

## Updating an older file

A looprail of an older spec major does not load. When the file you run, or a file its `looprail` steps run at any depth, declares one, `run` offers to update them all before the [confirmation](#confirming-a-new-run) and before any step, by the automatic steps of each [migrator](glossary.md#migrator). [`looprail migrate`](cli.md#migrate) makes the same update with no run.

- The offer lists each file with the step that runs it, its counts of automatic steps and steps by hand, and what git knows of it. Its choices are **update the files and start the run** (`u`), **show the diff** (`d`) and **cancel** (`c`), which writes nothing and ends the run, exit 130.
- With a [fix](glossary.md#fix) left by hand, the first choice is **update what is automatic and stop**: it writes the automatic steps and the run does not start, exit 2. Each place left by hand is named with its file, line, field and the guide's step; change each, then run the looprail again.
- Each file is written whole or not at all. Undo a file git tracks with git, such as `git restore <file>`. Any other first gets a copy beside it, `<file>.<version>.bak`, which stderr names.

| How the run starts | The offer |
| ------------------ | --------- |
| `--web`, `--tui`, with stdin a terminal | In the front end: a modal on the page, the box of the terminal UI. |
| No mode flag, at a terminal | As text, before the mode prompt. |
| `--std` with [`--offer-migrate`](cli.md#arguments-of-run) | As a [`migrate` event](../looprail/PROTOCOL.md#events), before any step and before any `inputs` event, for the program driving the run to show a person. The run waits for the `migrate` reply. `{"migrate": {"update": true}}` writes the files and the same run goes on; with a step left by hand it writes the automatic steps and ends, exit 2, naming each place. `{"migrate": {"update": false}}` changes nothing and ends the run, exit 130. |
| [`--migrate`](cli.md#arguments-of-run) | Never asked: the files are updated in any mode, and the run starts. With a step left by hand nothing is written, exit 2. |
| `--std` without `--offer-migrate`, `--detach`, `--yes`, [`--unattended`](cli.md#arguments-of-run), no terminal, `CI` set, a run of an MCP server | Never, and nothing is written: the run fails, exit 2, naming the files, their counts and `looprail migrate --write <file>`. A looprail on stdin is never rewritten either. |
| `--continue`, `runs resume` | Never: a run does not continue across a major, so the error names `looprail run --fresh`. |

## Confirming a new run

A new run in the terminal UI or on the page, unless it is [unattended](cli.md#arguments-of-run), shows what it is about to start with, and waits. Nothing runs, and no agent is started, until you confirm: no step, no gate, no check of a harness.

- A looprail of an older spec major, or one it runs, first gets [the offer to update](#updating-an-older-file): the run waits for its answer before this confirmation, and nothing runs before either.
- It shows every static input with the value the run would take and where it comes from (`given` on the command line, its `default`, or `required` when nothing gave it), the models of each named agent, and the limits. It is the same on the page and in the terminal UI, and asks for a required input that nothing gave, so a run it shows never asks for its inputs after.
- A run with no confirmation that still needs a [static input](glossary.md#static-input), missing or not valid, asks for its inputs. On the page that is the same modal with only its Inputs section, titled "The run needs its inputs", and the page has no other inputs form; in the terminal UI it is the inputs form. Cancel, beside Start in both, ends the run before any step, with exit 130 and the end `cancelled`, as an inputs reply with `"cancel": true` does on `--std`. MCP's `provide_looprail_input` has no cancel, since `cancel_looprail` already ends a run that waits for its inputs.
- **Inputs.** The confirmation and the inputs request pick each field's control from the input's [schema](spec/types.md) and show its `description` as one line under it: a menu for an `enum` or a `boolean`, a text area for a `string`, JSON for an `array` or an `object`, and a line otherwise, with the keyboard a number takes on the page. The text area holds in the terminal UI; on the page a string is a line unless its value already has a line break, and only an array or an object is always a text area. A boolean written as text is `true` or `false`. A value that does not fit its schema is refused beside its field. The page itself refuses only an empty text of a required input, which holds Start; the run reads the rest of the text by the schema and answers beside the field.
- **Models.** An agent with more than one `llm` row has a menu with exactly two choices. **Failover** uses its models in the order the file gives. **Pin model** shows a menu of that agent's configured models, by name, and uses only the one you pick, with no failover, as `--set @<agent> llm=<index>` does. An agent with one model is shown, and cannot be changed. There is no way to type a model, replace one or change a row's options here. A model the harness then refuses ends the run with an error that names the step, and no other model is offered in its place: change it in the looprail, or with `--set` on the command line.
- **Limits.** The caps on this run, per key, such as `shell` or `agent.claude-agent-acp`, each with where it comes from: the looprail, a looprail it runs, or `--limit`. Under them, the kind limits that cap steps of a kind across every run in your home, with `built in` or `--kind-limit` as their source. A key with no cap can be given one, and a cap must be a whole number of at least 1. A change here is as `--limit` and `--kind-limit` set it.
- An edited field is marked `edited` and resets on its own, and a section resets as a whole. In the terminal UI, what is wrong blocks Start, and the keys go to the first field in error; the run checks the choice again, and says what it finds wrong beside the field too.
- With nothing changed, one click on Start the run, or Enter, starts the run. Cancel ends it before any step, with exit 130 and the end `cancelled`.
- On the page, each of Inputs, Models and Limits is a summary with Change, which opens its editors in place, and Copy as command line shows the `looprail run` command with the confirmed choices, and copies it. It holds the inputs and the `--limit`, `--kind-limit` and `--set @<agent> llm=<index>` that differ from the file, and none of the `--set` or `--set-file` the command line gave, which may hold a secret.
- In the terminal UI, the summary lists the three sections, Start the run and Cancel, with the keys on Start. ↑ and ↓ move, Enter on a section opens its editor, `i`, `m` and `l` open Inputs, Models and Limits, and Esc goes back. In an editor, Enter and ↓ go to the next field, ←/→ pick, Ctrl-R resets the field and Reset and Done are at its foot. It fits 80 columns by 24 lines and marks every edit and error in words, so it reads with `NO_COLOR` set.
- `--yes` skips the confirmation: `run --web --yes` and `run --tui --yes` start at once, as before, for a script. It never answers the offer to [update an older file](#updating-an-older-file), so on a looprail of an older spec major the run starts nothing and fails, exit 2, naming `looprail migrate --write`; [`--migrate`](cli.md#arguments-of-run) updates the files unasked. A run that continues from a checkpoint (`--continue`, `runs resume`), `--std`, `--detach`, an unattended run ([`--unattended`](cli.md#arguments-of-run), which needs no `--yes`) and the runs of an MCP server show none. `--std` sends no `confirm` event, and a program that wants one never sees it.

## In a terminal

`run --tui` starts the runner and attaches the terminal UI to it, and so does `run` with no mode flag where it asks for none, as [Ways to run one](#ways-to-run-one) says. It needs a terminal on stdin and stdout, and a looprail file, and exits 2 otherwise. `looprail status <run-id>` at a terminal opens the same UI on a run that exists, such as one `run --std`, `run --detach` or `looprail mcp` started.

The checks that come before the run stay in `run` itself, as with `--std`: the pick of a looprail when a name matches two, the [telemetry](telemetry.md) notice, and the refusal away from a terminal.

- What the run waits for opens in a box above the footer and takes the keys by itself: the offer to [update an older file](#updating-an-older-file), a screen of its own with `u`, `d` and `c`, whose `d` shows each file's diff (`<` and `>` move between files, Esc goes back to the offer), then the [confirmation](#confirming-a-new-run) of a new run, the form of each [static input](glossary.md#static-input) that is missing or wrong (never of a [derived input](glossary.md#derived-input), which looprail works out from the static ones), a step's question, a failed step's question, or, when the run folder holds a [checkpoint](glossary.md#checkpoint) and you passed neither `--continue` nor `--fresh`, whether to continue from it. Its border is bright while it has the keys. The tab line counts what waits, as `● 2 need you`, and Ctrl-N shows the next.
- For 800 ms after the box opens by itself it drops every key but `q` and Ctrl-C, so a key meant for the screen never answers it. It never takes the keys while you type on a line of a view or have `?` or Ctrl-P open: it takes them once you are done.
- Esc answers later: the box shrinks to one dim line and the keys go back to the screen. `a` or Enter brings it back. While it waits dim, `o` opens what is selected in a view, as Enter does when nothing waits.
- A revised request, such as a failure the operator has answered, keeps the choice you moved to and the line you are typing.
- Enter confirms, everywhere. In the form, Enter goes to the next field and from the last to the buttons: Enter on Start the run now? sends the form, and Enter on Cancel, beside it, declines the inputs event instead — the run ends before any step, with exit 130 and the end `cancelled`, as the confirm's Cancel does. Tab or ↓ and Shift-Tab or ↑ also move between the fields and the buttons. Alt-Enter or Ctrl-J adds a line to a string, an array or an object field, the array and the object entered as JSON, and pasted text keeps its lines. A menu field, an `enum` (or a `const`) or a `boolean`, is picked with ← and →. A value that does not convert, or one the run refuses, keeps the form, with the error under its field and the keys on the first such field.
- Every other answer is a list of choices: ↑ and ↓ move, Enter confirms, and a number picks. A question lists its choices, then Type another answer…, which opens a line that Enter sends and Esc leaves. A checkpoint offers Continue from the checkpoint or Start over, and one that does not match Proceed or Stop. A failure lists [its choices](#answering-a-failure). The kill confirm and the leave prompt of `run` are the same list, with the choice that changes nothing selected first.
- An [agent question](agent-questions.md) shows its kind's control, with its default filled in: `y` or `n` for confirm; numbered options for choice, a number sending one; for multi_choice, a number or Space ticks one and Enter sends them; a form's fields, as the inputs form, with the button Send the answer; and a text box that Enter sends. Its files are listed with their label and size. Ctrl-G lets the agent decide, Ctrl-O answers with the operator's proposed answer, shown with its evidence, and Ctrl-L takes the path of a file to send with the answer, stored in the run folder under `questions/<id>/`. A field that is wrong keeps the form, and what the run refuses shows in the box, which still waits.
- The run bar shows the tokens and what the agents changed and read, as in `+12 -3, 4 files read`. The counts come from their tool calls, not git.
- Once the run is over, the screen closes by itself, except while the operator asks whether to finish its queued turns or close the run ([details](operator.md#when-the-run-ends-with-turns-queued)), and `run` prints how it ended: each step and its state, the error of each step that failed, the run's errors, and `looprail: exit <code>`. A run that ends at the offer to update says so on a `looprail:` line: cancelled with nothing written, or each place left by hand with its guide's step. Then come the looprail's own outputs, those its `[outputs]` declare and its steps set, as a table of each name and its value, for a run that failed too, which has those of its passed steps. A value that does not fit a line ends in `...` there, and is printed whole under the table. A looprail with no `[outputs]` shows, when it passed, every step's outputs instead. A run that passed then adds the banner. A run that stopped with its checkpoint kept prints the command that continues it on stderr. The exit codes are the same as with `--std`.
- In `run`, `q` or Ctrl-C asks on the screen whether the run keeps going, as [leaving a run](#leaving-a-run) says. In `status`, `q` or Ctrl-C only stops watching, and the run goes on.
- A signal sent to `run` stops the run, which keeps its checkpoint.

The screen shows one view at a time, named on the tab line under the header: Steps, the steps with the selected step's detail beside them, then Trail, Operator and Setup. They are those of [the page](#in-a-browser), each [described under Watching a run](run-folder.md#watching-a-run). A view with nothing to show, as Operator for a looprail with no operator, is left off the tab line. Tab and Shift-Tab cycle them.

- In a view, ↑ and ↓, or `j` and `k`, move, Enter opens what is selected, and Esc goes back one level. Esc never leaves the screen.
- The footer names the few keys that matter where you are, and ends with `? keys · ctrl+p actions`. On a narrow terminal it drops the keys of the view first, so Tab, `p`, `K` and `q` stay. `?` lists every key. Ctrl-P lists every action that applies, those with no key such as Show Trail among them: type to filter the list, and Enter does the one selected. On a line you type on, `?` is typed and the footer ends with Ctrl-P.
- `p` pauses the run and resumes it, and `K` kills it after a confirm, while the run takes controls.

## In a browser

`run --web` runs the looprail from a page in your browser. It takes `run`'s flags and arguments and needs no terminal. `--web` with another mode flag is exit 2.

The run goes in a [runner](glossary.md#runner), as with `--std`, and `run --web` only serves the page and attaches to it. The page draws the looprail from the run's `design` event, so it needs no looprail file, and shows the run's events, and what they do not carry, the log records, a shell step's output and the operator's turns, from the run folder. Each answer, input, control and question to the operator goes to the runner as a reply. [`status --web`](run-folder.md#watching-a-run) serves the same page for a run that exists, even once its looprail file changed or is gone.

- It serves on a free port of `127.0.0.1`, and prints the address on stderr. `--addr` picks another port or address, for this machine only: `8080`, `:8080`, `localhost:8080` or `[::1]:8080`. An address other machines could reach, such as `0.0.0.0:8080` or a LAN address, is exit 2.
- On a file of an older spec major the page opens before the file loads, and shows the offer to [update it](#updating-an-older-file) first, in a dialog of its own, as [The `--web` server](web-server.md#before-the-file-loads) says. `--yes` never skips the offer. Then a new run first shows its [confirmation](#confirming-a-new-run) in the page's request modal, which opens by itself once per page, at once when no other modal or dialog is open and otherwise once the page is free and its turn comes, and waits for you; `--yes` skips it. Start, Cancel and Copy as command line sit in the modal's foot, always in view. Start has the keys when the modal opens, and Enter in a line, or Ctrl or Cmd with Enter in a box, presses Start.
- Esc or the close button closes the modal without answering, leaving the run waiting, and the request's row in Questions opens it again as it was left, with what was typed and the errors kept. While an answer is on its way the modal is busy and the row says `Sending…`. Once the run takes the answer the modal moves on to the next open request, in arrival order, and closes with focus back to what had it only when none waits, and the page's toast says what was sent.
- It opens the page as [`render`](cli.md#render) does. If nothing opens it, it says so and keeps serving.
- The page's icon in the browser tab shows how the run is doing, so a tab in the background still tells you. The first that holds picks it, and the tab's text starts with how the run ended: a green disc once it passed, a red octagon once it failed, a brown square once it was cancelled, an amber triangle once it was interrupted, and the orange bot while the page connects or reconnects, or once looprail stopped following the run and its exit is not known. An orange shield shows while the run waits for a person, even with other steps running: a question, a failed step, the offer to update the files, the confirmation of a new run, the request for its inputs or a checkpoint is open, also one you can answer where the run started, or a person has the run pausing or paused. Otherwise a green arrow shows that the run goes. While the run goes the bot's pupil circles its eye, and while a request is open the bot looks out, shrinks twice and blinks, 4 frames a second while the tab shows and 1 a second while it is hidden; a pausing or paused run's shield, and every icon when your system asks for reduced motion, holds still. The icon changes without a reload, [`status --web`](run-folder.md#watching-a-run) shows the same for a run that already ended, and every other page, as `render`'s, keeps the bot.
- While the run goes, and for a looprail with no outputs, the page shows nothing of the run's outputs, those its `[outputs]` declare and its steps set. Once the run is over, the run bar gets an `Outputs (n)` button beside the words that say the run is over, which stays for as long as the page is open, also once looprail stopped serving the page. It opens the Outputs modal, a row per output with its name, a Copy button and its value whole (a string as it is, anything else as pretty JSON), Copy all, which copies every output as one JSON object keyed by name, and Close, where focus lands and from where focus goes back to the button. When the page sees the run end with outputs, the modal opens by itself, at most once per page, at once when no modal or dialog is open and otherwise once the page is free and its turn comes; a page opened on a run that was already over shows the button only. A run that did not pass — failed, cancelled or interrupted — shows those of its passed steps. The terminal that ran `run --web` prints the same table to stderr when the run ends, so they outlive the page. With `--std`, the [`done` event](../looprail/PROTOCOL.md#events) carries them in `outputs`.
- The address holds a random token, and the server refuses a post from another site. So only a page on this machine that knows the address can answer.
- An [agent question](agent-questions.md) shows its prompt as Markdown, its raw HTML as text and an image as its alt text, and a control by its kind: Yes and No, a radio button or a checkbox per option, the form's fields, or a text box, with its default filled in. Its files show by name, an image previewed, and Add files sends yours with the answer, stored in the run folder under `questions/<id>/`.
- The operator's proposed answer shows with its evidence and Use this answer, and nothing goes until you click. Let the agent decide leaves the answer to the agent. The page checks the answer before it goes, and what the run refuses shows in the request modal, which stays open.
- A step's question with choices, as a `human` step's, shows a button per choice and an optional note. Only a question about a failed step goes to the failure bar.
- Questions holds one slim row per open request under "The run asks". Every request that can be answered — the confirmation of a new run, the inputs a run asks for, a step's or an agent's question, the operator's [question of its queued turns](operator.md#when-the-run-ends-with-turns-queued), a checkpoint and a mismatch — opens in the request modal by itself, once per page, in the page's one queue, in arrival order, failures included (they open the failure modal). Answering one moves on to the next open request of any kind, and one a person closed opens again only from its row. Only one modal is open at a time: a failure opens on its own when no other modal is open, and otherwise waits in the failure bar for a person to open it. `status --web` shows each request read-only, a request answered elsewhere as a row with Show, which opens it read-only in the request modal, and never opens one by itself; there is no card.
- Commands' output goes to stderr, as with `--std`. A step keeps its first attempt and its latest four.
- A looprail step that runs more than once, as one a gate sends the run back to, shows one group per loop, `loop 1` on, each with how it ended, how many `for_each` items it ran, and when it started and ended. The latest is open and the ones before are folded, and each opens to its steps, their logs and outputs. Once the step runs again, the steps of its new loop wait until they start, and never show the loop before's state. A looprail step that ran once shows no groups.
- A step's Files lists stop at 200 entries and say how many they left out. A link such as `#step-w.ci` opens a step.
- The server answers five routes under the address, as [The `--web` server](web-server.md) says, with every reply and content the page uses.
- When the run ends, looprail waits up to five seconds for open pages to get the last event. Then it exits with the run's exit code.
- A run that ends with operator turns still queued writes its exit code and outputs first. Its runner then stays up, and a front end stays attached, to answer the operator's question to finish them or close the run, for 30 seconds if no one answers. See [When the run ends with turns queued](operator.md#when-the-run-ends-with-turns-queued).
- At a terminal, Ctrl-C asks whether the run keeps going, as [leaving a run](#leaving-a-run) says. Away from one, Ctrl-C stops the run and keeps its checkpoint.

| On the `--web` page | What it is |
| -------------------- | ---------- |
| Header | One line with the looprail's name, the first 7 characters of the run's id and the run's [title](operator.md#the-runs-title), then three chips, `toml`, `run` and `checkpoint`, for the looprail file, the run folder and its checkpoint. A chip shows its path relative to the folder the run started in while you point at it or it has the focus, and a click copies the absolute path. The description shows on one line, and a click opens it in full. |
| Run bar | The run's state, then one meter per [limit](glossary.md#limits) that caps: its name without `agent.`, its [slots](glossary.md#slot) in use out of its cap, and `+N` while N steps wait. A limit that is full or has steps waiting is amber and comes first, and an idle one is dimmed. Under it, STEPS counts the steps by state, TOKENS the tokens in, out and in context, and CODE the lines the agents added and removed and the files they edited and read. Once the run is over, the header takes the colour of how it ended, the done event's `end`, with a strip across its top, and the pill becomes a badge that names it with an icon of its own: `passed` green, `failed` red, `cancelled` brown and `interrupted` amber, passed or failed from the exit for a run that recorded no `end`. The words say how it ended, its exit and why, naming the step that failed or was stopped, and the command that continues it with a Copy button; the clock says how long it took, the groups stay, and STEPS counts a step still running as `stopped` and one still waiting as `not run`, as the steps say too. A run looprail stopped following keeps the quiet `not followed`. |
| Questions | At the top of both views, rows only: the [offer to update](#updating-an-older-file) a looprail of an older spec major, as a card that opens it again, then one slim row per open request under "The run asks" — what asks, one line of the ask, and Open, or Show when the request is answered elsewhere — with the failure bar holding the failure rows. |
| Line | The opening view: each stop's state, the stop the run is at, its runs, and a [`for_each`](glossary.md#for_each) step's rows, as [Line, live](cli.md#render) says. |
| Trail | A panel beside the Line with the run's log records grouped by step run, each group under a header, nested as the Line nests. A quiet group folds and a running, asking or failed one stays open, by the Line's own rules. A `for_each` folds its quiet items into one line, and a send-back is a divider before the next run. It follows the run live until you scroll up, and a pill counts what is new. A jump bar counts the failures and send-backs on one line and opens their index, a list grouped by step that scrolls within itself: clicking an entry jumps to it and flashes it, and an item named by JSON says its step or branch, with `{…}` to show the raw value. A crumb scopes the trail to a node. Clicking a row or a header opens its node on the Line. Its search looks through every record of the run, not only those the page holds, within the scope, and says which hit of how many it shows. A **flat** toggle shows the plain chronological table instead, with the time, type, step.kind, step.name, step.id, inputs and text, all seven at 640 px or wider. Drag its edge to resize it on a desktop; on a phone it is a bottom sheet. |
| Trail keys | On the Line, outside a field: `/` searches, `Enter` confirms, `n` and `N` walk the hits, and `Esc` clears the search, then the selection. `j` and `k` move the selection, `gg` and `G` go to the top and the bottom, and `G` follows the run again. `o` or `Enter` opens the selected row's node, `[` and `]` move between groups, `za` folds or opens one, and `t` collapses or opens the panel. A desktop lists them at the panel's foot. |
| State | A view beside Line and Setup, for a looprail that declares [run state](glossary.md#run-state) or runs one that does, with state chips on the Line and a State part in a step's In and out. [The State view](state-view.md) describes them. |
| Setup | The named agents and [limits](glossary.md#limits) the run's design gives, with each limit's [slots](glossary.md#slot) in use and waiting, as [Setup, live](cli.md#render) says. |
| Step detail | A step's output from its log records, outputs, tokens, files and attempts, beside the step list, which shows each step's state. A shell step's whole `output.log` is a button away, while it runs and once it passed or failed. Each line of a shell step's output shows after the command whose `$ <command>` line comes before it in `output.log`, and before the next command, so every page shows the same order however late it read the file. Of what a step reads and writes, the page shows only the [run state](glossary.md#run-state) entries it references or was seen to change, in its state chips and its State part. What else the design does not say, such as the inputs and outputs a step reads and writes or its scripts, the page does not show: [`render`](cli.md#render) draws it from the file. |
| Failure bar | A row for each open failure: its step, its error on one line, the operator's state and Open. It opens the failure modal on its own for a failure the page has not seen when no other modal is open, and otherwise the failure waits in the bar for a person to open it. |
| Failure modal | Opened by a row of the failure bar. It shows the whole error and tabs for the output (with numbered lines), the session error, the agent's last reply and the explanation, the log path, the operator's column, and a decision bar at the bottom. See [When a step fails](#answering-a-failure). |
| Request modal | Opened by a request row's Open or Show, and by itself once per page when its turn comes and nothing else is open. It shows every request but a failure — a step's question, an agent's question, the operator's question, a checkpoint and a mismatch included — and is read-only, "Answer it where the run was started", when the request is answered elsewhere. |
| Theme | The light and dark switch, as on `render`'s page. |
| Controls | Pause, which reads Resume while the run is paused, and Kill, in the run bar while the run goes. Kill asks in a modal of the page, which Keep running (as Esc and the scrim) closes and Kill the run answers. The pill reads `pausing`, then `paused`. |
| Operator | With an [operator](glossary.md#operator), a line under a stop holds its latest [note](glossary.md#note) on the step, cut to 300 characters; a tap opens the whole note and the issues it saw. Everything the operator wrote is marked `operator`. |
| Ask Operator | A third button beside Line and Setup, for a run with an operator. A dot pulses on it while the operator takes a turn, and it says what the turn is for, such as "investigating build", and how many more run beside it (only the dot on a phone). Its view shows, top to bottom: the operator's state and its note on the run; Now, every turn it takes at once, since it takes questions, investigations and notes side by side, each with its live trail of thoughts, messages and tool calls and its own Stop, and a note turn on several steps with those steps, or that it is idle; Queued, the turns waiting behind them; the box to ask it a question and, once the run ended, Self-reflect, each with a one-line status until the answer comes; Past questions, newest first; and History, its other turns. Each finished turn opens to what it gave, with its transcript folded under "How the operator got there". The ask box shows nowhere else. |
| Stop | A `✕ stop` on each turn the operator takes, is starting or has queued ends that turn, or drops it, without waiting for its budget. Stop investigating in the failure modal does the same for an investigation. Once the run ended, the page's `✕ stop` aborts its own ask or Self-reflect request. The operator goes on with its next turn. A stopped question shows `stopped`, and a stopped investigation leaves its failure answerable as with no operator. |
| Operator's response | While the operator investigates a failure, a chip on the failure's row of the failure bar shows what it does now and its time, or queued, or starting. The failure modal's operator column shows what it does now, its steps so far live, its time, Watch it work and Stop investigating. The response goes in that column: what happened first, the likely cause and how sure it is, the recommendation in a box, the fix, then What it checked and How the operator got there, folded. The decision bar marks the recommended choice ★, and the row's chip names it. The fix is Run fix-`<n>`, with an editable field and Undo my edit; it posts `fix`, with the field's text when you edited it. See [a failure from question to fix to retry](operator.md#a-failure-from-question-to-fix-to-retry). |

How the controls differ from Ctrl-C:

- [Pause](glossary.md#pause) lets the running steps finish and starts no new step, `for_each` item, retry or nested step. The run stays in its process, its agent sessions live, and Resume goes on from there. Questions can still be answered.
- Kill ends the run at once: shell and MCP steps get SIGKILL, never the SIGTERM a step's [`timeout`](spec/failure.md#timeouts-and-retries) sends first, and an agent's [harness](glossary.md#harness) is killed with no grace for `session/cancel`. looprail prints `looprail: a person killed the run` on stderr and exits with the run's exit code, as [`run`](cli.md#exit-codes) gives it, with no code of its own for a kill. The run keeps its checkpoint, as Ctrl-C does, and the page shows the command that continues it.
- Ctrl-C is the graceful stop: it cancels the steps, and gives a harness five seconds to end its turn.
- A SIGKILL of looprail itself, from the OOM killer or another process, also ends its steps. Each shell command, MCP server and harness runs in a process group led by a small `sh` guard, which kills the whole group once looprail is gone. The kill reaches the process group only: a descendant that leaves the group with `setsid` or `setpgid`, such as a tool that daemonizes, is not killed, by a stop, a [timeout](spec/failure.md#timeouts-and-retries) or the guard.
- A step that runs past its [`timeout`](spec/failure.md#timeouts-and-retries) is stopped by its process group: looprail sends SIGTERM to the group, waits up to 5 seconds for the command to exit, then sends SIGKILL to what of the group is still running. The group's guard ignores the SIGTERM. The step's log records the attempt as `timed out after <duration>`, and whether SIGKILL was needed.
- The controls also work from `status --web` (see [watching a run](run-folder.md#watching-a-run)), for any run a runner runs.

The operator on the page once the run ended:

- Once the run ended, its runner is gone: an ask or a Self-reflect opens the operator on the run folder in the page's process, as [`looprail ask`](cli.md#ask) and `looprail reflect` do.
- Once a run with an operator ended, the server stays up while a page of it is open, whose events stay open after the end, and while an ask or a Self-reflect runs. With no page open, it waits two minutes for one to connect or reconnect, then exits. looprail says so on stderr, and Ctrl-C ends it at once.
- Once looprail stopped serving it, as when the process exited or was killed, the page says so in the run bar and greys out Self-reflect, the ask box and the title, with a tooltip and a note to run `looprail reflect <run folder>` or `looprail ask` instead. It does not reconnect.
- `status --web` offers the same ask, Self-reflect and Stop, and on a run that ended stays up the same way once its page connects. For a run folder an older looprail wrote, with no `events.jsonl`, it shows the notes, the operator's state, its responses and its turns read-only, and does not stay up.

## Leaving a run

The runner is in a session of its own, so leaving a front end does not signal it. What happens to the run depends on how you leave, and a run started by hand still ends with its terminal unless you say otherwise.

- At a terminal, Ctrl-C in `run --std` or `run --web` says the run is still going and asks `Should the run keep going? [y/N]`. Only `y` or `yes` keeps it.
- In the terminal UI of `run`, `q` or Ctrl-C asks on the screen, with three choices: Stay here, selected first, Leave with the run going in the background, which keeps it, or Leave and kill the run. Esc stays.
- A run kept prints the command that follows it again, such as `looprail status a-028aac4ddb2f` after the terminal UI, `--watch` after `run --std` or `--web` after `run --web`, and exits 0 while the run goes on.
- At the `[y/N]` prompt anything else kills the run, a bare Enter and 30 seconds with no answer included, as Leave and kill the run does. looprail asks the runner to kill the run, waits for it to end, and kills the runner itself 10 seconds later if it has not. The run keeps its checkpoint, as with Kill.
- A second Ctrl-C while the prompt asks stops the run, as Ctrl-C did before. In the terminal UI it leaves the question open.
- A terminal that closes, or a `run` process killed with SIGKILL, cannot ask. That counts as no answer: the runner sees the process that started it gone and stops the run itself, unless the run was kept.
- Away from a terminal, `run --std` asks nothing: the end of its stdin or a signal stops the run. `run --web` asks nothing either, and a signal stops the run.
- Leaving `status`, with `q` or Ctrl-C, `status --watch` or `status --web` never ends the run: it stops following it, and says the run goes on.
- A run goes on after its terminal only when you keep it, or started it with `run --detach`. Any other way of leaving the terminal that started it ends the run.

`run --detach` starts the runner, keeps the run, prints its run id once the run has its folder, and returns at once. The run goes on with nothing attached until it ends, and [`runs`](cli.md) lists it.

- It takes every other flag of `run` but the other mode flags, and shows nothing but the run id.
- `looprail status <run-id>` attaches to it, and [`looprail answer`](cli.md#answer) answers its questions, the operator's [question of its queued turns](operator.md#when-the-run-ends-with-turns-queued) included, which closes after 30 seconds with no answer.
- A run that needs inputs it was not given cannot get them, so `--detach` ends it, and is exit 2. Pass the inputs as the argument after the looprail.
- A file that does not load is exit 2, with the errors on stderr.
- No field is deprecated in spec 1.0.0, as [`validate`](cli.md#validate) says.

## From an agent

`looprail mcp` is the MCP server. [Installing looprail](looprail-install.md#let-an-agent-run-looprails) registers it with a harness.

- `start_looprail` answers with a run id at once, without waiting for the run. It refuses a looprail of an older spec major and names `migrate_looprail`, of the [MCP tools](../looprail/MCP.md#tools), which shows the diff and writes the files only with `write`, once you agree.
- Each run it starts is a runner, and the server attaches to it as any front end does. You can attach another, such as `looprail status <run-id>` or `status --web`, while it goes.
- Each looprail is also its own tool, [`looprail_<name>`](../looprail/MCP.md#looprail-tools).
- A client that declares them gets two [optional layers](../looprail/MCP.md#optional-layers): runs as tasks, and two HTML apps.

## Desktop notifications

On Linux, a run notifies the desktop when it needs a person, fails or ends, on by default, however it was started. Each notification says how the run was started (`started with --detach`, `--web`, `--tui` or `--std`) and names its run id, its folder and `looprail status <run id>`, but not the question or the error. Answering a question closes its notification, and only a run started with `--web` opens its page on a click. `looprail notify off`, `LOOPRAIL_NOTIFY=off` or `run --no-notify` turns them off, and with no session bus nothing is sent. [Notifications](notifications.md) covers the events, the settings and detail.

## Answering a failure

When a step fails and neither [`on_fail`](glossary.md#on_fail) nor `failover = "agent"` handles it, the run asks a person, the default [failover](glossary.md#failover). The rules are in [Failure](spec/failure.md). This section is how each front end shows the question and takes the answer.

- The question appears as `question` on `--std`, as a row of the page's failure bar and its failure modal, in the terminal UI's box, and in `get_looprail_status`.
- Every answer, from any front end, is a reply the runner takes. A failure one front end answers closes on every other that is attached.
- It holds the error, the end of a failed command's output, the path of the failed step run's log folder (see [the logs](run-folder.md#the-logs)), a `summary` and your choices.

| Answer     | Send                                                    | In the terminal or on the page |
| ---------- | ------------------------------------------------------- | ------------------------------ |
| `retry`    | `{"action": "retry", "text": "<feedback>"}`             | Retry `<step>`, or R on the page. It sends no text. |
| `skip`     | `{"action": "skip"}`                                    | Skip, or S on the page.        |
| `stop`     | `{"action": "stop"}`, or the plain text `stop`          | Stop the run. Kill, as the controls do, and Ctrl-C stop it too. |
| `feedback` | `{"action": "feedback", "text": "<what to tell it>"}`   | Feedback…, then the text, or B on the page. |
| `ask`      | `{"action": "ask", "text": "<question>"}`               | Ask the agent…, then the text, or A on the page. |
| `fix`      | `{"action": "fix"}`, with `"text"` to run an edited command or brief | Only when the [operator](glossary.md#operator) proposed a fix step. [The operator](operator.md#running-a-fix) says how each front end offers it. |

- On the page (`--web`), each open failure is a row of the failure bar at the top: its step, its error on one line, the operator's state and Open. A failure the page has not seen opens the failure modal on its own when no other modal is open, and otherwise waits in the bar for a person to open it. Answer later closes it, and the failure stays in the bar.
- The modal shows the whole error and tabs for the output, with numbered lines and the failing ones marked, the session error, the agent's last reply and the explanation, with the log's path under them. With an operator, its column sits beside them on a desktop and above them on a phone.
- Its decision bar stays in view at the bottom. The operator's recommended choice comes first, marked ★. Feedback… and Ask the agent… open a text box above the bar, which refuses to send nothing, and Ctrl+Enter sends it.
- The keys R, S, F, B and A press Retry, Skip, Run fix, Feedback and Ask when no text box has focus. Esc closes the text box, else the modal. With several failures open, the modal has a tab for each; answering one failure moves on, through the page's one queue, to the next open request in arrival order whatever its kind — a question, a checkpoint and the rest show in the request modal, another failure in the failure modal — and closes the modal when none waits.
- The terminal UI's box shows the same tabs, which ← and → switch and PgUp and PgDn scroll, the operator's work, which `x` stops, and the same choices as a list, the recommended one first, marked ★. Feedback… and Ask the agent… open a line that Enter sends. Esc answers later, and the run keeps waiting.
- The page's buttons each post `{"reply": "answer", "id", "action"}` to `reply`, which goes to the run as its answer. `status --web` offers the same modal and decision bar, and a failure one page answers closes on every other.
- With an operator, the question is sent again once it investigated, with its response attached. [The operator](operator.md#a-failure-from-question-to-fix-to-retry) covers what the response holds and what `fix` does.
- The agent's answer to an `ask` comes back in the next question's `reply`.
- If a fix, an ask or a feedback fails or times out, `session_error` says so and you are asked again. The step does not run again.
- A fix's prompt and reply go in `fix-<n>/`, and an upstream agent's summary prompt and reply in `summary-<n>/`, in the failed step's folder. An ask's or a feedback's go in `ask-<n>/` or `feedback-<n>/`, in the folder of the agent step whose session answers, or of its item, `items/<i>/`, when the session is the item's.

## Changing a step for one run

`--set` changes a step for one run without editing the file. Repeat the flag as needed.

| Form                                                                                                     | Changes                                                               |
| -------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| `--set <step> idle_limit=<limit>`                                                                        | An agent step's [`idle_limit`](spec/kinds/agent.md)                  |
| `--set <step> env.NAME=value`                                                                            | One variable of the step's `env`                                      |
| `--set @<agent> model=<model>,provider=<provider>,command=<command>,llm=<index>,config.<option>=<value>` | Pins a named agent for the whole run                                  |

Examples: `--set code idle_limit=10m`, `--set '*' idle_limit=unlimited`, `--set @coder llm=1`.

- `*` is every agent step. A step named on its own wins over `*`.
- `env.NAME` comes last in its `--set`, because the value may contain a comma. Each variable takes its own flag.
- `PATH`, `PWD` and names starting with `LOOPRAIL_` are refused.
- `model=` and `command=` on a step, on `*` or on `[operator]` fail: the named agent holds them, so set them with `--set @<agent>`.
- `llm=<index>` starts only that row of a named agent, which never switches: a usage-limit failure on it goes to failover.
- The operator runs on a named agent, so `--set '[operator]'` takes nothing: pin its agent with `--set @<agent>`.
- `--set @<agent> model=` takes a versioned Claude id, `claude-opus-5-5` or `opus-5-5`, on a claude-agent-acp row. See [named agents](spec/agents.md).
- `looprail validate --set ...` checks the sets without running anything.
- The checkpoint does not record the `--set`s, so a continue may pass different ones, and looprail writes no `env.*` value into the run folder.

### Keeping a secret out of the arguments

Any user of the machine can read a process's arguments, so a token in `--set <step> env.TOKEN=...` is not private. `--set-file <path>` reads the same sets from a JSON file instead: each key is a step, `*`, `@<agent>` or `[operator]`, and each value a list of settings, each as one `--set` takes them.

```json
{ "*": ["env.RELAY_TOKEN=..."], "code": ["env.RELAY_URL=https://relay/u/a,b"] }
```

- `run`, `doctor` and `validate` all take it, and it may be repeated.
- The file's sets apply where the flag stands among the `--set`s, a later one winning.
- Write the file readable only by you, or pass a pipe such as `--set-file /dev/fd/3`. Stdin is not taken, as it may carry the looprail or the answers.
- An error names the file and the step, never the text after `env.`.

## Limits across runs

All runs in your home share a limit per step kind, whoever started them, counted in [slots](glossary.md#slot). A looprail's own [`limits` table](glossary.md#limits), or `--limit`, also cap its run.

| Kinds                   | At once    |
| ----------------------- | ---------- |
| `agent`, [`agent-gate`](glossary.md#agent-gate) | 30 |
| `shell`, `shell-gate`   | 10 per CPU |
| `mcp`                   | 50         |
| `api`, `decision-model` | 50         |

- A step whose kind is full waits for a slot and says so on stderr. No run is refused for the number of runs.
- `--kind-limit kind=N`, repeatable, sets a kind's limit, for `run` and `mcp`.
- Slots are lock files under `~/.looprail/slots/<kind>/`, so a run that dies gives its slots back.

## Agent steps during a run

How an agent step is written is in [Agents](spec/agents.md). This section is what looprail does around the harness while it runs.

- A row whose model the harness does not offer fails to start, and the agent walks its remaining llm rows. When none starts, the step fails with `no llm row started`, naming the model and what the harness offers. No other model is asked for or offered in its place, as [confirming a new run](#confirming-a-new-run) says.
- looprail allows every tool call the harness asks about.
- The harness gets looprail's environment, with the run's [temp folder](run-folder.md#where-the-temp-folders-go) variables merged over it, then the step's `env`, then `LOOPRAIL_CURRENT_RUN_DIR`.
- Shell steps' output goes to the run's [`output.log`](run-folder.md#what-a-run-folder-holds) and, with `--std` or `--web`, to stderr. It never goes to stdout.
- A looprail step's steps are named `<looprail step>[<item>]/<step>` on stdout. Answer such a question by that name or by its id.

### Usage limits

A usage or rate limit is a `limited` turn. For a named agent with remaining llm rows, the live session closes and the next row is started, as [Agents](spec/agents.md#sessions) says. `on_fail` does not loop. Failover waits until no row remains. A pinned row (`--set @<name> llm=<index>`) and a step with no remaining row go to failover. A switch, or a held session moved off a row an earlier step exhausted, sets the step event's `session` and writes a `looprail:` line to the output and the step's log. The step's `model` shows the row the session runs on. A turn is `limited` when:

- the harness's error has the `errorKind` `rate_limit`, `overloaded`, `billing_error` or `account_on_hold`,
- its message starts with `API Error: 429` or `API Error: 529`, or
- its last line starts like a limit notice, such as `You've hit your limit`.

The last case applies to an error with no `errorKind`, and to a turn with any stop reason except `refusal`, `end_turn` included. claude-agent-acp sends a 529 with the kind `server_error`. An error that only mentions a 429, a quota or a rate limit further in is still a crash.

### Background tasks

What a step does while a background task runs is in [`agent` steps](spec/kinds/agent.md#background-tasks). On the wire:

- looprail declares the AIR `asyncTasks` capability, as `_meta.jetbrains.air` in the client capabilities. A harness that advertises it back, as claude-agent-acp does, reports what it runs in the background.
- While the step waits, the step event's `waiting` says why.
- The step's `idle_limit` is 1h by default, and may be `unlimited`.
- looprail does not declare `backgroundSubagents`. So a background subagent still holds `session/prompt` open until it settles.

### Limiting agents from outside

Two variables in looprail's own environment limit agent steps. A step's `env` can't set them. A program that starts runs can.

| Variable | Holds |
| -------- | ----- |
| `LOOPRAIL_MODELS` | A comma-separated list of the only models agent steps may use. Unset, every model is allowed. |
| `LOOPRAIL_MCP_SERVERS` | A JSON array of stdio MCP servers every agent session gets, each `{"name", "command", "args", "env"}`. |

- A step on a model that is not listed fails before its harness starts. A step that names no model gets the first on the list.
- A model a person picks must be on the list too. On a claude-agent-acp row, the list is checked against the versioned id as written, not the alias the session selects.
- A server's `env` names variables of looprail's environment to pass on, so their values stay out of the array.
