Write a looprail, check it and run it. This one formats a folder of Go, then has an agent check the result.

### Before you start

- **looprail**, as [Install](#install) says.
- **An agent harness.** The file below runs Claude through `claude-agent-acp`, and [Pick a harness](#harness) says where to get it and the others.
- **Your agents, if they should run looprails too.** Run `looprail install`, as [Let an agent run looprails](#let-an-agent-run-looprails) says.

### Write a looprail

Save this as `tidy.toml`. Its shell step formats the folder, and its agent gate [needs](../guide/#glossary-needs) that step and accepts the result when it is clean.

```toml
[metadata]
spec_version = "1.0.0"
name = "tidy"
description = "Formats a folder, then has an agent check the result."

[inputs.static]
target = {
  description = "The folder to tidy.",
  schema = { type = "string", minLength = 1 }
}

# The agent that checks: a fresh session each step, on Claude's sonnet.
[agents.checker]
lifetime = "step"
llm = [{ provider = "claude", model = "sonnet" }]

[[step.format]]
kind = "shell"
description = "Runs the formatter over the folder."
run = ["gofmt -w {{ inputs.target }}"]

[[step.check]]
kind = "agent-gate"
description = "An agent reads the change and accepts it when it is clean."
needs = ["format"]
agent = { name = "checker" }
brief = "briefs/check.md"
accept = "clean"
```

Save the gate's brief beside it, as `briefs/check.md`:

```markdown
The Go files in `{{ inputs.target }}` were just formatted with `gofmt -w`.

Read them, and change nothing. Look for what a formatter cannot fix: unused imports, names that do not follow Go's conventions, and comments that no longer match the code.

End your reply with a JSON object whose `verdict` is `clean` when you found nothing, and `dirty` when you found something. Say what you found before the JSON.
```

### Validate it

```sh
looprail validate tidy.toml
```

It prints `tidy.toml is valid` and runs nothing. A broken file lists each error by field and exits 2.

### Run it

Make a scratch folder with some badly formatted Go in it, then run the looprail on it:

```sh
dir=$(mktemp -d)
printf 'package hello\n\nfunc Hello( ) string {\n  return "hello"\n}\n' > "$dir/hello.go"
looprail run --tui tidy.toml "{\"target\": \"$dir\"}"
```

- The run first shows its input and its limits. Enter on "Start the run" starts it.
- `format` runs and passes, then `check` runs, with a pane that follows the agent's tool calls.
- A `dirty` verdict fails `check`, and the screen asks you to retry the step, skip it or stop.
- The run exits 0 once every step passed or was skipped, and 1 when you answer stop.

`--web` follows the same run in the browser, and `--std` hands it to a program as JSON lines, as [Pick how to run it](#modes) shows.

### Next

| To | Read |
| -- | ---- |
| Watch and answer a run | [Watch and answer a run](#watch) |
| Stop a run today and resume it tomorrow | [Stop now, resume later](#stop) |
| Name agents and fall back on a usage limit | [Named agents](../guide/#format-named-agents) in the spec |
| Read bigger looprails | [Worked examples](../guide/#examples) in the spec |
| Get completion and checks in your editor | [Set up your editor](#set-up-your-editor) |
| Look a word up | [Glossary](../guide/#glossary) |
