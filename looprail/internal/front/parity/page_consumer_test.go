package parity

// pageScript is the TypeScript source of the script of the live page that
// reads the design event itself, from the server's design message, which
// carries it as it came. stateScript and stateViewScript read the design's
// state, and detailScript a wait step's settings.
const (
	pageScript      = "../ts/expert/state/live-design.ts"
	stateScript     = "../ts/expert/state/live-state.ts"
	stateViewScript = "../ts/expert/state/live-state-view.ts"
	detailScript    = "../ts/expert/detail/live-detail.ts"
)

// designReaders names, for each field of the design the page consumes that
// pageScript does not read, the one script that reads it. Every other field
// the page consumes of the design, pageScript reads.
var designReaders = map[string]string{
	"design.state":                         stateScript,
	"design.state.name":                    stateScript,
	"design.state.description":             stateViewScript,
	"design.state.default":                 stateScript,
	"design.state.schema":                  stateScript,
	"design.steps.state":                   stateScript,
	"design.steps.state_file":              stateScript,
	"design.steps.takes":                   stateScript,
	"design.steps.takes.step":              stateScript,
	"design.steps.takes.output":            stateScript,
	"design.steps.runs.state":              stateScript,
	"design.steps.runs.state.name":         stateScript,
	"design.steps.runs.state.description":  stateViewScript,
	"design.steps.runs.state.default":      stateScript,
	"design.steps.runs.state.schema":       stateScript,
	"design.steps.runs.state_outputs":      stateScript,
	"design.steps.wait":                    detailScript,
	"design.steps.wait.until":              detailScript,
	"design.steps.wait.timeout":            detailScript,
	"design.steps.wait.retries":            detailScript,
	"design.steps.wait.retry_delay":        detailScript,
	"design.steps.wait.path":               detailScript,
	"design.steps.wait.delete_file":        detailScript,
	"design.steps.wait.command":            detailScript,
	"design.steps.wait.api":                detailScript,
	"design.steps.wait.api.url":            detailScript,
	"design.steps.wait.api.method":         detailScript,
	"design.steps.wait.api.poll":           detailScript,
	"design.steps.wait.api.wait_status":    detailScript,
	"design.steps.wait.api.fail_status":    detailScript,
	"design.steps.wait.api.max_unanswered": detailScript,
}

