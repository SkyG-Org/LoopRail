package specdoc

// examples are shown on the spec's pages, each in its section, in this order. The
// generator loads every one: a valid example that fails, or an invalid one
// that loads or fails with another error, stops it.
var sectionExamples = []example{
	{
		Name: "smallest", Section: "start",
		Title: "The smallest looprail: one shell step.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "hello"

[[step.hello]]
kind = "shell"
description = "Prints a greeting."
run = ["echo hello"]
`,
	},
	{
		Name: "change", Section: "start",
		Title: "Inputs, a derived input, an agent, a review gate that sends its findings ahead, and a person at the end.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "change"
description = "One change, coded, reviewed and fixed."

[inputs.static]
issue = {
  description = "The issue.",
  schema = { type = "integer", minimum = 1 }
}
slug = {
  description = "The slug.",
  schema = { type = "string", minLength = 1, maxLength = 40 }
}

[inputs.derived]
branch = "feature/{{ inputs.issue }}/{{ inputs.slug }}"

[limits.agent.claude-agent-acp]
max_parallel = 2

[[step.branch]]
kind = "shell"
description = "Makes the branch for the change."
run = ["git switch -c {{ inputs.branch }}"]

[[step.code]]
kind = "agent"
description = "An agent fixes the issue on the branch."
needs = ["branch"]
agent = {
  name = "claude-opus"
}
brief = "briefs/code.md"
failover = "agent"

[step.code.outputs]
summary = {
  description = "What the agent changed, in a sentence or two.",
  schema = { type = "string", minLength = 1 }
}

[[step.review]]
kind = "agent-gate"
description = "An agent reviews the change, and accepts it when nothing needs fixing."
needs = ["code"]
agent = {
  name = "claude-sonnet"
}
brief = "briefs/review.md"
accept = "accept"
on_fail = "fix"
max_loops = 3

[step.review.outputs]
findings = {
  description = "What needs fixing, one item per problem.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["title", "body"],
      properties = { title = { type = "string" }, body = { type = "string" } }
    }
  }
}

[[step.fix]]
kind = "agent"
description = "An agent fixes one finding."
needs = ["review"]
for_each = "{{ steps.review.outputs.findings }}"
agent = {
  name = "claude-opus"
}
brief = "briefs/fix.md"

[[step.merge]]
kind = "human"
description = "Asks a person whether to merge."
needs = ["fix"]
when = "{{ steps.review.accepted }}"
ask = "Merge {{ inputs.branch }}? {{ steps.code.outputs.summary }}"

[agents.claude-opus]
lifetime = "step"

[[agents.claude-opus.llm]]
provider = "claude"
model = "opus"

[agents.claude-sonnet]
lifetime = "step"

[[agents.claude-sonnet.llm]]
provider = "claude"
model = "sonnet"
`,
		Files: map[string]string{
			"briefs/code.md":   "Fix issue {{ inputs.issue }} on the branch {{ inputs.branch }}.\n",
			"briefs/review.md": "Review the change for issue {{ inputs.issue }}: {{ steps.code.outputs.summary }}\n",
			"briefs/fix.md":    "Fix this finding: {{ each.title }}\n\n{{ each.body }}\n",
		},
	},
	{
		Name: "unknown-field", Section: "errors", Rule: "unknown-field",
		Title: "A field the format does not have fails, naming it.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "typo"

[[step.hello]]
kind = "shell"
description = "Runs hello."
run = ["echo hello"]
nedes = ["other"]
`,
		Err:           "step.hello.nedes: unknown field",
		SchemaRejects: true,
	},
	{
		Name: "quoted-name", Section: "errors", Rule: "run-empty",
		Title: "A name that is not a plain name is quoted in errors and references.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "quoted"

[[step."needs work"]]
kind = "shell"
description = "Runs needs work."
run = []
`,
		Err:           `step."needs work".run: is empty; a shell step needs at least one command`,
		SchemaRejects: true,
	},
	{
		Name: "input-types", Section: "inputs",
		Title: "Each input type, with its bounds. An input with a default is optional.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "inputs"

[inputs.static]
title = {
  description = "The pull request's title.",
  schema = { type = "string", minLength = 1, maxLength = 80 }
}
label = {
  description = "The label the pull request gets.",
  schema = { type = "string", enum = ["bug", "chore"] },
  default = "bug"
}
draft = {
  description = "Whether the pull request opens as a draft.",
  schema = { type = "boolean" },
  default = false
}
issue = {
  description = "The number of the issue it fixes.",
  schema = { type = "integer", minimum = 1 }
}
ratio = {
  description = "How much of the work to sample.",
  schema = { type = "number", minimum = 0, maximum = 1 },
  default = 0.5
}

[inputs.derived]
branch = "{{ inputs.label }}/{{ inputs.issue }}"

[[step.show]]
kind = "shell"
description = "Runs show."
run = ["echo {{ inputs.title }} {{ inputs.branch }} {{ inputs.draft }} {{ inputs.ratio }}"]
`,
	},
	{
		Name: "input-array", Section: "inputs",
		Title: "An input may be any type, an array among them.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "inputs"

[inputs.static]
issues = {
  description = "The issues.",
  schema = { type = "array" }
}

[[step.show]]
kind = "shell"
description = "Runs show."
run = ["echo {{ inputs.issues }}"]
`,
	},
	{
		Name: "schemas", Section: "types",
		Title: "An input, a declared output and a state entry, each with a schema. The state entry holds what the old types could not say: a pattern, a list of strings and at most three of them.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "review"

[inputs.static]
issue = {
  description = "The issue to fix.",
  schema = { type = "integer", minimum = 1 }
}
mode = {
  description = "How hard to check.",
  schema = { type = "string", enum = ["fast", "full"] },
  default = "fast"
}

[state.labels]
description = "The labels the pull request gets, at most three."
schema = { type = "array", items = { type = "string", pattern = "^[a-z-]+$" }, maxItems = 3, uniqueItems = true }

[[step.review]]
kind = "shell"
description = "Reviews the change."
run = ["echo issue {{ inputs.issue }} {{ inputs.mode }}"]

[step.review.outputs]
findings = {
  description = "One item per problem.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["title", "line"],
      properties = {
        title = { type = "string", minLength = 1 },
        line = { type = "integer", minimum = 1 }
      }
    }
  }
}
`,
	},
	{
		Name: "bad-default", Section: "inputs", Rule: "default",
		Title: "A default must check out against its declaration.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "inputs"

[inputs.static]
slug = {
  description = "The slug.",
  schema = { type = "string", maxLength = 4 },
  default = "too long"
}

[[step.show]]
kind = "shell"
description = "Runs show."
run = ["echo {{ inputs.slug }}"]
`,
		Err: `inputs.static.slug.default: "too long" is 8 characters, above maxLength 4`,
	},
	{
		Name: "derived-from-step", Section: "inputs", Rule: "derived-ref",
		Title: "A derived input may reference only static inputs.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "inputs"

[inputs.derived]
when = "{{ steps.a.status }}"

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`,
		Err: "inputs.derived.when: {{ steps.a.status }}: a derived input may only reference a static input",
	},
	{
		Name: "wrong-kind-field", Section: "steps", Rule: "kind-has-no",
		Title: "A step may not set another kind's fields.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "kinds"

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
ask = "Go on?"
`,
		Err:           "step.a.ask: a shell step has no ask",
		SchemaRejects: true,
	},
	{
		Name: "missing-kind-field", Section: "steps", Rule: "kind-needs",
		Title: "A step must set its kind's fields.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "kinds"

[[step.a]]
kind = "shell-gate"
description = "Runs a."
run = ["test -f done"]
`,
		Err:           "step.a.accept_exit: a shell-gate step needs accept_exit",
		SchemaRejects: true,
	},
	{
		Name: "empty-accept-exit", Section: "shell-gate", Rule: "accept-exit-empty",
		Title: "An empty list is rejected where the step could never work with one.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "kinds"

[[step.a]]
kind = "shell-gate"
description = "Runs a."
run = ["test -f done"]
accept_exit = []
`,
		Err:           "step.a.accept_exit: is empty; a gate that accepts no exit code can never pass",
		SchemaRejects: true,
	},
	{
		Name: "decision-model", Section: "decision-model",
		Title: "A decision-model step that gives each open issue a category, for an agent to report on.",
		TOML: `
[metadata]
spec_version = "1.1.0"
name = "issue-report"
description = "Fetches open issues, categorises each, and writes a report."

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-1.14.0"

[limits.decision-model.typesafe]
max_parallel = 20

[[step.fetch]]
kind = "shell"
description = "Lists the open issues."
run = ["gh issue list --state open --limit 200 --json number,title,body | jq '{issues: .}' > $LOOPRAIL_OUTPUTS"]

[step.fetch.outputs]
issues = {
  description = "The open issues.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["number", "title", "body"],
      properties = { number = { type = "integer" }, title = { type = "string" }, body = { type = "string" } }
    }
  }
}

[[step.categorise]]
kind = "decision-model"
description = "Gives one issue a category."
needs = ["fetch"]
for_each = "{{ steps.fetch.outputs.issues }}"
decision-model = {
  name = "triage"
}
state = "{{ each }}"

[step.categorise.questions.category]
type = "choice"
instructions = "Which category fits the issue in ` + "`title` and `body`" + ` best?"
criteria = {
  bug = "Something that worked is broken.",
  feature = "A new capability.",
  docs = "Documentation only.",
  chore = "Upkeep with no behaviour change.",
  other = "None of the others."
}

[[step.report]]
kind = "agent"
description = "An agent writes the report from the categorised issues."
needs = ["categorise"]
agent = {
  name = "claude-sonnet"
}
brief = "briefs/report.md"

[step.report.outputs]
report = {
  description = "The report, as Markdown.",
  schema = { type = "string", minLength = 1 }
}

[agents.claude-sonnet]
lifetime = "step"

[[agents.claude-sonnet.llm]]
provider = "claude"
model = "sonnet"
`,
		Files: map[string]string{"briefs/report.md": "{{ steps.categorise.outputs }}\n"},
	},
	{
		Name: "human", Section: "human",
		Title: "A human step that offers two answers, and a step that runs only on one of them.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "ship"

[[step.approve]]
kind = "human"
description = "Asks whether to ship."
ask = "Ship the release?"
choices = ["ship", "hold"]

[[step.ship]]
kind = "shell"
description = "Ships the release."
needs = ["approve"]
when = "{{ steps.approve.outputs.answer == 'ship' }}"
run = ["echo shipping"]
`,
	},
	{
		Name: "human-pick-list", Section: "human",
		Title: "A person picks from a list a step produced, and a step runs once per pick with the fields of the option.",
		TOML: `
[metadata]
spec_version = "1.2.1"
name = "pick"

[[step.list]]
kind = "shell"
description = "Lists the packages."
run = ["./list-packages.sh"]

[step.list.outputs]
packages = {
  description = "One option per package, selected when it changed.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["id", "selected", "path"],
      properties = { id = { type = "string" }, selected = { type = "boolean" }, path = { type = "string" } }
    }
  }
}

