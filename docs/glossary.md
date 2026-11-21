# Glossary

This page defines the words the docs use about looprails, once each. Every row links to where the subject is set out in full.

## Glossary

Each term has one definition, here. Another page that uses a term links to its row the first time, and the spec page in the last column holds the rules.

| Term | Means | Set out in |
| ---- | ----- | ---------- |
| <a id="term-acp"></a>ACP | The Agent Client Protocol, how looprail talks to a [harness](#term-harness): it starts the harness, opens a session and sends it prompts. | [Agent steps during a run](running.md#agent-steps-during-a-run) |
| <a id="term-agent-gate"></a>Agent-gate | A [gate](#term-gate) that an agent judges. It reads its [brief](#term-brief), changes nothing, and passes when its verdict equals the step's `accept`. | [`agent-gate` steps](spec/kinds/agent-gate.md) |
| <a id="term-brief"></a>Brief | The Markdown file that holds an agent step's prompt, with `{{ }}` references filled in at run time. Its path is relative to the looprail file. | [Briefs](spec/briefs.md) |
| <a id="term-checkpoint"></a>Checkpoint | A run's record of what finished, kept in its run folder. Continuing a run from its checkpoint skips the steps that passed. | [Checkpoints](run-folder.md#checkpoints) |
| <a id="term-derived-input"></a>Derived input | An input the file works out from the static inputs with a template, such as a branch name from an issue number, before any step runs. Nobody passes it. | [Inputs](spec/inputs.md) |
| <a id="term-failover"></a>Failover | What happens to a failure that [`on_fail`](#term-on_fail) does not handle: a person is asked, by default, or a new session of the same agent takes the step over. | [Handing over with failover](spec/failure.md#handing-over-with-failover) |
| <a id="term-for_each"></a>`for_each` | Runs a step once per item of a list, such as one review finding each. The items run side by side, within the [limits](#term-limits). | [for_each](spec/references.md#for_each) |
| <a id="term-gate"></a>Gate | A step that passes or rejects the work: a `shell-gate` by a command's exit code, an [agent-gate](#term-agent-gate) by an agent's verdict. A rejected gate fails, and can send the run back. | [Kinds](spec/steps.md#kinds) |
| <a id="term-harness"></a>Harness | The agent program looprail starts for an agent step, such as Claude Code, Codex or Grok. looprail talks to it over [ACP](#term-acp). | [Agents](spec/agents.md) |
| <a id="term-lifetime"></a>Lifetime | How long a named agent's session lives: one step, one `for_each` item, or the whole run. A session that lives on keeps its conversation. | [Named agents](spec/agents.md#named-agents) |
| <a id="term-limits"></a>`[limits]` | A file's caps on how many steps of a kind, or of one harness, run at once. A run also has caps shared with every other run on the machine. | [Limits](spec/limits.md), [Limits across runs](running.md#limits-across-runs) |
| <a id="term-mcp"></a>MCP | The Model Context Protocol, how an agent calls outside tools. `looprail mcp` serves tools that start, watch, answer and resume runs. | [The MCP server](../looprail/MCP.md) |
| <a id="term-needs"></a>`needs` | The steps a step waits for. They set the order of a run, not the order of the file, and a step may read only what the steps it needs wrote. | [Step fields](spec/steps.md#step-fields) |
| <a id="term-on_fail"></a>`on_fail` | The step a failure sends the run back to, `max_loops` times at most. That step and everything after it run again. | [Going back with on_fail](spec/failure.md#going-back-with-on_fail) |
| <a id="term-resume"></a>Resume | Running a stopped run again from its [checkpoint](#term-checkpoint), with `looprail run --continue` or `looprail runs resume`. | [Listing and resuming runs](run-folder.md#listing-and-resuming-runs) |
| <a id="term-slot"></a>Slot | One place under a limit. A step takes a slot when it starts and gives it back when it ends, and a step whose kind is full waits for one. | [Limits across runs](running.md#limits-across-runs) |
| <a id="term-static-input"></a>Static input | An input whoever starts the run passes, typed and checked before any step runs. A run asks for one that is missing. | [Inputs](spec/inputs.md) |
| <a id="term-step-state"></a>Step state | Where a step is: `pending`, `running`, `passed`, `failed` or `skipped`. The [quickstart](quickstart.md#your-first-looprail) draws how a step moves between them. | [References](spec/references.md) |
| <a id="term-when"></a>`when` | A condition on a step. When it is false, the step is skipped and does not run. | [when](spec/references.md#when) |