// pageConsumer is the live page: front/web and its scripts. It declares
// every event and field: the design as the script that draws the looprail
// reads it, and the rest as the page shows what front/web sends it, which
// it builds from front/model, or acts on it to answer what the page posts.
var pageConsumer = Consumer{
	Name: "page",
	Consumes: []string{
		"run", "run.event", "run.state", "run.title", "run.dir", "run.checkpoint", "run.inputs", "run.pause", "run.controls",
		"run.operator", "run.resume",
		"run.signals", "run.signals.step", "run.signals.item", "run.signals.kept", "run.signals.kept.fail", "run.signals.kept.message",

		"design",
		"design.looprail", "design.description", "design.path", "design.limits",
		"design.steps", "design.steps.step", "design.steps.kind", "design.steps.description", "design.steps.needs",
		"design.steps.on_fail", "design.steps.for_each", "design.steps.brief", "design.steps.agents",
		"design.steps.max_loops", "design.steps.runtime",
		"design.steps.runs", "design.steps.runs.looprail", "design.steps.runs.path",
		"design.agents", "design.agents.name", "design.agents.lifetime", "design.agents.files",
		"design.agents.llm", "design.agents.llm.provider", "design.agents.llm.model", "design.agents.llm.command",
		"design.state", "design.state.name", "design.state.description", "design.state.default", "design.state.schema",
		"design.steps.state", "design.steps.state_file", "design.steps.takes", "design.steps.takes.step", "design.steps.takes.output",
		"design.steps.runs.state", "design.steps.runs.state.name", "design.steps.runs.state.description",
		"design.steps.runs.state.default", "design.steps.runs.state.schema", "design.steps.runs.state_outputs",
		"design.steps.wait", "design.steps.wait.until", "design.steps.wait.timeout", "design.steps.wait.retries",
		"design.steps.wait.retry_delay", "design.steps.wait.path", "design.steps.wait.delete_file", "design.steps.wait.command",
		"design.steps.wait.api", "design.steps.wait.api.url", "design.steps.wait.api.method", "design.steps.wait.api.poll",
		"design.steps.wait.api.wait_status", "design.steps.wait.api.fail_status", "design.steps.wait.api.max_unanswered",

		"migrate", "migrate.event", "migrate.file", "migrate.from_version", "migrate.to_version",
		"migrate.files", "migrate.files.path", "migrate.files.version", "migrate.files.step",
		"migrate.files.automatic", "migrate.files.by_hand", "migrate.files.diff", "migrate.files.tracked",
		"migrate.files.dirty", "migrate.files.backup", "migrate.files.writable",
		"migrate.files.places", "migrate.files.places.fix", "migrate.files.places.text",
		"migrate.files.places.field", "migrate.files.places.line",
		"migrate.warnings", "migrate.warnings.path", "migrate.warnings.step", "migrate.warnings.kind",
		"migrate.warnings.version", "migrate.warnings.messages",

		"migrated", "migrated.event",

		"confirm", "confirm.event", "confirm.file", "confirm.inputs", "confirm.inputs.name",
		"confirm.inputs.description", "confirm.inputs.default", "confirm.inputs.schema", "confirm.inputs.value", "confirm.inputs.source",
		"confirm.agents", "confirm.agents.name", "confirm.agents.models", "confirm.agents.pinned",
		"confirm.limits", "confirm.limits.key", "confirm.limits.max", "confirm.limits.source",
		"confirm.kinds", "confirm.kinds.key", "confirm.kinds.max", "confirm.kinds.source",

		"inputs", "inputs.event", "inputs.fields", "inputs.fields.name", "inputs.fields.description",
		"inputs.fields.default", "inputs.fields.schema",

		"error", "error.event", "error.error", "error.field", "error.id", "error.message", "error.reply",

		"checkpoint", "checkpoint.event", "checkpoint.dir", "checkpoint.saved", "checkpoint.finished",

		"proceed", "proceed.event", "proceed.dir", "proceed.why",

		"authorize", "authorize.event", "authorize.id", "authorize.file", "authorize.step", "authorize.redirect",
		"authorize.servers", "authorize.servers.name", "authorize.servers.url", "authorize.servers.issuer", "authorize.servers.scopes",
		"authorize.servers.state", "authorize.servers.link", "authorize.servers.error",
		"authorize.harnesses", "authorize.harnesses.name", "authorize.harnesses.command", "authorize.harnesses.agents",
		"authorize.harnesses.state", "authorize.harnesses.methods", "authorize.harnesses.methods.id", "authorize.harnesses.methods.name",
		"authorize.harnesses.methods.description", "authorize.harnesses.methods.type", "authorize.harnesses.method",
		"authorize.harnesses.link", "authorize.harnesses.redirect", "authorize.harnesses.terminal", "authorize.harnesses.hint",
		"authorize.harnesses.skippable", "authorize.harnesses.error",

		"step", "step.event", "step.step", "step.loop_path", "step.item", "step.status", "step.loops", "step.accepted", "step.error",
		"step.outcome", "step.started_at", "step.finished_at", "step.model", "step.output",
		"step.tokens", "step.tokens.in", "step.tokens.out", "step.tokens.context", "step.tokens.unknown",
		"step.changes", "step.changes.added", "step.changes.removed", "step.changes.files_read",
		"step.run_changes", "step.run_changes.added", "step.run_changes.removed", "step.run_changes.files_read",
		"step.files", "step.files.read", "step.files.read_dropped", "step.files.edited", "step.files.edited_dropped",
		"step.files.commands", "step.files.commands_dropped",
		"step.waiting", "step.retry", "step.feedback", "step.output_log", "step.start_state",
		"step.outputs", "step.outputs.<name>", "step.label", "step.tools", "step.note",

		"state", "state.event", "state.run", "state.loop_path", "state.values", "state.change", "state.change.step",
		"state.change.loop", "state.change.item", "state.change.name", "state.change.at",

		"question", "question.event", "question.id", "question.step", "question.item", "question.ask", "question.choices", "question.about",
		"question.failure", "question.failure.error", "question.failure.output", "question.failure.log",
		"question.failure.summary", "question.failure.reply", "question.failure.session_error",
		"question.failure.operator", "question.failure.operator.verdict", "question.failure.operator.what_happened",
		"question.failure.operator.likely_cause", "question.failure.operator.confidence",
		"question.failure.operator.recommended", "question.failure.operator.recommended.choice",
		"question.failure.operator.recommended.text", "question.failure.operator.recommended.evidence",
		"question.failure.operator.fix", "question.failure.operator.fix.number", "question.failure.operator.fix.kind",
		"question.failure.operator.fix.description", "question.failure.operator.fix.commands",
		"question.failure.operator.fix.script", "question.failure.operator.fix.verify",
		"question.failure.operator.fix.brief", "question.failure.operator.fix.reverts", "question.failure.operator.fix.checked",
		"question.failure.operator.access_missing",
		"question.failure.operator.access_missing.what", "question.failure.operator.access_missing.why",
		"question.failure.operator.would_help", "question.failure.operator.looked_at", "question.failure.operator.ruled_out",
		"question.source", "question.kind", "question.options", "question.options.id", "question.options.label",
		"question.options.description", "question.options.group", "question.options.selected", "question.schema", "question.default", "question.attachments",
		"question.attachments.path", "question.attachments.label", "question.attachments.size", "question.attachments.type",
		"question.proposal", "question.proposal.value", "question.proposal.text", "question.proposal.evidence",
		"question.command", "question.command.run", "question.command.cwd", "question.command.why",
		"question.waiting_on", "question.description", "question.until", "question.since",
		"question.attempt", "question.attempts", "question.timeout", "question.timeout_at", "question.retry_at",
		"question.takes_signal", "question.runs", "question.api", "question.api.requests", "question.api.status",
		"question.api.unanswered", "question.api.max_unanswered", "question.api.next_at",

		"closed", "closed.event", "closed.id", "closed.reply",

		"signal", "signal.event", "signal.outcome", "signal.reply",

		"operator", "operator.event", "operator.kind", "operator.step", "operator.text",
		"operator.headline", "operator.detail", "operator.worries", "operator.eta", "operator.eta.from", "operator.eta.to",
		"operator.eta.basis", "operator.eta.source", "operator.eta.check", "operator.confidence", "operator.report", "operator.plain",

		"operator_work", "operator_work.event", "operator_work.current", "operator_work.current.id",
		"operator_work.current.kind", "operator_work.current.step", "operator_work.current.item",
		"operator_work.current.ask", "operator_work.current.queued", "operator_work.current.started",
		"operator_work.current.dir", "operator_work.current.steps", "operator_work.running",
		"operator_work.queue",

		"operator_turn", "operator_turn.event", "operator_turn.turn", "operator_turn.turn.id", "operator_turn.turn.kind",
		"operator_turn.turn.step", "operator_turn.turn.item", "operator_turn.turn.ask", "operator_turn.turn.queued",
		"operator_turn.turn.started", "operator_turn.turn.ended", "operator_turn.turn.outcome",
		"operator_turn.turn.verdict", "operator_turn.turn.error", "operator_turn.turn.dir", "operator_turn.turn.reply",
		"operator_turn.turn.steps",

		"limits", "limits.event", "limits.limits", "limits.limits.max", "limits.limits.in_use", "limits.limits.waiting",

		"done", "done.event", "done.exit", "done.end", "done.changes", "done.changes.added", "done.changes.removed",
		"done.changes.files_edited", "done.changes.files_read", "done.outputs",
	},
	Ignores: map[string]string{
		"run.title_by": "the page shows the run's title, not who set it",
		"run.logs":     "the page reads the run's records through the server, which finds them in the run folder",

		"authorize.intake":                 "the page posts a harness's paste or input to the server, whose reply hands it to the intake; the page never reaches the intake itself",
		"authorize.harnesses.methods.args": "a terminal method's args run in a terminal, which the TUI hands over; the page runs no command",

		"design.event":                  "the server's message names the design by its type",
		"design.steps.runs.description": "the card of a looprail step names the looprail it runs and its file, and the Line shows its own steps",

		"migrated.file":       "the page says only that the files were updated, as the offer it showed lists them",
		"migrated.to_version": "the page says only that the files were updated, as the offer it showed lists them",
		"migrated.by_hand":    "the page says only that the files were updated, as the offer it showed lists them",
		"migrated.files":      "the page says only that the files were updated, as the offer it showed lists them",

		"error.step":    "the page shows a refusal by the reply it posted, not by the step the answer named",
		"error.migrate": "the page shows only the errors that refuse what it posted, and an older spec run refuses nothing it posted",

		"step.brief":    "the page shows the brief the design names, which it reads through the server",
		"step.input":    "the page shows what a step was given from its log records",
		"step.session":  "the page does not say why a step's agent started a new session",
		"step.log":      "the page reads a step's records through the server, by the step's name, not its log folder",
		"step.failover": "the page shows a failure by the step's status and the question it asks, not by how it was handled",

		"state.change.op": "the page shows whether each change set or appended from the run's log records",

		"signal.signal": "the page names the step by the signal it posted",

		"operator.item":    "the page puts the operator's note on the step, whichever of its items the event names",
		"operator.tokens":  "the page shows what an operator turn did, not what it spent",
		"operator.seconds": "the page times an operator turn by its start and end, as operator_turn has them",
		"operator.verdict": "the page shows how an investigation ended from its turn and the failure's operator response",
		"operator.edited":  "the page does not say whether a person edited the fix they ran",

		"operator_work.current.reply": "the page finds the turn its ask made by operator_turn's reply, once the turn ends",

		"done.wait_ms": "the page shows how long each wait step waited, not the session's total",
	},
}
