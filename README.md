# LoopRail

<img src="assets/looprails.jpg" alt="nBot Looprails" width="160" align="right">

`looprail` runs looprail files. It builds and runs with no nbot present. Install it from [looprail-install.md](docs/looprail-install.md). It was called nbot-wf, and looprails were workflows: [Upgrading from nbot-wf](docs/looprail-install.md#upgrading-from-nbot-wf) lists the old names that still work until the next release.

| Reference                           | Holds                                                                |
| ----------------------------------- | -------------------------------------------------------------------- |
| [docs/spec/](docs/spec/README.md)   | The looprail file format, a page per subject, kind and rule group    |
| [MCP.md](looprail/MCP.md)           | The MCP server: tools, arguments, states and resources               |
| [PROTOCOL.md](looprail/PROTOCOL.md) | The `--std` line protocol: events, replies and fields                |

All three are generated from the code. With this guide they are one page you can send, `docs/looprail.html`.

## Summary

A skill is a file of instructions an agent reads and tries to follow. On a long task the model then decides the order, which checks count, and can quietly skip one. looprail takes that structure out of the prompt and puts it in a looprail file that a program runs.

- **The file decides the order.** What runs first, which command must pass, what a gate accepts, how many times a fix may loop, and when a person is asked.
- **Agents do the judgment.** Writing the code, reviewing it, deciding what a finding means.
- **One file, four ways to run it.** By hand in a terminal or a browser, from a program over JSON lines, or from an agent through MCP tools.
- **A run can stop and go on.** It records what finished, so an interrupted run continues where it stopped.

| To                               | Use                                                                                                               |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| Run a looprail and watch it      | `looprail run tidy.toml`                                                                                          |
| Watch and answer it in a browser | `looprail run --web tidy.toml`                                                                                    |
| Check a file without running it  | `looprail validate tidy.toml`                                                                                     |
| Let an agent run looprails       | `looprail install`, then the [MCP tools](looprail/MCP.md#tools)                                                   |
| Run and watch looprails in pi    | `looprail install` writes the [pi extension](looprail/internal/install/pi/): `/looprail` and live progress        |
| Watch runs in Claude Code        | `looprail install` adds a status line and a progress hook ([install guide](docs/looprail-install.md#claude-code)) |
| Drive a run from a program       | `looprail run --std`, the [stdio protocol](looprail/PROTOCOL.md)                                                  |
| Write a looprail                 | The [file format](docs/spec/README.md), or `looprail spec`                                                        |

## How a looprail runs

The looprail file drives the run. Nothing else decides what happens next.

- **Inputs.** The file declares the inputs it takes, each typed and checked. A run asks for any it was not given, and checks each one before anything runs.
- **Steps.** Each step has a kind, listed below. `needs` names the steps it waits for, so the order comes from `needs`, not from where a step sits in the file. A step starts once the steps it needs have passed.
- **Outputs.** A step can declare typed outputs, such as a string or a list of findings. Later steps read them in templates, in `when`, and in `for_each`, which runs a step once per list item.
- **Gates.** A gate passes or rejects. A rejected agent gate can send the run back to an earlier step with `on_fail`, up to `max_loops` times.
- **Failure.** When a step fails, the run asks a person, with the error, the end of a failed command's output, the path of its log and the choices `retry`, `skip` and `stop` as fields of the question (`question` on `--std`, the page's request, `get_looprail_status`), so a front end can show them and answer with `{"action": "skip"}`. `retry` (Retry Step on the page) runs the step again. The page and the terminal send it with no text; over `--std` and MCP, `{"action": "retry", "text": "<feedback>"}` gives an agent step the error and the feedback in its prompt, and any other step runs as it is, after the fix described below. If it fails again the person is asked again. A step allows 3 retries per loop, or its `max_retries` (see [Failure](docs/spec/failure.md)), then offers only `skip` and `stop`, with `ask` when it was offered; `loops` does not count them. Each retry and its feedback show in the step events (`retry`, `feedback`), in `get_looprail_status`'s step list and in the page's attempts. Only an explicit `skip` goes on: an answer that names no offered action is refused with a line on the run's output and the question asked again, though a plain text `stop` still stops. With `failover = "agent"` it starts a new agent session, with the failure in its brief.
- **Failure summary.** Before it asks, looprail fills the question's `summary` field without starting a new session. A failure from a usage, rate or billing limit, or an account on hold, gets a fixed sentence and no prompt. A failed agent or agent-gate step asks its own session, before its harness closes. Any other step asks, in place, the live session of the nearest agent step it `needs`, directly or through other steps: a named agent's session the run keeps for its `lifetime`. Either way the agent is asked for at most four sentences on what failed and the likely cause. With no live session, as after an inline agent, whose session closes with its step, or with no agent upstream, there is no summary, and neither is there one for a failure that `on_fail` sends back or `failover = "agent"` takes over, a gate rejection sent ahead, or an agent turn that ran past its `idle_limit`. The prompt has 10 seconds: one that fails or takes longer makes the summary `could not generate summary`, and the run goes on. It is saved as `failure-summary.md` in the step's folder (an upstream prompt's prompt, reply and `harness.log` go in `summary-<n>/` under it, and its tokens count on that agent step), and `get_looprail_status`, the `--std` question event and the page's request carry it. Every front end shows it as it is as the failure's explanation, `could not generate summary` included, and shows none when the field is absent. A retry passes it to the agent step it runs again.
- **Talking to a gate's agent, and a fix before a retry.** When a gate fails and the named agent of its `on_fail` target, or the gate's own named agent, still has a live session, the question also offers `feedback` (while retries are left) and `ask`. `{"action": "feedback", "text": "<what to tell it>"}` (`feedback: <text>` in the terminal) prompts that session with the error and `A person reviewed the failure and says: <text>`, then runs the gate again, spending a retry. `{"action": "ask", "text": "<question>"}` (`ask: <text>` in the terminal) prompts the same session with the error and the question, or asks why it failed when text is empty, and asks the person again with its answer in the question's `reply` field; it spends no retry and may be repeated. Neither starts a new session. On a step that is not an agent step, `retry` with feedback first prompts the live session of the nearest agent step it `needs`, in place, to change what the step needs in its working directory (its prompt and reply go in `fix-<n>/`), told the feedback, and then runs the step again; with no live session, or no feedback, the step runs again as it is, and an agent step gets the feedback in its own prompt instead. A fix's tokens count on the agent step and its changes on the failed step. A fix has 30 minutes, as does an ask or feedback: one that fails or times out is reported in the question's `session_error`, the question is asked again, and the step does not run again. `get_looprail_status`, the `--std` question event, the page's failure modal and nbot's failure card show the reply and the session error. The page's failure modal has one text box for Feedback and Ask, addressed to the agent that did the work; a question that offers neither has no text box.
- **Checkpoints.** After each unit of work the run records what finished, so an interrupted run continues where it stopped.

| Kind             | What it does                                                                                       |
| ---------------- | -------------------------------------------------------------------------------------------------- |
| `agent`          | Sends its brief to an agent over ACP. Its outputs are the JSON the agent's last message ends with. |
| `shell`          | Runs commands through `sh -c`, and fails at the first that exits non-zero.                         |
| `agent-gate`     | An agent that judges and changes nothing. It passes when its verdict equals `accept`.              |
| `shell-gate`     | Runs commands, and passes when every exit code is one the file accepts.                            |
| `human`          | Asks a person a question, offering its `choices` if it has any, and waits for the answer.          |
| `decision-model` | Not built yet: it always fails.                                                                    |
| `api`            | Sends one HTTP request. Its outputs come from the response, its token from `{{ env.<NAME> }}`.     |
| `mcp`            | Calls one tool on an MCP server, over HTTP or stdio, with its token from `{{ env.<NAME> }}`.       |

A complete looprail is one TOML file. This one formats a folder, then has an agent check the result. Its brief, `briefs/check.md`, is the prompt the agent gets. It holds the same `{{ }}` references as any other template, and asks for a verdict of `clean` or `dirty`.

```toml
name = "tidy"
description = "Formats a folder, then has an agent check the result."

[inputs.static]
target = { type = "string", description = "The folder to tidy.", min_length = 1 }

[[step.format]]
kind = "shell"
description = "Runs the formatter over the folder."
run = ["gofmt -w {{ inputs.target }}"]

[[step.check]]
kind = "agent-gate"
description = "An agent reads the change and accepts it when it is clean."
needs = ["format"]
agent = { command = ["claude-agent-acp"], model = "sonnet" }
brief = "briefs/check.md"
accept = "clean"
```

An agent names its harness one of two ways ([the agents page of the spec](docs/spec/agents.md)):

| In the file                                 | Meaning                                                                                                    |
| ------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| `agent = { provider = "grok", ... }`        | A built-in harness by name: `claude`, `codex`, `grok`, `goose` or `pi`. Use it instead of `command`.        |
| `[harnesses.<name>]` with `command = [...]` | Adds a harness a `provider` may name, or overrides the built-in one of that name in this file.              |

The `[config]` table holds settings for the whole file, all off when it is left out. Its one key is `enable_nix`, which runs the looprail inside [the Nix dev shell](#the-nix-dev-shell) of the directory it starts in.

## Ways to run one

Every mode runs the same file through the same code. What differs is who answers its questions.

| Mode     | Command                                                 | Who answers                                                                                                                                                                                              | Use it for                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| -------- | ------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Terminal | `looprail run tidy.toml`                                | You. It asks for missing inputs first, then questions appear under a live list of steps.                                                                                                                 | Running a looprail by hand and watching it.                                                                                                                                                                                                                                                                                                                                                                                                                      |
| Browser  | `looprail run --web tidy.toml`                          | You, on the page it opens. Forms for inputs, questions and checkpoints precede the activity overview; Graph holds the step list, the graph and the picked step together, and a failure opens in a modal. | Running a looprail by hand with the graph, the outline and each step's panel in view, or with no terminal at hand.                                                                                                                                                                                                                                                                                                                                               |
| Program  | `looprail run --std tidy.toml`                          | The program. Events are JSON lines on stdout, and replies are JSON lines on stdin.                                                                                                                       | A program that drives runs. nbot runs its looprails this way.                                                                                                                                                                                                                                                                                                                                                                                                    |
| Agent    | `looprail mcp`                                          | The agent, through the MCP tools.                                                                                                                                                                        | An agent that starts, watches, answers, cancels and resumes runs. `start_looprail` returns at once with a run id, and the run goes on in the background. Each looprail is also a tool of its own, `looprail_<name>` ([MCP.md](looprail/MCP.md#looprail-tools)). A client that declares MCP Tasks gets each run as a task whose id is the run id, and one that declares MCP Apps gets a runs app and a live run view ([MCP.md](looprail/MCP.md#optional-layers)). |
| Check    | `looprail validate`, `looprail doctor`, `looprail list` | Nobody. Nothing runs.                                                                                                                                                                                    | Finding errors before a run. `doctor` also starts each harness and model the file names.                                                                                                                                                                                                                                                                                                                                                                         |

`looprail mcp` has two optional layers, each only for a client that declares it in its capabilities; a client that declares neither sees the same tools and text resources as before ([MCP.md](looprail/MCP.md#optional-layers)):

- **Tasks** (`capabilities.tasks` or the extension `io.modelcontextprotocol/tasks`): each run is a task whose `taskId` is its `run_id`, never reused and kept across a resume. `tasks/list`, `tasks/get` (the run with its inputs and last events), `tasks/cancel` (the same path as `cancel_looprail`, so the checkpoint stays) and `tasks/result` answer, and `notifications/tasks/status` comes once per state a run enters. `awaiting_inputs` and `needs_input` are `input_required`, `running` is `working`, `passed` is `completed`, `failed` is `failed`, `cancelled` is `cancelled`, and `interrupted` is `failed` with `_meta."looprail/retryable"` true.
- **Apps** (the extension `io.modelcontextprotocol/ui`): two HTML apps beside the text resources, `ui://looprail/runs` (the looprails and runs) and `ui://looprail/run` (one run live, with start, answer, cancel and resume). They call the same tools, so `nbot://looprails/spec` and `nbot://looprails/guide` and their tool twins return the same text as for any client.

## Commands

```
looprail run [--std | --web [--addr address]] [--continue [--force] [--redo step]... | --fresh] [--limit key=N]... [--kind-limit kind=N]... [--set step|*|@agent key=V,...]... [--dir path] [looprail] [inputs-json]
looprail doctor [--json] [--set step|*|@agent key=V,...]... [looprail]
looprail validate [--json] [--set step|@agent key=V,...]... looprail
looprail render [--raw | --out file] [looprail|folder]
looprail list [--json] [--dir path] [--global]
looprail status [--json | --watch | --web [--addr address]] [--project path] [--dir] <run folder | run id>
looprail runs [--json] [--dir path]
looprail runs resume [--std] [--force] [--redo step]... [--dir path] [run]
looprail mcp [--dir path] [--global] [--kind-limit kind=N]...
looprail install [--json] [--dir path] [--global]
looprail statusline
looprail hook post-tool-use
looprail spec [<page> | --all | --json]
looprail version
```

`looprail help <command>` (or `--help`) lists a command's flags. Flags and the two `run` arguments can come in any order. One argument that starts with `{` is the inputs, and the looprail is read from stdin. `-` also means stdin. A looprail argument with no folder and no `.toml` or `.json` ending, such as `looprail run checks`, is a name when no file of that name is in the working directory: it runs the looprail with that file name or `name` from the project's `.agents/looprails` or the home's. When both have one, `run` asks which; `--std` fails at once instead. A looprail read from stdin uses up stdin, so in `--std` mode nothing can answer a question.

When the file sets `enable_nix = true` under `[config]`, `run` and `runs resume` go on inside the Nix dev shell of the directory they work in, entered once before any step. See [The Nix dev shell](#the-nix-dev-shell).

| Exit | `run`                                                             | `validate`                                 | `doctor`                              | Other                                                                |
| ---- | ----------------------------------------------------------------- | ------------------------------------------ | ------------------------------------- | -------------------------------------------------------------------- |
| 0    | Every step passed or was skipped.                                 | The file and every file it runs are valid. | Every harness and model checked out.  | Done.                                                                |
| 1    | A step failed and the file sent it nowhere else.                  |                                            | A harness or model failed.            |                                                                      |
| 2    | The invocation or the file was wrong, or the run could not start. | The file or a file it runs is not valid.   | The invocation or the file was wrong. | The invocation was wrong, or a folder that exists could not be read. |

`mcp` exits 0 when stdin ends, 1 when the session fails, and 2 when the invocation is wrong. Its `--kind-limit` caps, per step kind, the steps running at once across every run in your home, and a run it started stops on its own soon after the server dies ([MCP.md](looprail/MCP.md)). `install` exits 0 when every file was written or already right, 1 when a file could not be merged, and 2 when the invocation is wrong. It writes for Grok only when `grok` is on `PATH` or its folder (`$GROK_HOME` or `~/.grok/`) exists, for pi, including the pi extension, only when pi is on `PATH` or its agent folder (`$PI_CODING_AGENT_DIR` or `~/.pi/agent/`) exists, and puts Codex's and Grok's global configs under `$CODEX_HOME` and `$GROK_HOME` when they are set (see [the install guide](docs/looprail-install.md#let-an-agent-run-looprails)).

`spec` prints the looprail file format:

| Call | Prints |
| ---- | ------ |
| `spec` | The index, which says what a looprail is and names every page. |
| `spec <page>` | That page, such as `kinds/api`. |
| `spec --all` | Every page as one document. |
| `spec --json` | The format as a JSON Schema. |

It exits 0 on success, 2 for a page that does not exist (the error names the pages) or a wrong invocation, and 1 when it cannot print. The MCP tool `get_looprail_file_spec` serves the same pages.

Every step counts against its kind's limit, which every run in your home shares, whichever terminal, server or nbot started it: at most 30 agent steps (`agent`, `agent-gate`), 10 shell steps per CPU (`shell`, `shell-gate`), 50 `mcp` steps and 50 API calls (`api`, `decision-model`) run at once. A step whose kind is full waits for a free slot and says so on stderr; nothing refuses a run for how many runs there are. `run --kind-limit kind=N` (repeatable) sets a kind's limit for that run, and a looprail's own `[limits]` (or `--limit`) cap the run on its own beside it. The slots are lock files under `~/.looprail/slots/<kind>/`, so a run that dies gives its slots back.

`render` draws a looprail, and every looprail it runs, as one self-contained HTML page: its CSS and its one script are inline, so it opens with no network. The page has an outline of every step, nested under the looprail step that runs it, the steps as a graph that runs left to right, and a panel for the step you pick. The panel shows the step's description, what it reads (inputs and other steps' outputs, each with its type and description), what it writes and which steps use each output, its `needs`, `when`, `for_each` and `on_fail`, for a step with a `brief` the brief's path and its whole text, its `{{ }}` references shown as written rather than resolved, and for a looprail step the looprail it runs and where each of that looprail's inputs comes from. The page has two views, Overview and Graph. Graph shows the step list, with its search and status filter, in a panel on the left of the graph, which Hide steps hides and the page remembers hiding; on a phone the list is a drawer over the graph. A step picked from the list, or with Step view, opens its detail in the column on the right of the graph, under it on a phone, and Back returns to the graph with the filters kept. The graph is fitted and centred, with zoom, selection focus and parent controls. A looprail step starts closed, as a small box with a looprail icon in its corner: the icon opens the block's graph inside it, and then closes it. Each kind of step has its own icon, in the graph, the outline, the legend and the cards. The graph starts with an `inputs` node, with its own icon, that carries the looprail's inputs, derived inputs and limits and feeds the steps that need nothing; it shows only when the looprail takes inputs, has derived inputs or has limits, and it is not a step, so the step total leaves it out. A step with a `for_each` is drawn as a nested box, marked with a for-loop icon beside its kind. Clicking a box selects it, and Step view opens the selected step. A graph too wide for its box wraps its columns into rows that read left to right, then top to bottom, and an open looprail step's graph wraps inside it. The address names the step, so a link opens it. Without JavaScript the page shows every step's card in that order.

Given a folder, `render` draws every looprail file in it (its `.toml` and `.json` files, not those of its subfolders, as `list` finds them) on one page, a file that only another's looprail step runs included. The page opens on an index of the looprails, with each one's description, path, step count and kinds, and a picker in the header moves between them. A looprail step whose looprail is in the folder links to that looprail's own view, and a looprail's overview says which looprail steps run it. A file that does not load is listed in the index with its errors, which also go to stderr, and the others still render: the exit is 0 when at least one looprail rendered, and 2 when none did or the folder holds no looprail file. The page is named after the folder in the temp dir. With no argument, `render` draws the `.agents/looprails` folder of the current directory, and exits 2 when there is none.

| Flags          | What it does                                                                                                                                                                                                                   |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| none           | Writes `looprail-<name>-*.html` to the temp dir, prints its path and opens it with `$BROWSER`, else `xdg-open` (Linux, with a display) or `open` (macOS). If none opens, serves it on `http://127.0.0.1:<port>/` until Ctrl-C. |
| `--raw`        | Prints the page to stdout. Writes and opens nothing.                                                                                                                                                                           |
| `--out <file>` | Writes the page to the file. Opens nothing.                                                                                                                                                                                    |

`--raw` and `--out` together are exit 2. A file that does not load prints validate's errors on stderr and exits 2, before anything is written.

`looprail version` prints `YYYY.MM.DD-HHMMSS-<short commit>`. A plain `go build` prints `dev`.

## A run

`run` without `--std` or `--web` is the terminal UI. It needs a terminal on stdin and stdout, and a looprail file, and exits 2 otherwise. It runs the same code as `--std` and `--web`.

Before any step it asks for each static input the command line did not give, or gave wrong. A wrong value is asked again. Nothing runs until they check out.

When the run folder holds a checkpoint and you passed neither `--continue` nor `--fresh`, it asks whether to continue. The title line names the looprail file, the run's tokens, what its agents changed and read (`changes: +12 -3, 4 files read`: the lines their edits added and removed, counted from their tool calls rather than git, and the distinct files they read) and, at the right edge, looprail's version. The step list redraws as the run goes: status, elapsed time, model, tokens, a link to the brief, and one-line summaries of the input and output. A pane under everything follows the running step heard from last: an agent's last ten lines of thinking and of what it says, or a shell step's command and the last ten lines it wrote. While no step runs it shows the last ten lines the run itself wrote. A question shows at the bottom. A run where every step passed or was skipped ends with a table of the steps' outputs and a green SUCCESSFULLY FINISHED banner. Ctrl-C stops the run and, when a checkpoint was kept, prints the command that continues it.

`runs` lists the run folders in the runs folder (`LOOPRAIL_RUN_DIR`, below), newest first. `runs resume` continues one that has a checkpoint. Name the run, or a prefix of it. With no name, and a terminal, it asks you to pick.

### In a browser

`run --web` drives the run from a page in the browser instead of the terminal. It takes the same flags and arguments as `run`, needs no terminal, and `--web` with `--std` is exit 2. It serves on a free port of `127.0.0.1`; `--addr` picks another loopback address or port (`8080`, `:8080`, `localhost:8080` or `[::1]:8080`), and an address that is not loopback is exit 2. Once the looprail loads, it prints the page's address on stderr and opens it as `render` does, with `$BROWSER`, else `xdg-open` or `open`; when none opens it says so and keeps serving, so you can open the address yourself. Commands' output goes to stderr, as with `--std`.

The page's title shows the looprail's name, the absolute path of its file, and, once the run knows them, the absolute paths of its run folder and the checkpoint in it. Every looprail file, brief and checkpoint path on the page is absolute. The paths in a step's Files list are the exception: they stay relative to the step's working directory, as described below. The page opens on Graph with Follow live on, which follows the work without taking you out of Overview or a step's detail once you go there. Overview has concurrent questions first, then the executions grouped by their top looprail step (a wave of `wave-tickets`, say), each group with its counts and its work under Needs your input, Running now, Unresolved failures, Waiting and Completed. Groups with open work start expanded and finished ones collapsed, and a group you open or close stays so across updates. Graph's step list groups executions by their wave, parallel item and nested run, with status counts, search and filters for running, waiting, failed and needs-input work. Waiting reasons are shown only when supplied by the runtime. A step's detail opens in the column on the right of the graph, or under it on a phone. Its Back action returns to the graph with the filters kept, and the browser's Back from there leaves the graph. Existing `#step-w.ci` links still open the static step; execution and attempt links include their full parent path. Technical configuration is expandable, and each recorded attempt has its own output, labelled a retry when it failed and the step ran again (with the feedback of the person who asked for it, when a person did), or a loop iteration when it passed and a loop ran it again. A step reset while it was running keeps one attempt. A step or item keeps its first attempt and its latest four, and says how many it no longer keeps between them. A step that passes after a retry is marked recovered. Attempt history begins with the events available to this web follower; it cannot reconstruct earlier output absent from its event stream.

Live updates preserve the selected step and question drafts, including reconnect snapshots. A collapsible Trail panel lists the last 10 lines any step wrote, thought or said, newest at the bottom; it is part of the reconnect snapshot, and the page remembers whether it was open or closed. Use Jump to active to navigate once, or enable Follow live to move with activity. The connection label shows disconnected state and the age of the last data event. Questions remain individually answerable with their execution context; a step's detail shows its own questions and links each other open question of the run. On desktop, the arrow keys or `j` and `k` step through the steps, `Esc` goes back to the graph and `/` filters, as the line under the detail says. In Graph, running steps glow green and the edges into them flow; a box that several executions ran through, such as a step inside a wave's items, is drawn as a small deck with their count above it. A `for_each` box holds one box per item the run has reached, each labelled with the item's `each` value as JSON, and each item's box opens a card of its own. Each box lists the inputs its step reads with the values its run got; when a looprail step's items got different values, it shows how many, and hovering the line lists them. A step's detail and its deck cards start with its status line, then Inputs (the values it reads: inputs and other steps' outputs, at every depth, and for a looprail step the inputs each of its runs got), Outputs, Tokens and Files (how many it read, wrote and executed, then the paths it read and wrote, relative to its working directory when inside it, and the commands it ran, each list its first 200 with how many more it left out); the feed, the attempts and the technical rows follow. Clicking a failed box, or Answer the failure on a failure the run asks about, opens a modal with the step, its whole error, the failure's explanation (its `summary`, left out when there is none) the agent's reply to the last ask and a failed session's error, and a button for each choice: Continue and Stop the run, posted as the text answers `continue` and `stop`, or the choices the request carries (Retry Step, Skip, Stop, and Feedback and Ask when it offers them), each posted as `{"id", "action"}`. Feedback and Ask share a text box addressed to the agent that did the work and post its text with the action; the other choices post no text. Beside the graph sit the run's questions and Running now, which lists every agent, shell and other unit running or waiting for an answer, each with its latest line. Clicking a box, or a unit in that list, deals the box's executions as a deck of cards: the arrows, the keyboard's arrow keys or a swipe flip through them, and each card streams that execution's thinking, messages, shell output, tool calls, decisions (a gate's verdict, a skip, a failure, a loop going round again) and the files it wrote or read, with its tokens, tool calls and files edited and read. Follow live in Graph opens the looprail steps that hold what runs, zooms to it and keeps the deck on a running execution. Token and change totals remain in the run header.

What the run asks shows at the top of the page, above the activity overview and in every view, each naming and linking the step that asks: the form for the static inputs that are missing or wrong, with each field's type, description and errors; a question from a human step or an agent; whether to continue from a checkpoint; and whether to go on from a checkpoint that no longer matches. More than one can be open at once. An answer posts back to the server and the run goes on. The page's address holds a random token, and the server answers only on its loopback address and refuses a post from another site, so only a page on this machine that knows the address can answer.

A page opened or reloaded mid-run gets the whole state first, then each change as it happens (server-sent events). When the run ends, the page says it is over, with the exit and, after Ctrl-C, the command that continues the run; looprail waits up to five seconds for the open pages to get that last event, then exits with the run's exit code. Ctrl-C stops the run and keeps its checkpoint, as in the terminal.

`status --web <run folder | run id>` serves the same page for a run started elsewhere, such as through `looprail mcp`, with `--addr` as above. It reads the run folder and its looprail steps' folders about once a second, so a page gets every step change from the start, but not the live lines, which the run folder does not keep. It never answers: a question shows as a line under the step that asks, to answer where the run was started. It exits as `status --watch` does, and Ctrl-C stops following, never the run. `--web` with `--json` or `--watch` is exit 2.

## Checkpoints

`checkpoint.json` records the looprail's hash, the hashes of the files and briefs it runs, the static inputs, and for each step what finished. It is replaced after each unit of work.

- `--continue` skips what the checkpoint marks finished. A step in flight runs again from where it stopped. An agent step starts a new session.
- `--force`, with `--continue`, continues even when the looprail, a brief or the inputs differ. It prints what differed. Without `--force` a difference is exit 2, before any step.
- `--fresh` starts from the first step and moves the old record into `previous/`.
- `--redo <step>`, with `--continue`, runs that step again and every step that needs it. The rest of the checkpoint stands.
- A run that passes removes its checkpoint. A run that is interrupted keeps the work it finished.

`--continue` and `--fresh` cannot be passed together.

## Changing a step for one run

`--set <step> model=<model>,command=<command>,idle_limit=<limit>` changes an agent step's harness, model or [`idle_limit`](docs/spec/kinds/agent.md) for this run, without editing the file: `--set code idle_limit=10m`, or `--set '*' idle_limit=unlimited`. `--set <step> env.NAME=value` sets one variable of its `env`. Repeat the flag. `*` is every agent step. A step named on its own wins over `*`.

A command with a space in an argument is a JSON array: `command=["my agent","--flag"]`. `env.NAME` comes last in its `--set`, because the value may contain a comma, and each variable takes its own flag. `PATH`, `PWD` and names starting with `NBOT_LR_` are refused.

`--set @<agent> model=<model>,provider=<provider>,command=<command>,llm=<index>,config.<option>=<value>` pins a named agent for the whole run, as `--set @coder llm=1`. A step that names a named agent takes no `model` or `command` of its own. `looprail validate --set ...` checks the sets against the file without running it.

The checkpoint does not record the `--set`s, so a continue may pass different ones. looprail writes no `env.*` value into the run folder.

## Shell and agent steps

An agent step either writes its harness inline, `agent = { command = [...], model = "..." }`, or names a named agent, `agent = { name = "coder" }`. A named agent is an `[agents.<name>]` table with a required `lifetime` (`step`, `item` or `run`: how long its session lives) and a required `llm` list of the models it may run on, and `[harnesses.<name>]` adds an ACP harness its `provider` may name. A step starts its named agent on the first `llm` row whose harness starts and takes the row's `config`, and a session the run keeps for the agent's `lifetime` takes the prompts of every step it covers. [The agents page of the spec](docs/spec/agents.md#named-agents) has every field, and [its rules page](docs/spec/rules/agents.md) every load rule, and [`testdata/code-loop`](looprail/internal/cli/testdata/code-loop/code-loop.toml) is a coding loop written with them.

Each `run` entry of a shell step runs through `sh -c`, with stdin closed. Its output goes to the run folder and, with `--std` or `--web`, to stderr. Never to stdout. `$NBOT_LR_OUTPUTS` names the step's outputs file and `$NBOT_LR_RUN_DIR` the run folder. Both are in [Outputs](docs/spec/outputs.md).

An agent step starts the argv of `agent.command`, or of `agent.provider` resolved to one: the file's `[harnesses.<name>]` first, then a built-in harness (`claude`, `codex`, `grok`, `goose`, `pi`). A `command` set as well wins. The step's agent limit is `agent.<command[0]>`, so `provider = "grok"` counts against `agent.grok`; see the 'Agent fields' and 'Harness fields' tables of [the agents page](docs/spec/agents.md). The step speaks ACP and applies `agent.model`. A model the harness does not offer is not a failure yet: the step asks a person which model to use, as an ordinary question. looprail allows every tool call the harness asks about. A usage or rate limit fails the step with the outcome `limited`: `on_fail` does not loop on it, and the step goes to its failover. The turn is `limited` when the harness's error carries the `errorKind` `rate_limit`, `overloaded`, `billing_error` or `account_on_hold`, or its message starts with `API Error: 429` or `API Error: 529` (Claude Code's message once it gives up retrying, which claude-agent-acp sends a 529 as with the kind `server_error`). An error with no `errorKind`, or a turn of any stop reason other than `refusal`, `end_turn` included, is `limited` too when its last line starts as a limit notice does, such as `You've hit your limit`. These checks look only at the start of the message or line, so an error that merely mentions a 429, a quota or a rate limit is still a crash.

looprail declares the AIR `asyncTasks` capability (`_meta.jetbrains.air` in the client capabilities), and a harness that advertises it back, as claude-agent-acp does, reports the commands and monitors it runs in the background. Its turn can end with `end_turn` while one still runs ("I'll wait for the background notification."), and when the task ends, its notification starts a turn of the agent's own, with no prompt open. The step does not end there: it goes on while any task or such turn is live, a moment longer when one just ended, and takes the JSON from the last message the agent wrote. While it waits, the step event's `waiting`, the status line, the live page and `--std`'s stderr say for what, as in "waiting for 2 background tasks: nbot-dev test affected, sleep 60". A wait that goes the step's `idle_limit` (1h unless the file or `--set` says otherwise, or `unlimited`) with no update from the harness fails the step, naming the tasks, and the step goes to its failover. A turn that ends without the JSON when nothing is live fails as before, and is never prompted again; with a harness that reports no background tasks, the error says so. looprail does not declare `backgroundSubagents`, so a background subagent still holds `session/prompt` open until it settles.

The harness gets looprail's environment, with the step's `env` merged over it, then `NBOT_LR_RUN_DIR`. Each run of an agent step writes `prompt.md`, `reply.md`, `usage.json` and `harness.log` into its unit folder. A step whose harness reported background tasks also writes `tasks.jsonl`, one task update per line with the time it came.

Two variables in looprail's own environment limit what agent steps get. A step's `env` can't set them, since names starting with `NBOT_LR_` are refused there. nbot sets both for a cron job's run.

- `NBOT_LR_MODELS` is a comma-separated list of the only models agent steps may use. A step on another model fails before its harness starts, and a step that names no model gets the first. A model a person picks when the harness doesn't offer one must be on the list too. Unset, every model is allowed.
- `NBOT_LR_MCP_SERVERS` is a JSON array of stdio MCP servers every agent session gets, each `{"name", "command", "args", "env"}`. `env` names variables of looprail's environment the server is given, so their values stay out of the array.

A looprail step's looprail gets its own run folder. On stdout its steps are named `<looprail step>[<item>]/<step>`. Answer such a question by that name, or by its id.

### The Nix dev shell

```toml
[config]
enable_nix = true
```

With `enable_nix` on, the whole run happens inside the Nix dev shell of the directory it started in, so every step, agent and child run has that shell's tools. It is off when unset. [The file page of the spec](docs/spec/file.md#the-nix-dev-shell) says the same.

- **When it enters.** `looprail run` enters the shell before any step, when no Nix shell is active. So do the runs `runs resume` and the MCP server start, since both go through `run`; `runs resume` works from the run's project directory. Only the file given to `run` counts: `enable_nix` in the file of a `looprail` step has no effect.
- **Which shell.** `run` looks for `flake.nix` and then `shell.nix`, in the directory it was invoked from and nowhere else. Parent directories are not searched, and neither the looprail file's folder nor `--dir` changes where it looks. A `flake.nix` runs the command through `nix develop <dir> -c`, and otherwise a `shell.nix` runs it through `nix-shell <dir>/shell.nix --run`. A directory with a `flake.nix` needs `nix`, even when `nix-shell` is installed and a `shell.nix` sits beside it.
- **No nesting.** When `IN_NIX_SHELL` is set, to any value, the run carries on where it is, and looks for neither the shell files nor the tools. The entered shell sets it, so the run enters only once.
- **What it costs.** `run` replaces itself with the same command inside the shell, so its process, streams and exit code stay the run's. Nix evaluates the shell, and builds it if it is not built yet, once before the first step. No step pays for it again.

When the shell cannot be entered, `run` prints one of these on stderr and exits 2 before any step, where `<dir>` is the absolute path of the directory:

- `Missing Nix installation but enable_nix is on`: the tool the shell file needs is not on `PATH`, `nix` for a `flake.nix` or `nix-shell` for a `shell.nix`.
- `enable_nix is on but <dir> has neither a flake.nix nor a shell.nix`: the directory has no shell file.
- `enable_nix is on but <dir> could not be checked for a Nix shell: <reason>`: looking for a shell file failed, as on a symlink loop.
- `looprail: enable_nix is on and the looprail cannot be read again inside the Nix shell; pass a regular file, or start the run inside the shell`: the looprail came from stdin or a pipe, and entering the shell runs the command again.
- `looprail: entering the Nix shell: <reason>`: the shell's command could not be started.

[`looprail doctor`](#doctor) shows whether `nix` and `nix-shell` are on `PATH`.

## validate and list

`validate <looprail>` loads the file and every file its looprail steps run, and lists every error. Nothing runs. `--set` (steps and `@agent`) is applied as in `run` and checked against the file, without running it; errors from the sets are listed too and exit 2. Each error names the field. `--json` prints the same errors, each with `field`, `message` and the `rule` it breaks, as [the load rules](docs/spec/rules/README.md) list them. Exit 0 when the file is valid, 2 otherwise.

`list` shows the looprails in `<dir>/.agents/looprails` and in `~/.agents/looprails`. `--global` shows only the global ones. A file that does not load is listed with its errors, and the command still exits 0. A name that more than one file has is a clash, and the list says so. `--json` gives the same, with each input in the shape of a `--std` inputs field.

## doctor

`doctor <looprail>` validates the file, applies any `--set`, then starts each harness and model the file names and checks the model is offered. It runs no step. Exit 1 when a line fails.

With no looprail it checks the five built-in providers: `claude-agent-acp`, `codex-acp`, `grok agent stdio`, `goose acp` and `pi-acp`. A known harness that is not installed is not a failure. One that is installed and does not start is.

Either way it also says whether `nix` and `nix-shell`, the tools of [`enable_nix`](#the-nix-dev-shell), are on `PATH`. This is information only: a missing tool never fails `doctor`, whether the file sets `enable_nix` or not.

`--json` prints the same checks as one object, including the models a step could switch to. With a looprail, its `harnesses` list the built-in providers, then each harness the file names: the steps' commands and its `[harnesses]`. Its `nix` list holds one entry per tool, with `tool`, `found` and, when found, `path`. A field may be added later. None is renamed or removed, and an empty array is `[]`, never `null`.

## Run folder

`LOOPRAIL_RUN_DIR` names the runs folder. Unset or empty, it is `.tmp/agents/looprail/runs`, relative to the working directory. New run folders go straight under it, as `<LOOPRAIL_RUN_DIR>/<looprail file name>-<hash>`, the hash also of the working directory, and `run`, `runs`, `runs resume`, `status` by run id, `statusline`, `hook post-tool-use`, `mcp` and the pi extension look for runs there. A relative value is relative to the working directory. Every project then shares the folder, so `runs` and `statusline` show the runs of all of them, and `runs resume` and `status --web` find a run's project from the folder its `state.json` records, from any directory. An `mcp` server lists only its own project's interrupted runs there, and a global one (`--global`) lists them all, each resumed in the project it started in.

| Path                   | Holds                                                                                                               |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------- |
| `state.json`           | The looprail, the folder it started in, its hash, the inputs, and every step's status. Replaced after every change. |
| `events.jsonl`         | Every step event, question and answer, with its time.                                                               |
| `steps/<step>/<loop>/` | That run of the step: logs and outputs.                                                                             |
| `checkpoint.json`      | What finished, for `--continue`.                                                                                    |
| `previous/<started>/`  | The record of an earlier run in the same folder.                                                                    |

`status --dir <folder>` reads `state.json` and prints the step list. It needs no running process. `--json` prints the record and the checkpoint for a program to read. The folder can also be named by its run id, the name `looprail runs` lists, which `status` looks up in the runs folder.

`status --watch` follows a run from any terminal, for a harness such as Zed that shows no progress. It rereads `state.json` and `events.jsonl` about once a second. At a terminal it redraws a header (the looprail, the run id, its state, the time since its last event and the run's changes), the steps table (status, elapsed time, model, tokens) and, under it, the questions waiting for an answer, which you answer in the harness. Otherwise it prints one line per step status change and question, and the final table at the end. It exits when the run does: 0 when the run passed, 1 when it failed, and 2 for a wrong invocation or a folder it cannot read. Ctrl-C stops watching (exit 130), never the run.

`statusline` and `hook post-tool-use` show the runs in Claude Code without the model. Both read Claude Code's JSON on stdin and only the run folders, never the MCP server, and on any error print nothing and exit 0. `statusline` finds the active runs (not finished, and with a live process) in the runs folder, every project's, and prints one line: `⚙ single-ticket 3/9 · review (claude-agent-acp sonnet) 2m10s · 160.0k tok · +1231 -123, 42 files read` for one run (steps done counts the passed and skipped ones, and the last part is what its agents changed and read), `⚙ 2 runs: single-ticket 3/9, docs-sync 1/3` for several, and nothing for none. `hook post-tool-use` is a PostToolUse hook for `start_looprail`, `get_looprail_status` and `provide_looprail_input`: it takes the run id from the call's input or answer, looks for the run in the runs folder, and prints `{"systemMessage": ...}` with the run's state, tokens and changes, and one line per step (status, name, elapsed time, model), or a line per active run when the call named none.

`looprail run` holds `run.lock` in the run folder while it writes the record, and `looprail mcp` holds `mcp.lock` while a run's child lives. A record with no exit code and neither lock held belongs to a process that died: `status --watch` then says so, prints the command that continues it from its checkpoint, and exits 1, and `looprail mcp` lists the run as `interrupted`.

## In this repo

Inside `nix develop`, run `looprail-dev check <name>` or `looprail-dev check all` for read-only checks. [Repository checks](docs/checks.md) lists the checks, contract coverage and opt-in pre-commit setup. Hooks check an isolated export of the Git index, including dependency tidy and Nix package/vendorHash validation on relevant changes.

How work on this repo runs is in [AGENTS.md](AGENTS.md). Its looprails live in `.agents/looprails/`; nbot keeps its own copy for the nbot repo. Run them from the main checkout, inside `nix develop`. Their shell steps call only `looprail-dev`, which is the build from when the shell was entered: after a change to `nix/dev/looprail-dev/`, re-enter `nix develop` (or `direnv reload`), or a loop runs the old command. Nothing commits or pushes unless the table says so, and nothing waits on GitHub CI. Every agent step in these looprails is a named agent: the coder keeps one session for each ticket (`lifetime = "item"`), and the reviewer, auditor, investigator, updater and release-notes agents each get a session per step (`lifetime = "step"`).

| File                 | What it does                                                                                                                                                                                                                                                                                                                                                              |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `checks.toml`        | Runs every `looprail-dev check` at once and outputs the failed ones. A failed check leaves `.tmp/checks/<name>.failure`.                                                                                                                                                                                                                                                  |
| `implement.toml`     | An Opus coder does `task` in `worktree`, then every check runs. Failures go back to the coder at most 20 times, then a person is asked. Gives back a diff of what the run changed. With `feedback`, or must_fix findings a review left, the coder only fixes those.                                                                                                     |
| `review.toml`        | A Sonnet review of the change against main, and an audit that sorts its findings into `must_fix` (`.tmp/review/findings.md`), `optional_fix` (`.tmp/review/optional-findings.md`) and `ignore`. Posts nothing to GitHub.                                                                                                                                                 |
| `code.toml`          | `implement.toml`, then `review.toml`. Must_fix findings go back to implement once; what the second review leaves asks a person.                                                                                                                                                                                                                                           |
| `worktree.toml`      | Makes `<worktrees_root>/<branch as one folder name>` on a new branch from an up-to-date origin/main, tracking nothing.                                                                                                                                                                                                                                                    |
| `merge-main.toml`    | Merges origin/main into a clean checkout's branch. A conflict goes to `code.toml`; a clean merge runs the checks, and `code.toml` on what they find broken. Commits the merge, never pushes.                                                                                                                                                                              |
| `docs-sync.toml`     | An agent lists the docs a change makes out of date, one agent makes each change, then `looprail-dev gen` runs. `against` is `HEAD` (the default) for the uncommitted change, empty for everything since the merge-base with origin/main, or a commit or tag.                                                                                                              |
| `single-ticket.toml` | One issue: a worktree, `code.toml`, a commit and push, a draft pull request (kept if the branch already has one), `docs-sync.toml` and its commit and push, `merge-main.toml`, then the pull request marked ready and merged with a merge commit (closing it and the issue) and the branch deleted on origin. A refused merge goes back to merge-main at most twice. Every finding the reviews left (must_fix left unfixed, optional_fix, ignore) goes into one follow-up issue, by category. Ends by updating the local main and removing the worktree and branch. |
| `wave-tickets.toml`  | Runs `single-ticket.toml` on every open ticket of the first wave that has one, at once, and the next wave only once every earlier ticket is closed. Independent tickets go in one wave. Reports in `.tmp/waves/report.md`.                                                                                                                                              |
| `plan-waves.toml`    | A Fable planner scopes `task`, as text or the open issue `issue`, into tasks and waves: the tasks of a wave touch no file in common and are worked on at once, and a wave starts once the one before it is on main. Prints the plan (`.tmp/scope/plan.md`); a plan that breaks a rule goes back to the planner at most 3 times. With `create_issue`, files a parent issue, a sub-issue per wave and a sub-issue of the wave's per task, and gives the task issues back as the `waves` string `wave-tickets.toml` takes. |
| `release.toml`       | On a clean main with gh logged in: fast-forwards main and, when looprail changed since the last release, runs `docs-sync.toml` against it, commits and pushes the docs to main, writes the notes, builds the version with Nix and the binaries in parallel, and publishes the GitHub release `looprail-<version>`.                                                      |

```
looprail run .agents/looprails/worktree.toml '{"branch": "feature/123/named-agents"}'
looprail run .agents/looprails/code.toml '{"task": "Add a --json flag to looprail validate", "worktree": ".worktrees/feature-123-named-agents"}'
looprail run .agents/looprails/single-ticket.toml '{"issue": 123}'
looprail run .agents/looprails/plan-waves.toml '{"issue": 123, "create_issue": true}'
looprail run .agents/looprails/wave-tickets.toml '{"waves": "16,17;19,20,21"}'
looprail run .agents/looprails/merge-main.toml '{"worktree": ".worktrees/feature-123-named-agents"}'
looprail run .agents/looprails/docs-sync.toml '{"against": ""}'
looprail run .agents/looprails/release.toml
```

Static and live HTML pages show the looprail version at the top right. Release versions use the UTC commit timestamp, `YYYY.MM.DD-HHMMSS-<sha>`; dirty Nix builds retain their suffix and plain Go builds report `dev`.