[[step.pick]]
kind = "human"
description = "Asks which packages to test."
needs = ["list"]
ask = "Which packages should be tested? The changed ones are picked."
input = { kind = "multi_choice", options = "{{ steps.list.outputs.packages }}" }

[[step.test]]
kind = "shell"
description = "Tests one package."
needs = ["pick"]
for_each = "{{ steps.pick.outputs.answer }}"
run = ["go test {{ each.path }}"]
`,
	},
	{
		Name: "human-release-form", Section: "human",
		Title: "A form sets one output per field, and a confirm answer is a boolean a `when` reads as it is.",
		TOML: `
[metadata]
spec_version = "1.2.1"
name = "release"

[[step.plan]]
kind = "human"
description = "Asks how to release."
ask = "How should this release go out?"
input = {
  kind = "form",
  default = { version = "1.4.0" },
  schema = {
    type = "object",
    required = ["version"],
    properties = {
      version = { type = "string", title = "Version", pattern = "^[0-9]+\\.[0-9]+\\.[0-9]+$" },
      notes = { type = "string", title = "Release notes" }
    }
  }
}

[[step.approve]]
kind = "human"
description = "Asks whether to publish."
needs = ["plan"]
ask = "Publish {{ steps.plan.outputs.version }}?"
input = { kind = "confirm", default = true }

