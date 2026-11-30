# Glossary

This page defines the words the other pages use, each once, and links to where the spec sets it out. A page links a term here the first time it uses it.

## Terms

| Term | Means | Set out in |
| ---- | ----- | ---------- |
| <a id="looprail"></a>Looprail | A file of steps that a runner executes in order. It is TOML, or JSON. | [The format](spec/README.md) |
| <a id="step"></a>Step | One unit of work in a looprail, written as `[[step.<name>]]`. Its kind says what it does: a shell command, an agent, a person, a call, or another looprail. | [Steps](spec/steps.md) |
| <a id="gate"></a>Gate | A step that passes or rejects the work: a `shell-gate` by its command's exit code, an `agent-gate` by an agent's verdict. A rejection fails the step, unless `on_fail` sends the run somewhere. | [Kinds](spec/steps.md#kinds) |
| <a id="agent-gate"></a>Agent-gate | A gate whose verdict an agent gives, and which changes nothing. It passes when the verdict equals its `accept`. | [`agent-gate` steps](spec/kinds/agent-gate.md) |
| <a id="harness"></a>Harness | The agent program looprail starts for an agent step, such as Claude Code or Codex, through its ACP adapter. | [Agents](spec/agents.md) |
| <a id="acp"></a>ACP | Agent Client Protocol: how looprail talks to a harness, in JSON over the harness's stdin and stdout. | [Providers](spec/providers.md#harnesses) |
| <a id="mcp"></a>MCP | Model Context Protocol: how an agent calls outside tools. `looprail mcp` is an MCP server, so an agent can start and answer runs. | [The MCP server](../looprail/MCP.md) |
| <a id="brief"></a>Brief | The file that holds an agent step's prompt, a path relative to the looprail. Its `{{ }}` references are filled in before it is sent. | [Briefs](spec/briefs.md) |
| <a id="needs"></a>`needs` | The steps a step waits for. It sets the order, not the position in the file, and steps that do not need each other may run at once. | [Steps](spec/steps.md) |
| <a id="when"></a>`when` | A condition on a step. When it is false, the step is skipped. | [when](spec/references.md#when) |
| <a id="for_each"></a>`for_each` | A list a step runs over, once per item, each run reading its item as `{{ each }}`. The items run side by side, within the [limits](#limits). | [for_each](spec/references.md#for_each) |
| <a id="on_fail"></a>`on_fail` | The step a failure sends the run back to, such as the coder a failed check returns to, up to `max_loops` times. | [Going back with on_fail](spec/failure.md#going-back-with-on_fail) |
| <a id="failover"></a>Failover | What handles a failure `on_fail` did not. By default a person is asked to retry, skip or stop; `failover = "agent"` hands it to a new agent session instead. | [Handing over with failover](spec/failure.md#handing-over-with-failover) |
| <a id="attempt"></a>Attempt | One full run of a `shell`, `shell-gate` or `api` step: all of its commands, or one request, under its `timeout`. A step with `retries` makes more when one fails, inside one run of the step, so they are not loops. | [Timeouts and retries](spec/failure.md#timeouts-and-retries) |
| <a id="static-input"></a>Static input | An input the caller passes, checked against its type before anything runs. A missing one takes its default, or is asked for. | [Inputs](spec/inputs.md) |
| <a id="derived-input"></a>Derived input | An input worked out from the static ones before any step runs, such as a branch name built from an issue number. | [Inputs](spec/inputs.md) |
| <a id="named-agent"></a>Named agent | An agent declared once, as `[agents.<name>]`, that steps and the operator name with `agent = { name = "<name>" }`. Its [lifetime](#lifetime) says how long its session lasts, and its `llm` rows are the models it runs on, in order: a usage limit on one moves the session to the next. | [Named agents](spec/agents.md#named-agents) |
| <a id="lifetime"></a>Lifetime | How long a named agent's session lives: one `step`, one `for_each` `item`, or the whole `run`. A longer one keeps the agent's conversation across steps. | [Named agents](spec/agents.md#named-agents) |
| <a id="limits"></a>`[limits]` | The caps on how many steps of each sort run at once, such as two agents of one harness. A run also has caps shared with every other run on the machine. | [Limits](spec/limits.md), [Limits across runs](running.md#limits-across-runs) |
| <a id="operator"></a>Operator | One more agent in a run, which a file opts into with its `[operator]` table. It writes a note after each step, investigates each failure and recommends an answer, can propose a fix step, answers questions and reflects on the run. It proposes; a person decides. | [Operator](spec/operator.md), [The operator](operator.md) |
| <a id="run-state"></a>Run state | Named, typed values a run keeps across its steps, declared in the file's `[state]` table. Any step reads them as `{{ state.<name> }}`; agent and shell steps change them while they run, and any step's `state_update` puts its outputs into them when it ends. `--continue` keeps them, and `--fresh` starts them from their defaults. | [State](spec/state.md), [on the live page](state-view.md) |
| <a id="slot"></a>Slot | One place under a limit. A step takes a slot when it starts and gives it back when it settles. | [Named agents and slots](spec/limits.md#named-agents-and-slots) |
| <a id="agent-question"></a>Agent question | A question an `agent` or `agent-gate` step's agent puts to a person with the tool `ask_human`, in the middle of its turn, which waits for the answer. | [Agent questions](agent-questions.md) |
| <a id="step-state"></a>Step state | Where a step is: `pending`, `running`, `passed`, `failed` or `skipped`. The [quickstart](quickstart.md#run-it-as-a-program) draws how a step moves between them. | [Events](../looprail/PROTOCOL.md#events) |
| <a id="checkpoint"></a>Checkpoint | A run's record of what finished, kept in its run folder. | [Checkpoints](run-folder.md#checkpoints) |
| <a id="resume"></a>Resume | Continuing a run that stopped, from its checkpoint: the steps that passed are not run again, with `looprail run --continue` or `looprail runs resume`. | [Listing and resuming runs](run-folder.md#listing-and-resuming-runs) |
| <a id="runner"></a>Runner | The second looprail process, in the background and in a session of its own, that runs a looprail: `run --tui`, `run --std`, `run --web`, `run --detach` and `looprail mcp` each start one. It speaks only `--std`, through the run folder's `events.jsonl` and `replies.jsonl`. A front end, such as the terminal UI, a page or a stream, attaches to it, and any number may. | [The runner](run-folder.md#the-runner) |
| <a id="pause"></a>Pause | A person's hold on a whole run that is still going: its running steps finish, and no new one starts until they resume it. Nothing stops, so no checkpoint is needed. It is not an agent session left idle between steps. | [In a browser](running.md#in-a-browser) |
| <a id="note"></a>Note | The short paragraph, with the issues it saw, the [operator](#operator) writes after a step ends. | [Notes and stuck checks](operator.md#notes-and-stuck-checks) |
| <a id="fix-step"></a>Fix step | A step the [operator](#operator) proposes after a failure. Once a person accepts it, it exists only in that run, never in the file. | [Running a fix](operator.md#running-a-fix), [Fix steps](spec/operator.md#fix-steps) |
| <a id="sandbox"></a>Sandbox | Where the [operator](#operator)'s analysis scripts run. A script reaches no file, network or clock, only the data handed to it. | [Its sandbox](operator.md#its-sandbox) |
| <a id="operator-folder"></a>Operator folder | `<run folder>/operator/`, the only place the [operator](#operator) writes: its notes, answers, reflection, proposals, scripts and turns. | [The operator folder](run-folder.md#the-operator-folder) |
