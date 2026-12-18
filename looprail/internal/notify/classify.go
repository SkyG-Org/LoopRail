package notify

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The forms a run shows before it starts, each a needs-input key of its
// own. Each closes once the run leaves starting, or ends.
var forms = map[string]bool{"migrate": true, "confirm": true, "inputs": true, "checkpoint": true, "proceed": true}

// operatorFailedRef is the ref every operator.failed shares, so the
// operator event and the operator_turn of one failure raise one.
const operatorFailedRef = "operator.failed"

// State is what Classify remembers between events of one run.
type State struct {
	settings Settings
	// since is when this runner started: a continued run sends the steps
	// its checkpoint marks finished, and its operator's old turns, again,
	// and those are not news.
	since time.Time

	looprail string
	title    string
	runDir   string
	resume   string
	runState string
	paused   bool
	sawRun   bool

	// open holds each question and form that waits, by its ref, and
	// whether it was shown.
	open map[string]bool
	// askedFailure holds the steps whose failure question waits, and
	// failureOf each such question's step.
	askedFailure map[string]bool
	failureOf    map[string]string
	steps        map[string]string
	seen         map[string]bool
	lastFailed   string
}

// NewState is the state of a run with settings, of the looprail named
// looprail, whose runner started at since.
func NewState(s Settings, looprail string, since time.Time) *State {
	return &State{
		settings: s, since: since, looprail: looprail,
		open: map[string]bool{}, askedFailure: map[string]bool{}, failureOf: map[string]string{}, steps: map[string]string{}, seen: map[string]bool{},
	}
}