[[step.publish]]
kind = "shell"
description = "Publishes the release."
needs = ["plan", "approve"]
when = "{{ steps.approve.outputs.answer }}"
run = ["./publish.sh {{ steps.plan.outputs.version }}"]
`,
	},
	{
		Name: "agent-env", Section: "agent",
		Title: "An agent step's `env` is merged over the environment the harness gets.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "kinds"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = {
  name = "claude-opus"
}
brief = "code.md"
env = {
  ANTHROPIC_BASE_URL = "http://localhost:1985",
  ANTHROPIC_API_KEY = ""
}

[agents.claude-opus]
lifetime = "step"

[[agents.claude-opus.llm]]
provider = "claude"
model = "opus"
`,
		Files: map[string]string{"code.md": "Fix it.\n"},
	},
	{
		Name: "agent-idle-limit", Section: "agent",
		Title: "An agent step that may wait on its background tasks for up to 3 hours with no update, and a review that may wait without limit.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "kinds"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = {
  name = "claude"
}
brief = "code.md"
idle_limit = "3h"

[[step.review]]
kind = "agent-gate"
description = "Reviews the code."
needs = ["code"]
agent = {
  name = "claude"
}
brief = "code.md"
accept = "pass"
idle_limit = "unlimited"

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`,
		Files: map[string]string{"code.md": "Fix it.\n"},
	},
	{
		Name: "idle-limit", Section: "agent", Rule: "idle-limit",
		Title: "`idle_limit` is a duration with its unit, or `unlimited`.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "kinds"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = {
  name = "claude"
}
brief = "code.md"
idle_limit = "90"

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`,
		Files:         map[string]string{"code.md": "Fix it.\n"},
		Err:           `step.code.idle_limit: "90" is not a duration such as 30m or 2h, or unlimited`,
		SchemaRejects: true,
	},
	{
		Name: "env-reserved", Section: "agent", Rule: "env-reserved",
		Title: "A step's `env` may not set a variable looprail uses itself.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "kinds"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = {
  name = "claude"
}
brief = "code.md"
env = {
  PATH = "/opt/bin"
}

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`,
		Files:         map[string]string{"code.md": "Fix it.\n"},
		Err:           "step.code.env.PATH: PATH is reserved",
		SchemaRejects: true,
	},
	{
		Name: "env-shell", Section: "shell", Rule: "kind-has-no",
		Title: "Only agent and agent-gate steps have `env`.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "kinds"

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
env = {
  DEBUG = "1"
}
`,
		Err:           "step.a.env: a shell step has no env",
		SchemaRejects: true,
	},
	{
		Name: "agent-gate-review", Section: "agent-gate",
		Title: "A gate that reviews the change of the step before it, and sends a rejection back to it up to three times.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "review"

[[step.code]]
kind = "agent"
description = "Makes the change."
agent = {
  name = "claude"
}
brief = "code.md"

[[step.review]]
kind = "agent-gate"
description = "Reviews the change."
needs = ["code"]
agent = {
  name = "claude"
}
brief = "review.md"
accept = "accept"
on_fail = "code"
max_loops = 3

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`,
		Files: map[string]string{"code.md": "Fix it.\n", "review.md": "Review the change, and accept it or reject it.\n"},
	},
	{
		Name: "failover-agent", Section: "failure", Rule: "failover-agent",
		Title: "Only an agent or agent-gate step can fail over to an agent.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "kinds"

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
failover = "agent"
`,
		Err:           "step.a.failover: only an agent or agent-gate step can fail over to an agent",
		SchemaRejects: true,
	},
	{
		Name: "api", Section: "api",
		Title: "An api step posts JSON with a token from looprail's environment, and reads an output from the JSON answer.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "notify"

[inputs.static]
title = {
  description = "The title of the note.",
  schema = { type = "string" }
}

[[step.post]]
kind = "api"
description = "Creates the note."
method = "POST"
url = "https://notes.example.com/api/notes"
headers = {
  Authorization = "Bearer {{ env.NOTES_TOKEN }}"
}
body = {
  title = "{{ inputs.title }}",
  pinned = true
}

[step.post.outputs]
id = {
  description = "The new note's id.",
  schema = { type = "string" }
}

[[step.show]]
kind = "shell"
description = "Prints the new note's id and the status."
needs = ["post"]
run = ["echo {{ steps.post.outputs.id }} {{ steps.post.outputs.status_code }}"]
`,
	},
	{
		Name: "mcp", Section: "mcp",
		Title: "Two mcp steps: one calls a server over HTTP with a token, the other starts a server over stdio.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "post"

[[step.post]]
kind = "mcp"
description = "Posts the summary to Slack through a team's tools."
url = "http://127.0.0.1:1985/mcp"
headers = {
  Authorization = "Bearer {{ env.MCP_TOKEN }}"
}
tool = "slack_post"
arguments = {
  channel = "C0123",
  text = "The nightly run passed."
}

[step.post.outputs]
ts = {
  description = "The message's timestamp.",
  schema = { type = "string" }
}

[[step.list]]
kind = "mcp"
description = "Lists the open issues with a server started for the step."
command = ["github-mcp-server", "stdio"]
env = {
  GITHUB_TOOLSETS = "issues"
}
tool = "list_issues"
arguments = {
  owner = "SkyG-Org",
  repo = "Looprail",
  state = "OPEN"
}
`,
	},
	{
		Name: "env-ref-place", Section: "api", Rule: "env-ref-place",
		Title: "`env` may not be referenced outside an api or mcp step's request; a shell command reads the variable as `$NAME`.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "leak"

[[step.show]]
kind = "shell"
description = "Prints the token."
run = ["echo {{ env.NOTES_TOKEN }}"]
`,
		Err: "step.show.run[0]: {{ env.NOTES_TOKEN }}: env may only be referenced in the url, headers, body, command or arguments of an api or mcp step",
	},
	{
		Name: "mcp-server", Section: "mcp", Rule: "mcp-server",
		Title: "An mcp step reaches its server at `url`, starts it with `command` or names one of the file in `server`, and sets only one of them.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "post"

[[step.post]]
kind = "mcp"
description = "Posts the summary."
url = "http://127.0.0.1:1985/mcp"
command = ["slack-mcp"]
tool = "slack_post"
`,
		Err: "step.post: an mcp step sets both url and command; set one",
	},
	{
		Name: "shell-outputs", Section: "outputs",
		Title: "A shell step writes its outputs to `$LOOPRAIL_OUTPUTS`, as KEY=value lines or one JSON object.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "outputs"

[[step.pr]]
kind = "shell"
description = "Opens a pull request."
run = [
  "gh pr create --fill | tail -1 | sed 's/^/url=/' >> $LOOPRAIL_OUTPUTS",
  "echo draft=true >> $LOOPRAIL_OUTPUTS",
]

[step.pr.outputs]
url = {
  description = "The pull request's URL.",
  schema = { type = "string" }
}
draft = {
  description = "Whether it opened as a draft.",
  schema = { type = "boolean" }
}

[[step.report]]
kind = "shell"
description = "Lists the files the change touched."
needs = ["pr"]
run = ["echo '{\"files\": [\"a.go\", \"b.go\"]}' > $LOOPRAIL_OUTPUTS"]

[step.report.outputs]
files = {
  description = "The paths of the changed files.",
  schema = { type = "array" }
}
`,
	},
	{
		Name: "output-default", Section: "outputs", Rule: "output-default",
		Title: "An output has no default.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "outputs"

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo n=1 >> $LOOPRAIL_OUTPUTS"]

[step.a.outputs]
n = {
  description = "The n.",
  schema = { type = "integer" },
  default = 0
}
`,
		Err:           "step.a.outputs.n.default: an output has no default",
		SchemaRejects: true,
	},
	{
		Name: "description-required", Section: "outputs", Rule: "description-required",
		Title: "A declared output says what it holds, as every static input and step says what it is for.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "outputs"

[[step.count]]
kind = "shell"
description = "Counts the Go files."
run = ["echo n=$(ls *.go | wc -l) >> $LOOPRAIL_OUTPUTS"]

[step.count.outputs]
n = {
  schema = { type = "integer" }
}
`,
		Err:           "step.count.outputs.n.description: is required",
		SchemaRejects: true,
	},
	{
		Name: "human-outputs", Section: "outputs", Rule: "kind-has-no",
		Title: "A human step's output is `answer`, which its kind sets, so it declares none.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "outputs"

[[step.ask]]
kind = "human"
description = "Runs ask."
ask = "Which branch?"

[step.ask.outputs]
answer = {
  description = "The answer.",
  schema = { type = "string" }
}
`,
		Err:           "step.ask.outputs: a human step has no outputs",
		SchemaRejects: true,
	},
	{
		Name: "verdict-declared", Section: "outputs", Rule: "verdict-declared",
		Title: "An agent-gate's `verdict` is its own output, and may not be declared.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "outputs"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = {
  name = "claude"
}
brief = "review.md"
accept = "accept"

