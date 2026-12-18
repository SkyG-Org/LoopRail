package parity

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// Consumers are the front ends that read the --std events, each with what
// it reads and what it ignores, and why. Each covers every event and field
// on its own: one consumer reading a name covers it for no other.
var Consumers = []Consumer{modelConsumer, pageConsumer, tuiConsumer, mcpConsumer}

// mcpConsumer is the MCP server of front/mcpserver. It consumes what a
// tool or a resource shows, as the std tags of its answers' fields say,
// which the field provenance check walks, so only what it ignores is
// written here.
var mcpConsumer = Consumer{
	Name:     "front/mcpserver",
	Consumes: mcpShows(),
	Ignores: map[string]string{
		"run.dir":               "RunOutput.dir, a server fact, gives the run folder from the moment the server knows it, before the run event names the same folder",
		"checkpoint.dir":        "the checkpoint request's ask says in words what the checkpoint holds, and the run folder is RunOutput.dir",
		"proceed.dir":           "the proceed request's ask says why the checkpoint no longer matches, and the run folder is RunOutput.dir",
		"closed.reply":          "which reply closed a question matters only to the process that sent it; the request leaves pending, and a since answer lists its id under closed",
		"signal.reply":          "the id of the reply a signal came in, which signal_looprail matches to its own reply: its answer says what became of the signal",
		"operator_work.current": "current is the oldest of running, for a reader that shows one turn: get_looprail_operator gives every running turn whole",
	},
}