// LooprailName is the name a notification gives the looprail at path: its
// file name without the extension.
func LooprailName(path string) string {
	if path == "" || path == "-" {
		return ""
	}
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// Classify turns one event of the run into the notifications it raises,
// closes or holds back, as the settings in st say, and updates st.
func Classify(line events.Line, st *State) []Notification {
	if line.Direction != events.DirEvent {
		return nil
	}
	switch v := line.Value.(type) {
	case *events.Design:
		if st.looprail == "" {
			st.looprail = LooprailName(v.Path)
		}
	case *events.Run:
		return st.run(v)
	case *events.Question:
		return st.question(v)
	case *events.Closed:
		return st.closeRef(v.ID)
	case *events.Step:
		return st.step(v)
	case *events.Error:
		return st.errorEvent(v)
	case *events.Operator:
		return st.operator(v)
	case *events.OperatorTurn:
		return st.operatorTurn(v)
	case *events.Done:
		return st.done(v)
	case *events.Migrated:
		return st.raise("migrated", Notification{})
	case *events.Migrate, *events.Confirm, *events.Inputs, *events.Checkpoint, *events.Proceed:
		return st.form(line.Name)
	case *events.Authorize:
		return st.authorize(v)
	}
	return nil
}

// raise is n as key, with what the run is, when key is on.
func (st *State) raise(key string, n Notification) []Notification {
	if !enabled(st.settings.Events, key) {
		return nil
	}
	return []Notification{st.fill(key, n)}
}

func (st *State) fill(key string, n Notification) Notification {
	n.Key, n.Group = key, groupOf(key)
	n.Title, n.Looprail, n.RunDir, n.Started = st.title, st.looprail, st.runDir, st.settings.Started
	if st.runDir != "" {
		n.RunID = filepath.Base(st.runDir)
	}
	if !st.settings.Detail {
		n.Detail = ""
	}
	// A done notification gets no click: the runner, which would hear it,
	// ends right after.
	if st.settings.WebURL != "" && (n.Group == GroupNeedsInput || n.Group == GroupError) && !strings.HasPrefix(key, "done.") {
		n.WebURL = st.settings.WebURL
	}
	return n
}

func (st *State) run(v *events.Run) []Notification {
	var out []Notification
	if v.State == events.RunStarting && st.runState != "" && st.runState != events.RunStarting {
		// A new session of the run: its questions start again at q1.
		out = append(out, st.closeAll()...)
	}
	if v.Title != "" {
		st.title = v.Title
	}
	if v.Dir != "" {
		st.runDir = v.Dir
	}
	st.resume = v.Resume
	st.sawRun = true
	prev := st.runState
	st.runState = v.State
	if prev == events.RunStarting && v.State != events.RunStarting {
		for _, ref := range slices.Sorted(maps.Keys(st.open)) {
			if forms[ref] {
				out = append(out, st.closeRef(ref)...)
			}
		}
	}
	if v.State == events.RunRunning && prev != events.RunRunning {
		out = append(out, st.raise("run.started", Notification{})...)
	}
	paused := v.Pause == "paused"
	if paused && !st.paused {
		out = append(out, st.raise("run.paused", Notification{})...)
	}
	st.paused = paused
	return out
}

func (st *State) form(name string) []Notification {
	if _, waits := st.open[name]; waits {
		return nil
	}
	out := st.raise(name, Notification{ref: name})
	st.open[name] = len(out) > 0
	return out
}

// stepKey names a step, or one item of it.
func stepKey(step string, item *int) string {
	if item == nil {
		return step
	}
	return fmt.Sprintf("%s[%d]", step, *item)
}

// allItems is the hold key every item of step shares.
func allItems(step string) string { return step + "[*]" }

func questionKey(q *events.Question) string {
	switch {
	case q.About == events.AboutOperatorQueue:
		return "question.operator-queue"
	case q.About == events.AboutOperatorCommand:
		return "question.operator-command"
	case q.Failure != nil:
		return "question.failure"
	case q.Source == events.SourceAgent:
		return "question.agent"
	}
	return "question.human"
}

// question raises a question for a person. A wait step waiting on its
// condition is sent as a question too, but asks nobody, so it raises
// nothing and its closed event finds nothing open.
func (st *State) question(q *events.Question) []Notification {
	if q.WaitingOn == events.WaitingOnWait {
		return nil
	}
	n := Notification{Step: q.Step, Item: q.Item, ref: q.ID, Detail: detailOf(q.Ask)}
	if shown, waits := st.open[q.ID]; waits {
		if !shown || !enabled(st.settings.Events, "question.revised") {
			return nil
		}
		n.revise = true
		return []Notification{st.fill(questionKey(q), n)}
	}
	if q.Failure != nil {
		key := stepKey(q.Step, q.Item)
		st.askedFailure[key], st.failureOf[q.ID] = true, key
		n.cancel = []string{key}
		if q.Item == nil {
			n.cancel = append(n.cancel, allItems(q.Step))
		}
	}
	key := questionKey(q)
	if !enabled(st.settings.Events, key) {
		st.open[q.ID] = false
		if len(n.cancel) > 0 {
			return []Notification{{cancel: n.cancel}}
		}
		return nil
	}
	st.open[q.ID] = true
	return []Notification{st.fill(key, n)}
}

// closeRef closes ref's notification, when it was shown.
func (st *State) closeRef(ref string) []Notification {
	shown, waits := st.open[ref]
	delete(st.open, ref)
	if key, ok := st.failureOf[ref]; ok {
		delete(st.askedFailure, key)
		delete(st.failureOf, ref)
	}
	if !waits || !shown {
		return nil
	}
	return []Notification{{ref: ref, close: true}}
}

func (st *State) closeAll() []Notification {
	var out []Notification
	for _, ref := range slices.Sorted(maps.Keys(st.open)) {
		out = append(out, st.closeRef(ref)...)
	}
	return out
}

// old says t is from before this runner started.
func (st *State) old(t *time.Time) bool {
	return t != nil && !st.since.IsZero() && t.Before(st.since)
}

// once says whether id is new, and remembers it.
func (st *State) once(id string) bool {
	if st.seen[id] {
		return false
	}
	st.seen[id] = true
	return true
}

func (st *State) step(v *events.Step) []Notification {
	var out []Notification
	who := v.LoopPath
	if who == "" {
		who = v.Step
	}
	id := fmt.Sprintf("%s|%d|%d", stepKey(who, v.Item), v.Loops, v.Retry)
	if v.Retry > 0 && v.Item == nil && st.once("retry|"+id) {
		out = append(out, st.raise("step.retry", Notification{Step: v.Step, Item: v.Item})...)
	}
	if v.Session != "" && st.once("session|"+id+"|"+v.Session) {
		out = append(out, st.raise("step.session-replaced", Notification{Step: v.Step, Item: v.Item})...)
	}
	sk := stepKey(who, v.Item)
	prev := st.steps[sk]
	st.steps[sk] = v.Status
	if prev == v.Status || st.old(v.Finished) {
		return out
	}
	switch v.Status {
	case "passed":
		out = append(out, st.raise("step.passed", Notification{Step: v.Step, Item: v.Item})...)
	case "failed":
		if v.Item == nil {
			st.lastFailed = v.Step
		}
		out = append(out, st.failed(v)...)
	}
	return out
}

// failed is a failed step's notification, held back a while so that a
// failure question that follows for the same step shows alone.
func (st *State) failed(v *events.Step) []Notification {
	key := "step.failed"
	switch {
	case v.Outcome == "limited":
		key = "step.limited"
	case v.Outcome == "rejected":
		key = "step.rejected"
	case v.Item != nil:
		key = "step.item-failed"
	}
	if st.askedFailure[stepKey(v.Step, v.Item)] || st.askedFailure[v.Step] {
		return nil
	}
	n := Notification{Step: v.Step, Item: v.Item, Detail: detailOf(v.Error), hold: []string{stepKey(v.Step, v.Item)}}
	if v.Item != nil {
		// A question about the whole step gives way for its items too.
		n.hold = append(n.hold, allItems(v.Step))
	}
	return st.raise(key, n)
}

func (st *State) errorEvent(v *events.Error) []Notification {
	switch v.Error {
	case events.OlderSpec:
		return st.raise("error.older-spec", Notification{Step: v.Step, Detail: detailOf(v.Message)})
	case events.BadInput, events.NotWaiting, events.Refused:
		return st.raise("error.reply", Notification{Step: v.Step, Detail: detailOf(v.Message)})
	}
	return nil
}

func (st *State) operator(v *events.Operator) []Notification {
	n := Notification{Step: v.Step, Item: v.Item, Detail: detailOf(v.Text)}
	switch {
	case v.Kind == "failed":
		return st.operatorFailed(n)
	case v.Kind == "gave_up" || v.Verdict == "give_up":
		return st.raise("operator.gave-up", n)
	case v.Kind == "proposal":
		return st.raise("operator.proposal", n)
	}
	switch v.Kind {
	case "note", "title", "investigation", "script", "reflect", "fix", "started", "replaced":
		return st.raise("operator."+v.Kind, n)
	}
	return nil
}

// operatorTurn raises operator.failed for a turn that failed or ran out,
// except a routine status turn that ran out: the next one follows.
func (st *State) operatorTurn(v *events.OperatorTurn) []Notification {
	t := v.Turn
	if t.Outcome != "failed" && t.Outcome != "ran_out" || st.old(t.Ended) {
		return nil
	}
	if t.Kind == "status" && t.Outcome == "ran_out" {
		return nil
	}
	return st.operatorFailed(Notification{Step: t.Step, Item: t.Item, Detail: detailOf(t.Error)})
}

// operatorFailed raises one operator.failed for the run, and replaces it
// in place for the next.
func (st *State) operatorFailed(n Notification) []Notification {
	n.ref = operatorFailedRef
	if st.seen[operatorFailedRef] {
		n.revise = true
	}
	out := st.raise("operator.failed", n)
	if len(out) > 0 {
		st.seen[operatorFailedRef] = true
	}
	return out
}

func (st *State) done(v *events.Done) []Notification {
	out := st.closeAll()
	if v.Exit == 2 && !st.sawRun {
		return append(out, st.raise("done.invalid", Notification{})...)
	}
	end := events.EndOf(v.End, &v.Exit)
	n := Notification{Resume: st.resume}
	switch end {
	case events.EndPassed:
		n.Changes = v.Changes
	case events.EndFailed:
		n.Failed = st.lastFailed
	}
	return append(out, st.raise("done."+end, n)...)
}

// authorize raises the sign-in form once, by its id, which its closed
// event closes: the form is sent again each time a server's or a
// harness's state changes.
func (st *State) authorize(v *events.Authorize) []Notification {
	if _, waits := st.open[v.ID]; waits {
		return nil
	}
	var names []string
	for _, s := range v.Servers {
		names = append(names, s.Name)
	}
	for _, h := range v.Harnesses {
		names = append(names, h.Name)
	}
	out := st.raise("authorize", Notification{ref: v.ID, Step: v.Step, Detail: "Sign in to " + strings.Join(names, ", ")})
	st.open[v.ID] = len(out) > 0
	return out
}