[step.review.outputs]
verdict = {
  description = "The verdict.",
  schema = { type = "string" }
}

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`,
		Files: map[string]string{"review.md": "Review it.\n"},
		Err:   "step.review.outputs.verdict: verdict is the gate's own output",
	},
	{
		Name: "unreachable", Section: "references", Rule: "unreachable",
		Title: "A step can reference only the steps it needs, directly or through others.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "refs"

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo n=1 >> $LOOPRAIL_OUTPUTS"]

[step.a.outputs]
n = {
  description = "The n.",
  schema = { type = "integer" }
}

[[step.b]]
kind = "shell"
description = "Runs b."
run = ["echo {{ steps.a.outputs.n }}"]
`,
		Err: `step.b.run[0]: {{ steps.a.outputs.n }}: step "a" is not reachable through needs, so it may not have run`,
	},
	{
		Name: "no-such-output", Section: "references", Rule: "no-such-output",
		Title: "A reference to an output the step does not have fails, listing the ones it has.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "refs"

[[step.a]]
kind = "human"
description = "Runs a."
ask = "Name?"

[[step.b]]
kind = "shell"
description = "Runs b."
needs = ["a"]
run = ["echo {{ steps.a.outputs.name }}"]
`,
		Err: `step.b.run[0]: {{ steps.a.outputs.name }}: step "a" has no output "name" (it has answer)`,
	},
	{
		Name: "when", Section: "when",
		Title: "`when` compares references with literals, and combines them with `&&`, `||` and `!`.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "when"

[inputs.static]
mode = {
  description = "The mode.",
  schema = { type = "string", enum = ["fast", "full"] },
  default = "full"
}

[[step.test]]
kind = "shell-gate"
description = "Runs test."
run = ["go test ./..."]
accept_exit = [0, 1]

[[step.report]]
kind = "shell"
description = "Runs report."
needs = ["test"]
when = "{{ inputs.mode == 'full' && (steps.test.status == 'passed' || !steps.test.accepted) }}"
run = ["echo done"]
`,
	},
	{
		Name: "when-enum", Section: "when", Rule: "when-enum-value",
		Title: "Comparing an enum with a string that is not one of its values fails at load.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "when"

[inputs.static]
mode = {
  description = "The mode.",
  schema = { type = "string", enum = ["fast", "full"] }
}

[[step.report]]
kind = "shell"
description = "Runs report."
when = "{{ inputs.mode == 'quick' }}"
run = ["echo done"]
`,
		Err: `step.report.when: "quick" is not one of the values of inputs.mode (fast, full)`,
	},
	{
		Name: "when-types", Section: "when", Rule: "when-compare-types",
		Title: "Comparing two known types that differ fails at load.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "when"

[inputs.static]
n = {
  description = "The n.",
  schema = { type = "integer" }
}

[[step.report]]
kind = "shell"
description = "Runs report."
when = "{{ inputs.n == 'one' }}"
run = ["echo done"]
`,
		Err: "step.report.when: == compares a number with a string",
	},
	{
		Name: "for-each-field", Section: "for_each", Rule: "no-such-item-field",
		Title: "When the items declare their fields, `each.<field>` is checked at load.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "each"

[[step.list]]
kind = "shell"
description = "Runs list."
run = ["echo '{\"files\": [{\"path\": \"a.go\"}]}' > $LOOPRAIL_OUTPUTS"]

[step.list.outputs]
files = {
  description = "The files.",
  schema = {
    type = "array",
    items = { type = "object", required = ["path"], properties = { path = { type = "string" } } }
  }
}

[[step.lint]]
kind = "shell"
description = "Runs lint."
needs = ["list"]
for_each = "{{ steps.list.outputs.files }}"
run = ["gofmt -l {{ each.name }}"]
`,
		Err: `step.lint.run[0]: {{ each.name }}: the items have no field "name" (they have path)`,
	},
	{
		Name: "for-each-entries", Section: "for_each",
		Title: "A for_each step's `outputs` are its entries: each item's fields plus the outputs the step set for it.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "each"

[[step.list]]
kind = "shell"
description = "Runs list."
run = ["echo '{\"files\": [{\"path\": \"a.go\"}]}' > $LOOPRAIL_OUTPUTS"]

[step.list.outputs]
files = {
  description = "The files.",
  schema = {
    type = "array",
    items = { type = "object", required = ["path"], properties = { path = { type = "string" } } }
  }
}

[[step.count]]
kind = "shell"
description = "Runs count."
needs = ["list"]
for_each = "{{ steps.list.outputs.files }}"
run = ["wc -l < {{ each.path }} | sed 's/^/lines=/' >> $LOOPRAIL_OUTPUTS"]

[step.count.outputs]
lines = {
  description = "The lines.",
  schema = { type = "integer" }
}

[[step.big]]
kind = "shell"
description = "Runs big."
needs = ["count"]
for_each = "{{ steps.count.outputs }}"
when = "{{ each.lines != 0 }}"
run = ["echo {{ each.path }}"]
`,
	},
	{
		Name: "shell-glued", Section: "shell-quoting",
		Title: "A reference is one quoted word, which may be glued to plain text outside quotes. A list after a flag repeats the flag.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "shell"

[inputs.static]
title = {
  description = "The title.",
  schema = { type = "string" }
}

[[step.labels]]
kind = "shell"
description = "Runs labels."
run = ["echo '{\"labels\": [\"bug\", \"ci\"]}' > $LOOPRAIL_OUTPUTS"]

[step.labels.outputs]
labels = {
  description = "The labels.",
  schema = { type = "array" }
}

[[step.issue]]
kind = "shell"
description = "Runs issue."
needs = ["labels"]
run = [
  "gh issue create --title={{ inputs.title }} --body - --label {{ steps.labels.outputs.labels }} < /dev/null",
  "X={{ inputs.title }}; echo \"$(printf %s \"$X\")\"",
]
`,
	},
	{
		Name: "shell-in-quotes", Section: "shell-quoting", Rule: "shell-in-quotes",
		Title: "A reference inside the command's own quotes fails: it is quoted for you.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "shell"

[inputs.static]
title = {
  description = "The title.",
  schema = { type = "string" }
}

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo \"title: {{ inputs.title }}\""]
`,
		Err: "step.a.run[0]: {{ inputs.title }} is inside quotes; a reference is quoted for you, so write it bare",
	},
	{
		Name: "shell-substitution", Section: "shell-quoting", Rule: "shell-nested",
		Title: "A reference after `$(`, a backtick, `${` and the like fails, because the shell quotes afresh inside them.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "shell"

[inputs.static]
pr = {
  description = "The pr.",
  schema = { type = "integer" }
}

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["test \"$(gh pr view {{ inputs.pr }} --json state --jq .state)\" = MERGED"]
`,
		Err: "step.a.run[0]: {{ inputs.pr }} comes after a $(, ${, $((, backtick or similar",
	},
	{
		Name: "shell-pipe", Section: "shell-quoting",
		Title: "Use a pipe where a `\"$(...)\"` would hold a reference.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "shell"

[inputs.static]
pr = {
  description = "The pr.",
  schema = { type = "integer" }
}

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["gh pr view {{ inputs.pr }} --json state --jq .state | grep -qx MERGED"]
`,
	},
	{
		Name: "shell-comment", Section: "shell-quoting", Rule: "shell-comment",
		Title: "A reference after a `#` comment fails.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "shell"

[inputs.static]
title = {
  description = "The title.",
  schema = { type = "string" }
}

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true # it's {{ inputs.title }}"]
`,
		Err: "step.a.run[0]: {{ inputs.title }} comes after a # comment",
	},
	{
		Name: "shell-dollar", Section: "shell-quoting", Rule: "shell-dollar",
		Title: "A reference right after a `$` or a `\\` fails.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "shell"

[inputs.static]
var = {
  description = "The var.",
  schema = { type = "string" }
}

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo ${{ inputs.var }}"]
`,
		Err: "step.a.run[0]: {{ inputs.var }} follows a $, which would change its quoting",
	},
	{
		Name: "shell-heredoc", Section: "shell-quoting", Rule: "shell-heredoc",
		Title: "A reference in or after a here-document fails.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "shell"

[inputs.static]
body = {
  description = "The body.",
  schema = { type = "string" }
}

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["cat <<EOF > out.txt\n{{ inputs.body }}\nEOF"]
`,
		Err: "step.a.run[0]: {{ inputs.body }} is inside a here-document, where quoting does not apply",
	},
	{
		Name: "shell-continued", Section: "shell-quoting", Rule: "shell-continued",
		Title: "A reference after a backslash-newline fails.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "shell"

[inputs.static]
title = {
  description = "The title.",
  schema = { type = "string" }
}

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["gh issue create \\\n  --title {{ inputs.title }}"]
`,
		Err: "step.a.run[0]: {{ inputs.title }} comes after a backslash-newline",
	},
	{
		Name: "loop-back", Section: "failure",
		Title: "A failure sends the run back to the step itself or one upstream of it, `max_loops` times at most.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "failure"

[[step.build]]
kind = "shell"
description = "Runs build."
run = ["make"]

[[step.test]]
kind = "shell"
description = "Runs test."
needs = ["build"]
run = ["make test"]
on_fail = "build"
max_loops = 2
`,
	},
	{
		Name: "timeouts-and-retries", Section: "failure",
		Title: "A linter that may not hang, and flaky tests with two more tries, 15 seconds apart, each under 30 minutes. Only when all three attempts fail does `on_fail` send the run back to `build`.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "failure"

[[step.build]]
kind = "shell"
description = "Builds the tree."
run = ["make"]

[[step.lint]]
kind = "shell"
description = "Lints the tree, with a cap on how long it may take."
needs = ["build"]
run = ["make lint"]
timeout = "10m"

[[step.test]]
kind = "shell-gate"
description = "Passes when the tests pass, with two more tries for a flaky one."
needs = ["lint"]
run = ["make test"]
accept_exit = [0]
timeout = "30m"
retries = 2
retry_delay = "15s"
on_fail = "build"
max_loops = 3
`,
	},
	{
		Name: "retries-on-agent", Section: "failure", Rule: "kind-has-no",
		Title: "Only shell, shell-gate, api and wait steps have `timeout`, `retries` and `retry_delay`.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "failure"

[[step.code]]
kind = "agent"
description = "Fixes the build."
agent = { name = "coder" }
brief = "brief.md"
retries = 1

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"
`,
		Files:         map[string]string{"brief.md": "Fix the build.\n"},
		Err:           "step.code.retries: an agent step has no retries",
		SchemaRejects: true,
	},
	{
		Name: "ahead-no-max-loops", Section: "failure", Rule: "ahead-max-loops",
		Title: "A gate that sends its rejection ahead must set `max_loops`.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "failure"

[[step.check]]
kind = "shell-gate"
description = "Runs check."
run = ["make lint"]
accept_exit = [0]
on_fail = "fix"

[[step.fix]]
kind = "shell"
description = "Runs fix."
needs = ["check"]
run = ["make fix"]
`,
		Err: `step.check.max_loops: must be set, because on_fail sends this gate's rejection ahead to "fix"`,
	},
	{
		Name: "ahead-not-gate", Section: "failure", Rule: "on-fail-ahead",
		Title: "Only a gate without for_each may send its failure ahead.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "failure"

[[step.build]]
kind = "shell"
description = "Runs build."
run = ["make"]
on_fail = "fix"
max_loops = 1

[[step.fix]]
kind = "shell"
description = "Runs fix."
needs = ["build"]
run = ["make fix"]
`,
		Err: `step.build.on_fail: "fix" is downstream of this step; only a gate without for_each may send its rejection ahead`,
	},
	{
		Name: "max-loops-alone", Section: "failure", Rule: "max-loops-alone",
		Title: "`max_loops` needs an `on_fail` to cap.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "failure"

[[step.build]]
kind = "shell"
description = "Runs build."
run = ["make"]
max_loops = 3
`,
		Err:           "step.build.max_loops: has no on_fail to cap",
		SchemaRejects: true,
	},
	{
		Name: "looprail-step", Section: "looprail",
		Title: "A looprail step runs another looprail once per item, and an override swaps the agent for the items it matches. `hard` is a field of the plan's items that only `match` reads, not an input of change.toml, so issue 1 runs with the override's agent and issue 2 with change.toml's own.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "batch"

[[step.plan]]
kind = "shell"
description = "Runs plan."
run = ["echo '{\"changes\": [{\"issue\": 1, \"slug\": \"a\", \"hard\": true}, {\"issue\": 2, \"slug\": \"b\", \"hard\": false}]}' > $LOOPRAIL_OUTPUTS"]

[step.plan.outputs]
changes = {
  description = "The changes.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["issue", "slug", "hard"],
      properties = { issue = { type = "integer" }, slug = { type = "string" }, hard = { type = "boolean" } }
    }
  }
}