// modelConsumer is front/model, the reducer every front end shows.
var modelConsumer = Consumer{
	Name: "front/model",
	Consumes: []string{
		"run", "run.event", "run.state", "run.title", "run.title_by", "run.dir", "run.logs", "run.checkpoint", "run.inputs",
		"run.pause", "run.controls", "run.operator", "run.resume",
		"run.signals", "run.signals.step", "run.signals.item", "run.signals.kept", "run.signals.kept.fail", "run.signals.kept.message",

		"design", "design.event", "design.looprail", "design.description", "design.path", "design.limits",
		"design.steps", "design.steps.step", "design.steps.kind", "design.steps.description", "design.steps.needs",
		"design.steps.on_fail", "design.steps.for_each", "design.steps.brief", "design.steps.agents",
		"design.steps.runs", "design.steps.runs.looprail", "design.steps.runs.description", "design.steps.runs.path",
		"design.agents", "design.agents.name", "design.agents.lifetime", "design.agents.files",
		"design.agents.llm", "design.agents.llm.provider", "design.agents.llm.model", "design.agents.llm.command",
		"design.state", "design.state.name", "design.state.description", "design.state.default", "design.state.schema",
		"design.steps.state", "design.steps.state_file", "design.steps.takes", "design.steps.takes.step", "design.steps.takes.output",
		"design.steps.runs.state", "design.steps.runs.state.name",
		"design.steps.runs.state.description", "design.steps.runs.state.default", "design.steps.runs.state.schema",
		"design.steps.runs.state_outputs",
		"design.steps.wait", "design.steps.wait.until", "design.steps.wait.timeout", "design.steps.wait.retries",
		"design.steps.wait.retry_delay", "design.steps.wait.path", "design.steps.wait.delete_file", "design.steps.wait.command",
		"design.steps.wait.api", "design.steps.wait.api.url", "design.steps.wait.api.method", "design.steps.wait.api.poll",
		"design.steps.wait.api.wait_status", "design.steps.wait.api.fail_status", "design.steps.wait.api.max_unanswered",
		"design.steps.max_loops", "design.steps.runtime",

		"migrate", "migrate.event", "migrate.file", "migrate.from_version", "migrate.to_version",
		"migrate.files", "migrate.files.path", "migrate.files.version", "migrate.files.step",
		"migrate.files.automatic", "migrate.files.by_hand", "migrate.files.diff", "migrate.files.tracked",
		"migrate.files.dirty", "migrate.files.backup", "migrate.files.writable",
		"migrate.files.places", "migrate.files.places.fix", "migrate.files.places.text",
		"migrate.files.places.field", "migrate.files.places.line",
		"migrate.warnings", "migrate.warnings.path", "migrate.warnings.step", "migrate.warnings.kind",
		"migrate.warnings.version", "migrate.warnings.messages",

		"migrated", "migrated.event", "migrated.file", "migrated.to_version", "migrated.by_hand",
		"migrated.files", "migrated.files.path", "migrated.files.backup", "migrated.files.by_hand",

		"confirm", "confirm.event", "confirm.file", "confirm.inputs", "confirm.inputs.name",
		"confirm.inputs.description", "confirm.inputs.default", "confirm.inputs.schema", "confirm.inputs.value", "confirm.inputs.source",
		"confirm.agents", "confirm.agents.name", "confirm.agents.models", "confirm.agents.pinned",
		"confirm.limits", "confirm.limits.key", "confirm.limits.max", "confirm.limits.source",
		"confirm.kinds", "confirm.kinds.key", "confirm.kinds.max", "confirm.kinds.source",

		"inputs", "inputs.event", "inputs.fields", "inputs.fields.name", "inputs.fields.description",
		"inputs.fields.default", "inputs.fields.schema",

		"error", "error.event", "error.error", "error.field", "error.id", "error.step", "error.message", "error.reply",
		"error.migrate", "error.migrate.event", "error.migrate.file", "error.migrate.from_version", "error.migrate.to_version",
		"error.migrate.files", "error.migrate.files.path", "error.migrate.files.version", "error.migrate.files.step",
		"error.migrate.files.automatic", "error.migrate.files.by_hand", "error.migrate.files.diff", "error.migrate.files.tracked",
		"error.migrate.files.dirty", "error.migrate.files.backup", "error.migrate.files.writable",
		"error.migrate.files.places", "error.migrate.files.places.fix", "error.migrate.files.places.text",
		"error.migrate.files.places.field", "error.migrate.files.places.line",
		"error.migrate.warnings", "error.migrate.warnings.path", "error.migrate.warnings.step", "error.migrate.warnings.kind",
		"error.migrate.warnings.version", "error.migrate.warnings.messages",

		"checkpoint", "checkpoint.event", "checkpoint.dir", "checkpoint.saved", "checkpoint.finished",
		"proceed", "proceed.event", "proceed.dir", "proceed.why",
		"authorize", "authorize.event", "authorize.id", "authorize.file", "authorize.step", "authorize.redirect", "authorize.servers",
		"authorize.servers.name", "authorize.servers.url", "authorize.servers.issuer", "authorize.servers.scopes", "authorize.servers.state",
		"authorize.servers.link", "authorize.servers.error", "authorize.intake",
		"authorize.harnesses", "authorize.harnesses.name", "authorize.harnesses.command", "authorize.harnesses.agents",
		"authorize.harnesses.state", "authorize.harnesses.methods", "authorize.harnesses.methods.id", "authorize.harnesses.methods.name",
		"authorize.harnesses.methods.description", "authorize.harnesses.methods.type", "authorize.harnesses.methods.args",
		"authorize.harnesses.method", "authorize.harnesses.link", "authorize.harnesses.redirect", "authorize.harnesses.terminal",
		"authorize.harnesses.hint", "authorize.harnesses.skippable", "authorize.harnesses.error",

		"step", "step.event", "step.step", "step.loop_path", "step.item", "step.status", "step.loops", "step.accepted", "step.error",
		"step.outcome", "step.started_at", "step.finished_at", "step.model", "step.brief", "step.input", "step.output",
		"step.tokens", "step.tokens.in", "step.tokens.out", "step.tokens.context", "step.tokens.unknown",
		"step.changes", "step.changes.added", "step.changes.removed", "step.changes.files_read",
		"step.run_changes", "step.run_changes.added", "step.run_changes.removed", "step.run_changes.files_read",
		"step.files", "step.files.read", "step.files.read_dropped", "step.files.edited", "step.files.edited_dropped",
		"step.files.commands", "step.files.commands_dropped",
		"step.waiting", "step.retry", "step.feedback", "step.session", "step.log", "step.output_log", "step.start_state",
		"step.outputs", "step.outputs.<name>", "step.label", "step.tools", "step.note", "step.failover",

		"state", "state.event", "state.run", "state.loop_path", "state.values", "state.change", "state.change.step",
		"state.change.loop", "state.change.item", "state.change.op", "state.change.name", "state.change.at",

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

		"closed", "closed.event", "closed.id",

		"operator", "operator.event", "operator.kind", "operator.step", "operator.item", "operator.text",
		"operator.tokens", "operator.tokens.in", "operator.tokens.out", "operator.tokens.context", "operator.tokens.unknown",
		"operator.seconds", "operator.verdict", "operator.edited", "operator.plain",
		"operator.headline", "operator.detail", "operator.worries", "operator.eta", "operator.eta.from", "operator.eta.to",
		"operator.eta.basis", "operator.eta.source", "operator.eta.check", "operator.confidence", "operator.report",

		"operator_work", "operator_work.event", "operator_work.current", "operator_work.current.id",
		"operator_work.current.kind", "operator_work.current.step", "operator_work.current.item",
		"operator_work.current.ask", "operator_work.current.queued", "operator_work.current.started",
		"operator_work.current.dir", "operator_work.current.reply", "operator_work.current.steps", "operator_work.running",
		"operator_work.queue",

		"operator_turn", "operator_turn.event", "operator_turn.turn", "operator_turn.turn.id", "operator_turn.turn.kind",
		"operator_turn.turn.step", "operator_turn.turn.item", "operator_turn.turn.ask", "operator_turn.turn.queued",
		"operator_turn.turn.started", "operator_turn.turn.ended", "operator_turn.turn.outcome",
		"operator_turn.turn.verdict", "operator_turn.turn.error", "operator_turn.turn.dir", "operator_turn.turn.reply",
		"operator_turn.turn.steps",

		"limits", "limits.event", "limits.limits", "limits.limits.max", "limits.limits.in_use", "limits.limits.waiting",

		"done", "done.event", "done.exit", "done.end", "done.changes", "done.changes.added", "done.changes.removed",
		"done.changes.files_edited", "done.changes.files_read", "done.outputs", "done.wait_ms",
	},
	Ignores: map[string]string{
		"closed.reply": "which reply closed a question matters only to the process that sent it, which knows its own ids; the model only closes the question",
		"signal":       "what became of a signal matters only to the process that sent it, which waits for its reply; the step event that follows a taken signal shows what it did to the step",
	},
}

