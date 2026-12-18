package parity

// tuiConsumer is the TUI of front/tui. It draws front/model's Run, so it
// reads no event itself; it consumes a name when one of its panes, its
// status bar or its end summary shows what the model made of it, or acts
// on it. The one event it reads beside the model is signal, through
// front/attach, which answers the release or failure its detail sends.
var tuiConsumer = Consumer{
	Name: "front/tui",
	Consumes: []string{
		"design", "design.event", "design.looprail", "design.limits",
		"design.steps", "design.steps.step", "design.steps.kind", "design.steps.description", "design.steps.on_fail",
		"design.steps.for_each", "design.steps.runtime", "design.steps.takes", "design.steps.takes.step", "design.steps.takes.output",
		"design.steps.wait", "design.steps.wait.until", "design.steps.wait.timeout", "design.steps.wait.retries",
		"design.steps.wait.retry_delay", "design.steps.wait.path", "design.steps.wait.delete_file", "design.steps.wait.command",
		"design.steps.wait.api", "design.steps.wait.api.url", "design.steps.wait.api.method", "design.steps.wait.api.poll",
		"design.steps.wait.api.wait_status", "design.steps.wait.api.fail_status", "design.steps.wait.api.max_unanswered",
		"design.agents", "design.agents.name", "design.agents.lifetime",
		"design.agents.llm", "design.agents.llm.provider", "design.agents.llm.model", "design.agents.llm.command",

		"run", "run.event", "run.state", "run.title", "run.dir", "run.checkpoint", "run.inputs",
		"run.pause", "run.controls", "run.operator", "run.resume",
		"run.signals", "run.signals.step", "run.signals.item", "run.signals.kept", "run.signals.kept.fail", "run.signals.kept.message",

		"migrate", "migrate.event", "migrate.file", "migrate.from_version", "migrate.to_version",
		"migrate.files", "migrate.files.path", "migrate.files.step",
		"migrate.files.automatic", "migrate.files.by_hand", "migrate.files.diff", "migrate.files.tracked",
		"migrate.files.dirty", "migrate.files.backup", "migrate.files.writable",
		"migrate.files.places", "migrate.files.places.fix", "migrate.files.places.text",
		"migrate.files.places.field", "migrate.files.places.line",
		"migrate.warnings", "migrate.warnings.path", "migrate.warnings.step", "migrate.warnings.kind",
		"migrate.warnings.version", "migrate.warnings.messages",

		"migrated", "migrated.event", "migrated.by_hand",

		"confirm", "confirm.event", "confirm.file", "confirm.inputs", "confirm.inputs.name",
		"confirm.inputs.description", "confirm.inputs.default", "confirm.inputs.schema", "confirm.inputs.value", "confirm.inputs.source",
		"confirm.agents", "confirm.agents.name", "confirm.agents.models", "confirm.agents.pinned",
		"confirm.limits", "confirm.limits.key", "confirm.limits.max", "confirm.limits.source",
		"confirm.kinds", "confirm.kinds.key", "confirm.kinds.max", "confirm.kinds.source",

		"inputs", "inputs.event", "inputs.fields", "inputs.fields.name", "inputs.fields.description",
		"inputs.fields.default", "inputs.fields.schema",

		"error", "error.event", "error.error", "error.field", "error.message", "error.reply",

		"checkpoint", "checkpoint.event", "checkpoint.dir", "checkpoint.saved", "checkpoint.finished",
		"authorize", "authorize.event", "authorize.id", "authorize.file", "authorize.step", "authorize.servers", "authorize.servers.name",
		"authorize.servers.url", "authorize.servers.issuer", "authorize.servers.scopes", "authorize.servers.state", "authorize.servers.link",
		"authorize.servers.error",
		"authorize.harnesses", "authorize.harnesses.name", "authorize.harnesses.command", "authorize.harnesses.agents",
		"authorize.harnesses.state", "authorize.harnesses.methods", "authorize.harnesses.methods.id", "authorize.harnesses.methods.name",
		"authorize.harnesses.methods.description", "authorize.harnesses.methods.type", "authorize.harnesses.methods.args",
		"authorize.harnesses.method", "authorize.harnesses.link", "authorize.harnesses.redirect", "authorize.harnesses.terminal",
		"authorize.harnesses.hint", "authorize.harnesses.skippable", "authorize.harnesses.error",

		"proceed", "proceed.event", "proceed.dir", "proceed.why",

		"step", "step.event", "step.step", "step.item", "step.status", "step.loops", "step.accepted", "step.error",
		"step.outcome", "step.started_at", "step.finished_at", "step.model", "step.brief", "step.input", "step.output",
		"step.tokens", "step.tokens.in", "step.tokens.out", "step.tokens.context", "step.tokens.unknown",
		"step.changes", "step.changes.added", "step.changes.removed", "step.changes.files_read",
		"step.run_changes", "step.run_changes.added", "step.run_changes.removed", "step.run_changes.files_read",
		"step.files", "step.files.read", "step.files.read_dropped", "step.files.edited", "step.files.edited_dropped",
		"step.files.commands", "step.files.commands_dropped",
		"step.waiting", "step.retry", "step.feedback", "step.log", "step.output_log",
		"step.outputs", "step.outputs.<name>", "step.label", "step.tools", "step.note",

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
		"question.options.description", "question.options.group", "question.options.selected", "question.schema", "question.default",
		"question.attachments", "question.attachments.path", "question.attachments.label", "question.attachments.size",
		"question.proposal", "question.proposal.value", "question.proposal.text", "question.proposal.evidence",
		"question.command", "question.command.run",
		"question.waiting_on", "question.description", "question.until", "question.since",
		"question.attempt", "question.attempts", "question.timeout", "question.timeout_at", "question.retry_at",
		"question.takes_signal", "question.runs", "question.api", "question.api.requests", "question.api.status",
		"question.api.unanswered", "question.api.max_unanswered", "question.api.next_at",

		"closed", "closed.event", "closed.id",

		"signal", "signal.event", "signal.outcome", "signal.reply",

		"operator", "operator.event", "operator.kind", "operator.step", "operator.text",
		"operator.headline", "operator.detail", "operator.worries", "operator.eta", "operator.eta.from", "operator.eta.to",
		"operator.eta.basis", "operator.eta.source", "operator.confidence",

		"operator_work", "operator_work.event", "operator_work.current", "operator_work.current.id",
		"operator_work.current.kind", "operator_work.current.step", "operator_work.current.item",
		"operator_work.current.ask", "operator_work.current.started",
		"operator_work.current.dir", "operator_work.current.reply", "operator_work.current.steps", "operator_work.running",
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
		"design.description":      "the header names the looprail by its name; its description is the file's",
		"design.path":             "the status bar names the run folder, where the run keeps what it did, not the looprail file",
		"design.state":            "the TUI shows no state yet, so it lists no entry of the looprail's state",
		"design.steps.needs":      "the steps pane lists the steps in the design's order, as a tree under the looprail steps that run them, and draws no edges between them",
		"design.steps.brief":      "the detail shows the brief the step event points to, the one the step's run was given",
		"design.steps.agents":     "the Setup view lists the looprail's agents, and a step's detail the model it ran on, not which agents the step names",
		"design.steps.runs":       "the TUI draws a looprail step's run as the steps under it, from their events, and names neither the looprail it runs nor its file",
		"design.steps.state":      "the TUI shows no state yet, so its steps carry no chips of the entries they write and read",
		"design.steps.state_file": "the TUI shows no state yet, so it says nothing of the state file a step gets",
		"design.steps.max_loops":  "the TUI says which run or loop a step is on, not how many it may make",
		"authorize.redirect":      "the sign-in screen says to come back to it; the redirect address is where looprail listens for the browser itself",
		"authorize.intake":        "the screen appends a harness's paste or input to the run's replies, which rundir hands to the intake; only the sign-in screen of no run posts to it itself",
		"design.agents.files":     "the Setup view shows each agent's lifetime and llm rows, not the files it is given",

		"run.title_by": "the TUI shows the title, whoever set it",
		"run.logs":     "the TUI reads the log records through front/content, which knows the log folder of the run folder it reads; the status bar names the run folder only",

		"migrate.files.version": "the offer says the oldest spec among the files, from from_version, and each file's counts, not the spec each declares",

		"migrated.file":       "once the files are updated the TUI goes on to the confirmation, and does not list what the update wrote",
		"migrated.to_version": "once the files are updated the TUI goes on to the confirmation; the offer said the spec they go to",
		"migrated.files":      "once the files are updated the TUI goes on to the confirmation, and does not list what the update wrote; a run that stopped with places left by hand prints them from the offer",

		"error.id":      "the TUI finds the refusal of what it sent by its reply's id; the model puts a refused answer's errors on the question this id names, where the TUI shows them",
		"error.step":    "the TUI says what an error says, its error, field and message; the step a not waiting answer named matters only to the process that sent it",
		"error.migrate": "a run of an older spec major that cannot start says so in its error's message, which the end summary prints; the TUI shows the files to update only from the migrate event's offer",

		"step.loop_path":   "the TUI shows the steps of a looprail step's latest loop, which the model keeps apart from those of its loops before by their loop paths, and names no loop path: it says which loop it shows by the looprail step's own",
		"step.session":     "why a step's agent got a new session is for whoever looks into its harness; the TUI shows what the step did, not how its agent's sessions went",
		"step.start_state": "the TUI shows no state yet, so its detail of a step says nothing of the state the step saw at its start",
		"step.failover":    "how a failure was handled when on_fail did not apply the TUI does not say yet: it shows the step's status, its error and what the run decided",

		"state": "the TUI shows no state yet: the runs that keep a state, their entries, values and histories are the page's State view's alone for now",

		"question.attachments.type": "a file a question shows is named by its label, path and size; its type is for a front end that opens it",
		"question.command.cwd":      "the TUI shows the command the operator asks a person to run, and lets them edit it, but not the folder it runs in",
		"question.command.why":      "the operator's question says why in its ask, which the TUI shows over the command",

		"closed.reply": "which reply closed a question matters only to the process that sent it, which knows its own ids; the TUI only sees the question leave",

		"signal.signal": "the TUI knows the step it sent the signal to, and finds the answer by its reply's id",

		"operator.item":      "the Notes list names a note by its step; the model keeps a note's item only on its list of operator events, which the TUI does not show",
		"operator.tokens":    "what an operator's turn spent the model keeps only on its list of operator events, which the TUI does not show; the tokens it shows are the steps'",
		"operator.seconds":   "the TUI says how long a turn took from the times of its operator_turn event",
		"operator.verdict":   "the TUI says how an investigation ended from its turn's verdict and from the operator's response on the failure",
		"operator.edited":    "whether a person edited a fix the model keeps only on its list of operator events, which the TUI does not show",
		"operator.report":    "the progress report is the web page's Gen view's alone: the TUI's operator pane shows the operator's status updates and notes, which say the same of the run in words",
		"operator.plain":     "who wrote a note, the operator or a rule, only the web page's Gen view marks; the TUI's Notes list shows every note as the operator's, as it did before",
		"operator.eta.check": "how the estimate is checked is for the operator's next update; the TUI shows the estimate, its confidence, who made it and its basis",

		"operator_work.current.queued": "a running turn shows how long it has run, from its start; only a queued turn shows when it was queued",

		"done.wait_ms": "the TUI shows how long each wait has waited while it waits, from its since, not the session's sum over its wait steps",
	},
}