[[step.changes]]
kind = "looprail"
description = "Runs the change looprail on each change."
looprail = "looprails/change.toml"
for_each = "{{ steps.plan.outputs.changes }}"
needs = ["plan"]

[[step.changes.override]]
match = {
  hard = true
}
agent = {
  name = "claude-opus"
}

[[step.report]]
kind = "shell"
description = "Runs report."
needs = ["changes"]
run = ["echo {{ steps.changes.status }}"]

[agents.claude-opus]
lifetime = "step"

[[agents.claude-opus.llm]]
provider = "claude"
model = "opus"
`,
		Files: map[string]string{
			"looprails/change.toml": `[metadata]
spec_version = "1.0.0"
name = "change"

[inputs.static]
issue = {
  description = "The issue.",
  schema = { type = "integer" }
}
slug = {
  description = "The slug.",
  schema = { type = "string" }
}

[[step.code]]
kind = "agent"
description = "Runs code."
agent = {
  name = "claude-sonnet"
}
brief = "code.md"

[agents.claude-sonnet]
lifetime = "step"

[[agents.claude-sonnet.llm]]
provider = "claude"
model = "sonnet"
`,
			"looprails/code.md": "Fix issue {{ inputs.issue }}, {{ inputs.slug }}.\n",
		},
	},
	{
		Name: "looprail-override-step", Section: "looprail", Rule: "override-step",
		Title: "An override can only replace an agent. The step has no `for_each`, so its `match` could never hold anyway; the error is about `kind`.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "batch"

[[step.change]]
kind = "looprail"
description = "Runs the change looprail."
looprail = "change.toml"

[[step.change.override]]
match = {
  hard = true
}
kind = "shell"
`,
		Files:         map[string]string{"change.toml": "[metadata]\nspec_version = \"1.0.0\"\nname = \"change\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"},
		Err:           "step.change.override.kind: an override can only replace an agent; it cannot add, remove or reorder a step",
		SchemaRejects: true,
	},
	{
		Name: "looprail-self", Section: "looprail", Rule: "looprail-self",
		Title: "A looprail may not run itself.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "loop"

[[step.again]]
kind = "looprail"
description = "Runs this looprail again."
looprail = "looprail.toml"
`,
		Err: "step.again.looprail: looprail.toml runs itself",
	},
	{
		Name: "looprail-has-no", Section: "looprail", Rule: "kind-has-no",
		Title: "A looprail step has none of the fields of the other kinds, and no `when`, `cwd`, `failover`, `on_fail` or `max_loops`.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "batch"

[[step.change]]
kind = "looprail"
description = "Runs the change looprail."
looprail = "change.toml"
when = "{{ inputs.go }}"

[inputs.static]
go = {
  description = "Whether to run it.",
  schema = { type = "boolean" }
}
`,
		Files:         map[string]string{"change.toml": "[metadata]\nspec_version = \"1.0.0\"\nname = \"change\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"},
		Err:           "step.change.when: a looprail step has no when",
		SchemaRejects: true,
	},
	{
		Name: "looprail-outputs", Section: "looprail-outputs",
		Title: "build.toml hands back what it built, and the caller reads it as an output of its looprail step.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "release"

[[step.build]]
kind = "looprail"
description = "Runs the build looprail."
looprail = "build.toml"

[[step.publish]]
kind = "shell"
description = "Publishes what was built."
needs = ["build"]
run = ["upload {{ steps.build.outputs.artifact }}"]
`,
		Files: map[string]string{"build.toml": `[metadata]
spec_version = "1.0.0"
name = "build"

[[step.compile]]
kind = "shell"
description = "Compiles."
run = ["go build -o out/app . && echo path=out/app >> $LOOPRAIL_OUTPUTS"]

[step.compile.outputs]
path = {
  description = "The binary.",
  schema = { type = "string" }
}

[outputs.artifact]
description = "The binary it built."
from = "{{ steps.compile.outputs.path }}"
`},
	},
	{
		Name: "looprail-output-missing", Section: "looprail-outputs", Rule: "no-such-output",
		Title: "An entry of `[outputs]` whose `from` names an output its step does not have fails, listing the ones it has.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "build"

[[step.compile]]
kind = "shell"
description = "Compiles."
run = ["go build -o out/app . && echo path=out/app >> $LOOPRAIL_OUTPUTS"]

[step.compile.outputs]
path = {
  description = "The binary.",
  schema = { type = "string" }
}

[outputs.artifact]
description = "The binary it built."
from = "{{ steps.compile.outputs.binary }}"
`,
		Err: `outputs.artifact.from: {{ steps.compile.outputs.binary }}: step "compile" has no output "binary" (it has path)`,
	},
	{
		Name: "looprail-output-unknown", Section: "looprail-outputs", Rule: "no-such-output",
		Title: "Once build.toml loads, the caller's reference to an output it does not hand back fails.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "release"

[[step.build]]
kind = "looprail"
description = "Runs the build looprail."
looprail = "build.toml"

[[step.publish]]
kind = "shell"
description = "Publishes what was built."
needs = ["build"]
run = ["upload {{ steps.build.outputs.binary }}"]
`,
		Files: map[string]string{"build.toml": `[metadata]
spec_version = "1.0.0"
name = "build"

[[step.compile]]
kind = "shell"
description = "Compiles."
run = ["go build -o out/app . && echo path=out/app >> $LOOPRAIL_OUTPUTS"]

[step.compile.outputs]
path = {
  description = "The binary.",
  schema = { type = "string" }
}

[outputs.artifact]
description = "The binary it built."
from = "{{ steps.compile.outputs.path }}"
`},
		Err: `step.publish.run[0]: {{ steps.build.outputs.binary }}: step "build" has no output "binary" (it has artifact)`,
	},
	{
		Name: "looprail-output-from", Section: "looprail-outputs", Rule: "looprail-output-from",
		Title: "`from` is one reference to a step's outputs, with nothing around it.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "build"

[[step.compile]]
kind = "shell"
description = "Compiles."
run = ["go build -o out/app ."]

[outputs.passed]
description = "Whether it compiled."
from = "{{ steps.compile.status }}"
`,
		Err: "outputs.passed.from: must be one reference to a step's outputs or to the state, such as {{ steps.build.outputs.path }} or {{ state.errors }}",
	},
	{
		Name: "metadata", Section: "metadata",
		Title: "A file that says which spec it is written to.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "hello"
description = "Prints a greeting."

[[step.hello]]
kind = "shell"
description = "Prints a greeting."
run = ["echo hello"]
`,
	},
	{
		Name: "config", Section: "config",
		Title: "Turning a setting on.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "config"

[config]
enable_nix = true

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`,
	},
	{
		Name: "limits", Section: "limits",
		Title: "Limits by key.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "limits"

[limits.shell]
max_parallel = 4

[limits.agent.claude-agent-acp]
max_parallel = 2

[limits.decision-model.typesafe]
max_parallel = 1

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`,
	},
	{
		Name: "limits-provider", Section: "limits", Rule: "provider",
		Title: "A decision-model limit must name a provider.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "limits"

[limits.decision-model.gpt]
max_parallel = 1

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`,
		Err: `limits.decision-model.gpt: "gpt" is not a provider; use one of typesafe, commandcode, opencode, openrouter, openai, google, or a [decision-providers.<name>] of the file`,
	},
	{
		Name: "operator", Section: "operator",
		Title: "An operator on a named agent, with a brief of its own, a shorter wait before it checks on a quiet step, a status update every 5 minutes, and a budget.",
		TOML: `
[metadata]
spec_version = "1.1.2"
name = "tests"

[operator]
agent = { name = "claude-sonnet" }
brief = "briefs/operator.md"
stuck_after = "15m"
status_every = "5m"

[operator.budget]
max_turn_seconds = 600
max_tokens_per_investigation = 100000

[[step.test]]
kind = "shell"
description = "Runs the tests."
run = ["make test"]

[agents.claude-sonnet]
lifetime = "step"

[[agents.claude-sonnet.llm]]
provider = "claude"
model = "sonnet"
`,
		Files: map[string]string{"briefs/operator.md": "The tests need the fixtures in testdata/.\n"},
	},
	{
		Name: "operator-named", Section: "operator",
		Title: "An operator on a named agent, which no step names: the operator's use counts. `enabled = false` turns it off for now, and the table is still checked.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "tests"

[agents.watcher]
lifetime = "run"

[[agents.watcher.llm]]
provider = "claude"
model = "haiku"

[operator]
enabled = false
agent = { name = "watcher" }

[[step.test]]
kind = "shell"
description = "Runs the tests."
run = ["make test"]
`,
	},
	{
		Name: "operator-status-off", Section: "operator",
		Title: "An operator that posts no routine status update. It still writes its notes, investigates failures and answers questions.",
		TOML: `
[metadata]
spec_version = "1.1.2"
name = "tests"

[agents.watcher]
lifetime = "run"

[[agents.watcher.llm]]
provider = "claude"
model = "haiku"

[operator]
agent = { name = "watcher" }
status_every = "off"

[[step.test]]
kind = "shell"
description = "Runs the tests."
run = ["make test"]
`,
	},
	{
		Name: "named-agents", Section: "agents",
		Title: "A coding loop: a coder whose session lasts through the CI gate's and the review's retries, with Opus 5.5 pinned on its Claude row, and a reviewer of its own on the sonnet alias.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "code-loop"

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "codex"
model = "gpt-5.1-codex"
config = {
  effort = "high"
}

[[agents.coder.llm]]
provider = "claude"
model = "claude-opus-5-5"

[agents.reviewer]
lifetime = "step"

[[agents.reviewer.llm]]
provider = "claude"
model = "sonnet"

[[step.code]]
kind = "agent"
description = "Implements the task."
agent = {
  name = "coder"
}
brief = "briefs/code.md"

[[step.ci]]
kind = "shell-gate"
description = "Runs the tests."
needs = ["code"]
run = ["make test"]
accept_exit = [0]
on_fail = "code"
max_loops = 5

[[step.review]]
kind = "agent-gate"
description = "Reviews the change."
needs = ["ci"]
agent = {
  name = "reviewer"
}
brief = "briefs/review.md"
accept = "accept"
on_fail = "code"
max_loops = 2
`,
		Files: map[string]string{"briefs/code.md": "Implement the task.\n", "briefs/review.md": "Review the change.\n"},
	},
	{
		Name: "harnesses", Section: "providers",
		Title: "An extra harness, a model reached through `goose`, and a second named agent beside them.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "triage"

[harnesses.amp]
command = ["amp-acp"]

[agents.triager]
lifetime = "run"

[[agents.triager.llm]]
provider = "amp"

[[agents.triager.llm]]
provider = "goose"
model = "llama-3.3-70b-versatile"

[[step.triage]]
kind = "agent"
description = "Sorts the issues."
agent = {
  name = "triager"
}
brief = "brief.md"

[[step.second]]
kind = "agent-gate"
description = "Checks the sorting."
needs = ["triage"]
agent = {
  name = "claude-opus"
}
brief = "brief.md"
accept = "ok"

[agents.claude-opus]
lifetime = "step"

[[agents.claude-opus.llm]]
provider = "claude"
model = "opus"
`,
		Files: map[string]string{"brief.md": "Do it.\n"},
	},
	{
		Name: "nested-agents", Section: "agents",
		Title: "A looprail step whose looprail names the coder of the file that runs it: with `lifetime = \"item\"`, each item has one coder session, shared with the steps it runs.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "tickets"

[agents.coder]
lifetime = "item"

[[agents.coder.llm]]
provider = "claude"
model = "opus"

[inputs.static]
tickets = {
  description = "The tickets, as a JSON list.",
  schema = { type = "string" }
}

[[step.list]]
kind = "shell"
description = "Lists the tickets."
run = ["echo {{ inputs.tickets }}"]

[step.list.outputs]
tickets = {
  description = "The tickets.",
  schema = { type = "array" }
}

[[step.each]]
kind = "looprail"
description = "Implements each ticket."
needs = ["list"]
for_each = "{{ steps.list.outputs.tickets }}"
looprail = "implement.toml"
`,
		Files: map[string]string{
			"implement.toml": "[metadata]\nspec_version = \"1.0.0\"\nname = \"implement\"\n\n[[step.code]]\nkind = \"agent\"\ndescription = \"Implements the ticket.\"\nagent = {\n  name = \"coder\"\n}\nbrief = \"code.md\"\n",
			"code.md":        "Implement the ticket.\n",
		},
	},
}