// manifest is every event and every field of one, as the Stdio protocol
// section of the site's /guide/ page lists them: step, step.tokens, step.tokens.in, ...
func manifest(t *testing.T) []string {
	t.Helper()
	names, err := manifestNames()
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// manifestNames is manifest, or why the protocol cannot be read.
func manifestNames() ([]string, error) {
	msgs, err := events.Protocol()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, m := range msgs {
		if m.Direction != events.DirEvent {
			continue
		}
		names = append(names, m.Name)
		for _, f := range m.Fields {
			names = append(names, m.Name+"."+f.Name)
		}
	}
	return names, nil
}

// covers says whether ignoring or consuming decl covers name. Consuming
// covers only the name itself; ignoring covers what is under it too.
func covers(decl, name string, ignored bool) bool {
	return decl == name || ignored && strings.HasPrefix(name, decl+".")
}

// uncovered is each name of the manifest that a consumer neither consumes
// nor ignores, consumer by consumer: another consumer reading the name
// covers it for none but itself.
func uncovered(names []string, consumers []Consumer) []string {
	var out []string
	for _, c := range consumers {
		for _, name := range names {
			if slices.Contains(c.Consumes, name) || slices.ContainsFunc(slices.Collect(maps.Keys(c.Ignores)), func(d string) bool { return covers(d, name, true) }) {
				continue
			}
			out = append(out, c.Name+" neither consumes nor ignores "+name)
		}
	}
	return out
}

// declarationProblems is each name a consumer declares that is not in the
// manifest, and each ignore with no reason.
func declarationProblems(names []string, consumers []Consumer) []string {
	var out []string
	for _, c := range consumers {
		for _, d := range c.Consumes {
			if !slices.Contains(names, d) {
				out = append(out, c.Name+" consumes "+d+", which is no event or field")
			}
		}
		for d, why := range c.Ignores {
			if !slices.Contains(names, d) {
				out = append(out, c.Name+" ignores "+d+", which is no event or field")
			}
			if strings.TrimSpace(why) == "" {
				out = append(out, c.Name+" ignores "+d+" with no reason")
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestEveryEventAndFieldIsConsumedOrIgnored(t *testing.T) {
	names := manifest(t)
	for _, p := range declarationProblems(names, Consumers) {
		t.Error(p)
	}
	for _, gap := range uncovered(names, Consumers) {
		t.Error(gap)
	}
}

// Each field of the design the page consumes is read, as its last name, by
// the one script designReaders names for it, or else by pageScript, and the
// script that draws the looprail reads none of a looprail step's runs the
// page ignores.
func TestThePageReadsWhatItConsumesOfTheDesign(t *testing.T) {
	scripts := map[string]string{}
	read := func(path string) string {
		if s, ok := scripts[path]; ok {
			return s
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		scripts[path] = string(b)
		return scripts[path]
	}
	for _, name := range pageConsumer.Consumes {
		if !strings.HasPrefix(name, "design.") {
			continue
		}
		path, ok := designReaders[name]
		if !ok {
			path = pageScript
		}
		field := name[strings.LastIndex(name, ".")+1:]
		if !readsField(read(path), field) {
			t.Errorf("the page consumes %s, which %s never reads as .%s", name, path, field)
		}
	}
	for name := range designReaders {
		if !slices.Contains(pageConsumer.Consumes, name) {
			t.Errorf("designReaders names a script for %s, which the page does not consume", name)
		}
	}
	script := read(pageScript)
	for name := range pageConsumer.Ignores {
		if field, ok := strings.CutPrefix(name, "design.steps.runs."); ok && strings.Contains(script, "runs."+field) {
			t.Errorf("%s reads %s, which the page declares it ignores", pageScript, name)
		}
	}
}

// readsField reports whether script reads field as a property, .field with
// no more of a name after it, so .step is not read by .steps.
func readsField(script, field string) bool {
	return regexp.MustCompile(`\.` + regexp.QuoteMeta(field) + `\b`).MatchString(script)
}

// A design field the page consumes passes only when the script named for
// it reads it: another script, or a longer name, reading it does not count.
func TestTheDesignCheckReadsTheNamedScript(t *testing.T) {
	if readsField("s.steps.map(f)", "step") {
		t.Error(".steps reads .step")
	}
	if !readsField("w.api.url", "url") || !readsField("row(w.until)", "until") {
		t.Error("a property read is missed")
	}
	detail, err := os.ReadFile(detailScript)
	if err != nil {
		t.Fatal(err)
	}
	if readsField(strings.ReplaceAll(string(detail), ".max_unanswered", ".gone"), "max_unanswered") {
		t.Errorf("%s reads .max_unanswered after it is removed", detailScript)
	}
}

func TestTheManifestHoldsEveryEventAndItsFields(t *testing.T) {
	names := manifest(t)
	for _, want := range []string{"step", "step.tokens.in", "question.failure.operator.fix.commands", "done.exit", "step.output_log"} {
		if !slices.Contains(names, want) {
			t.Errorf("the manifest has no %s", want)
		}
	}
	for _, reply := range []string{"answer", "answer.text", "continue"} {
		if slices.Contains(names, reply) {
			t.Errorf("the manifest holds the reply %s", reply)
		}
	}
}

func TestCoverageNamesWhatNoConsumerReads(t *testing.T) {
	names := []string{"trail", "trail.step", "trail.text", "step", "step.tokens", "step.tokens.in", "step.tokens.out"}
	consumers := []Consumer{
		{Name: "page", Consumes: []string{"step", "step.tokens", "step.tokens.in", "step.tokens.out"}, Ignores: map[string]string{"trail": "it shows no trail"}},
		{Name: "tui", Consumes: []string{"trail.nope", "step", "step.tokens"}, Ignores: map[string]string{"step.gone": "", "trail": "it shows no trail"}},
	}
	// The page reads step.tokens.in and step.tokens.out, which covers them
	// for the page alone.
	want := []string{"tui neither consumes nor ignores step.tokens.in", "tui neither consumes nor ignores step.tokens.out"}
	if got := uncovered(names, consumers); !slices.Equal(got, want) {
		t.Errorf("uncovered %q, want %q", got, want)
	}
	want = []string{"tui consumes trail.nope, which is no event or field", "tui ignores step.gone with no reason", "tui ignores step.gone, which is no event or field"}
	if got := declarationProblems(names, consumers); !slices.Equal(got, want) {
		t.Errorf("problems %q, want %q", got, want)
	}
}

// A field added to an event fails the check, naming the field and each
// consumer, until every consumer consumes or ignores it: the model, the
// page and the TUI deciding on it leaves MCP, which still fails.
func TestANewFieldIsUncoveredUntilEachConsumerDecides(t *testing.T) {
	names := append(manifest(t), "step.new_field")
	var want []string
	for _, c := range Consumers {
		want = append(want, c.Name+" neither consumes nor ignores step.new_field")
	}
	if got := uncovered(names, Consumers); !slices.Equal(got, want) {
		t.Errorf("uncovered %q, want %q", got, want)
	}
	var decided []Consumer
	for _, c := range Consumers {
		if c.Name != mcpConsumer.Name {
			c.Consumes = append(slices.Clone(c.Consumes), "step.new_field")
		}
		decided = append(decided, c)
	}
	want = []string{"front/mcpserver neither consumes nor ignores step.new_field"}
	if got := uncovered(names, decided); !slices.Equal(got, want) {
		t.Errorf("with every consumer but MCP deciding, uncovered %q, want %q", got, want)
	}
}
