package notify

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// outcome writes what Classify returned, one word each: the key, close:ref,
// revise:key, hold:key, or cancel:keys for a cancel alone.
func outcome(notes []Notification) []string {
	var out []string
	for _, n := range notes {
		switch {
		case n.close:
			out = append(out, "close:"+n.ref)
		case n.Key == "":
			out = append(out, "cancel:"+strings.Join(n.cancel, ","))
		case n.revise:
			out = append(out, "revise:"+n.Key)
		case len(n.hold) > 0:
			out = append(out, "hold:"+n.Key)
		default:
			out = append(out, n.Key)
		}
	}
	return out
}

func classifyAll(t *testing.T, st *State, lines ...string) ([]string, []Notification) {
	t.Helper()
	var words []string
	var all []Notification
	for _, l := range lines {
		line, err := events.Decode([]byte(l))
		if err != nil {
			t.Fatalf("decoding %s: %v", l, err)
		}
		notes := Classify(line, st)
		words = append(words, outcome(notes)...)
		all = append(all, notes...)
	}
	return words, all
}

const (
	running  = `{"event":"run","state":"running","dir":"/work/.looprail/runs/change-ab12cd34"}`
	starting = `{"event":"run","state":"starting"}`
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name   string
		events []string // nil is the default set
		lines  []string
		want   []string
	}{
		{"human question", nil, []string{running, `{"event":"question","id":"q1","step":"approve","ask":"Ship it?"}`}, []string{"question.human"}},
		{"failure question suppresses the failed step", nil, []string{running,
			`{"event":"step","step":"ci","status":"failed","loops":1,"error":"exit 1"}`,
			`{"event":"question","id":"q1","step":"ci","ask":"Step ci failed","failure":{"error":"exit 1"}}`},
			[]string{"hold:step.failed", "question.failure"}},
		{"agent question", nil, []string{running, `{"event":"question","id":"q1","step":"plan","ask":"Which?","source":"agent","kind":"choice"}`}, []string{"question.agent"}},
		{"human step's typed question", nil, []string{running, `{"event":"question","id":"q1","step":"pick","ask":"Which tickets next?","kind":"multi_choice","options":[{"id":"1412","group":"Worth doing","selected":true},{"id":"1398"}],"default":["1412"]}`}, []string{"question.human"}},
		{"revised question off by default", nil, []string{running,
			`{"event":"question","id":"q1","step":"ci","ask":"a","failure":{"error":"e"}}`,
			`{"event":"question","id":"q1","step":"ci","ask":"a","failure":{"error":"e","operator":{"verdict":"answer","what_happened":"x"}}}`},
			[]string{"question.failure"}},
		{"revised question on", []string{"question.failure", "question.revised"}, []string{running,
			`{"event":"question","id":"q1","step":"ci","ask":"a","failure":{"error":"e"}}`,
			`{"event":"question","id":"q1","step":"ci","ask":"a","failure":{"error":"e"}}`},
			[]string{"question.failure", "revise:question.failure"}},
		{"a wait step's wait is no question", nil, []string{running,
			`{"event":"question","id":"q1","step":"devqueue","waiting_on":"wait","description":"the device test","until":"file","since":"2026-11-09T10:00:00Z","ask":""}`,
			`{"event":"question","id":"q2","step":"a","ask":"?"}`, `{"event":"closed","id":"q1"}`}, []string{"question.human"}},
		{"a sign-in raises once, and its closed event closes it", nil, []string{starting,
			`{"event":"authorize","id":"authorize-1","servers":[{"name":"tracker","url":"https://mcp.example.com/mcp","state":"pending"}],"redirect":"http://127.0.0.1:33418/callback"}`,
			`{"event":"authorize","id":"authorize-1","servers":[{"name":"tracker","url":"https://mcp.example.com/mcp","state":"open","link":"https://login.example.com/a"}],"redirect":"http://127.0.0.1:33418/callback"}`,
			`{"event":"closed","id":"authorize-1"}`},
			[]string{"authorize", "close:authorize-1"}},
		{"closed closes", nil, []string{running, `{"event":"question","id":"q1","step":"a","ask":"?"}`, `{"event":"closed","id":"q1"}`, `{"event":"closed","id":"q1"}`},
			[]string{"question.human", "close:q1"}},
		{"operator queue off by default", nil, []string{running, `{"event":"question","id":"q1","step":"","about":"operator_queue","ask":"Finish?"}`, `{"event":"closed","id":"q1"}`}, nil},
		{"operator queue on", []string{"question.operator-queue"}, []string{running, `{"event":"question","id":"q1","step":"","about":"operator_queue","ask":"Finish?"}`, `{"event":"closed","id":"q1"}`},
			[]string{"question.operator-queue", "close:q1"}},
		{"operator command", nil, []string{running, `{"event":"question","id":"q2","step":"","about":"operator_command","ask":"Run make?","command":{"run":"make","cwd":"/w"}}`},
			[]string{"question.operator-command"}},
		{"unattended failure", nil, []string{running, `{"event":"step","step":"ci","status":"failed","loops":1,"error":"needs a person"}`}, []string{"hold:step.failed"}},
		{"failed step repeated once", nil, []string{running,
			`{"event":"step","step":"ci","status":"failed","loops":1}`, `{"event":"step","step":"ci","status":"failed","loops":1}`}, []string{"hold:step.failed"}},
		{"limited", nil, []string{running, `{"event":"step","step":"code","status":"failed","loops":1,"outcome":"limited"}`}, []string{"hold:step.limited"}},
		{"rejected off by default", nil, []string{running, `{"event":"step","step":"gate","status":"failed","loops":1,"outcome":"rejected"}`}, nil},
		{"rejected on", []string{"step.rejected"}, []string{running, `{"event":"step","step":"gate","status":"failed","loops":1,"outcome":"rejected"}`}, []string{"hold:step.rejected"}},
		{"item failed", []string{"step.item-failed"}, []string{running, `{"event":"step","step":"rollout","item":1,"status":"failed","loops":1}`}, []string{"hold:step.item-failed"}},
		{"older spec", nil, []string{starting, `{"event":"error","error":"older spec","message":"update it"}`, `{"event":"done","exit":2,"end":"failed"}`}, []string{"error.older-spec", "done.failed"}},
		{"reply error on", []string{"error.reply"}, []string{running, `{"event":"error","error":"not waiting","id":"q9"}`}, []string{"error.reply"}},
		{"invalid file", []string{"done.invalid", "done.failed"}, []string{`{"event":"done","exit":2,"end":"failed"}`}, []string{"done.invalid"}},
		{"operator failed once", nil, []string{running,
			`{"event":"operator","kind":"failed","text":"harness exited"}`,
			`{"event":"operator_turn","turn":{"kind":"investigation","queued":"2026-11-09T10:00:00Z","outcome":"failed"}}`},
			[]string{"operator.failed", "revise:operator.failed"}},
		{"operator ran out", nil, []string{running, `{"event":"operator_turn","turn":{"kind":"answer","queued":"2026-11-09T10:00:00Z","outcome":"ran_out"}}`}, []string{"operator.failed"}},
		{"status turn ran out", nil, []string{running, `{"event":"operator_turn","turn":{"kind":"status","queued":"2026-11-09T10:00:00Z","outcome":"ran_out"}}`}, nil},
		{"operator gave up", []string{"operator.gave-up"}, []string{running, `{"event":"operator","kind":"investigation","verdict":"give_up"}`}, []string{"operator.gave-up"}},
		{"operator proposal", []string{"operator.proposal"}, []string{running, `{"event":"operator","kind":"proposal"}`}, []string{"operator.proposal"}},
		{"operator note", []string{"operator.note"}, []string{running, `{"event":"operator","kind":"note","text":"n"}`}, []string{"operator.note"}},
		{"session replaced once", []string{"step.session-replaced"}, []string{running,
			`{"event":"step","step":"code","status":"running","loops":1,"session":"harness exited"}`,
			`{"event":"step","step":"code","status":"running","loops":1,"session":"harness exited"}`}, []string{"step.session-replaced"}},
		{"passed", nil, []string{running, `{"event":"run","state":"done"}`, `{"event":"done","exit":0,"end":"passed"}`}, []string{"done.passed"}},
		{"failed", nil, []string{running, `{"event":"done","exit":1,"end":"failed"}`}, []string{"done.failed"}},
		{"cancelled", nil, []string{running, `{"event":"done","exit":130,"end":"cancelled"}`}, []string{"done.cancelled"}},
		{"interrupted", nil, []string{running, `{"event":"done","exit":1,"end":"interrupted"}`}, []string{"done.interrupted"}},
		{"done closes what waits", nil, []string{running, `{"event":"question","id":"q1","step":"a","ask":"?"}`, `{"event":"done","exit":130,"end":"cancelled"}`},
			[]string{"question.human", "close:q1", "done.cancelled"}},
		{"step passed and retry", []string{"step.passed", "step.retry"}, []string{running,
			`{"event":"step","step":"ci","status":"running","loops":1,"retry":1}`,
			`{"event":"step","step":"ci","status":"running","loops":1,"retry":1}`,
			`{"event":"step","step":"ci","status":"passed","loops":1,"retry":1}`}, []string{"step.retry", "step.passed"}},
		{"paused and started", []string{"run.paused", "run.started"}, []string{starting, running,
			`{"event":"run","state":"running","pause":"paused"}`, `{"event":"run","state":"running","pause":"paused"}`}, []string{"run.started", "run.paused"}},
		{"forms close when the run starts", []string{"confirm", "inputs"}, []string{starting,
			`{"event":"inputs","inputs":[]}`, `{"event":"inputs","inputs":[]}`, `{"event":"confirm","inputs":[]}`, running},
			[]string{"inputs", "confirm", "close:confirm", "close:inputs"}},
		{"migrated", []string{"migrated"}, []string{starting, `{"event":"migrated","files":[]}`}, []string{"migrated"}},
		{"a new session starts at q1 again", nil, []string{running,
			`{"event":"question","id":"q1","step":"a","ask":"?"}`, starting, running,
			`{"event":"question","id":"q1","step":"b","ask":"?"}`},
			[]string{"question.human", "close:q1", "question.human"}},
		{"all off", []string{"done.passed"}, []string{running, `{"event":"question","id":"q1","step":"a","ask":"?"}`}, nil},
		{"never for design, state, limits, operator_work", Keys(), []string{
			`{"event":"design","looprail":"x","path":"x.toml","steps":[]}`, `{"event":"limits"}`, `{"event":"operator_work"}`}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev := c.events
			if ev == nil {
				ev = DefaultEvents()
			}
			got, _ := classifyAll(t, NewState(Settings{Events: ev, Started: StartedTUI}, "fix", time.Time{}), c.lines...)
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestClassifyForEachItemsGiveWayToTheStepsQuestion(t *testing.T) {
	st := NewState(Settings{Events: Keys()}, "fix", time.Time{})
	_, notes := classifyAll(t, st, running,
		`{"event":"step","step":"rollout","item":1,"status":"failed","loops":1}`,
		`{"event":"step","step":"rollout","status":"failed","loops":1}`,
		`{"event":"question","id":"q1","step":"rollout","ask":"?","failure":{"error":"e"}}`)
	cancel := notes[len(notes)-1].cancel
	for _, held := range notes[:len(notes)-1] {
		if len(held.hold) == 0 {
			continue
		}
		if !heldBy(held, cancel) {
			t.Errorf("%s of %s holds %v, which the question's cancel %v does not reach", held.Key, stepKey(held.Step, held.Item), held.hold, cancel)
		}
	}
}

func heldBy(n Notification, cancel []string) bool {
	for _, h := range n.hold {
		for _, c := range cancel {
			if h == c {
				return true
			}
		}
	}
	return false
}

func TestClassifyAfterQuestionNoFailedStep(t *testing.T) {
	st := NewState(Settings{Events: DefaultEvents()}, "fix", time.Time{})
	got, _ := classifyAll(t, st, running,
		`{"event":"question","id":"q1","step":"ci","ask":"?","failure":{"error":"e"}}`,
		`{"event":"step","step":"ci","status":"failed","loops":1}`)
	if fmt.Sprint(got) != "[question.failure]" {
		t.Errorf("got %v, want the question alone", got)
	}
}

func TestClassifyIgnoresWhatACheckpointReplays(t *testing.T) {
	since := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	st := NewState(Settings{Events: Keys()}, "fix", since)
	got, _ := classifyAll(t, st, running,
		`{"event":"step","step":"build","status":"passed","loops":1,"finished_at":"2026-12-01T09:00:00Z"}`,
		`{"event":"operator_turn","turn":{"kind":"answer","queued":"2026-12-01T08:00:00Z","ended":"2026-12-01T09:00:00Z","outcome":"failed"}}`,
		`{"event":"step","step":"test","status":"passed","loops":1,"finished_at":"2026-12-01T10:00:01Z"}`)
	if fmt.Sprint(got) != "[run.started step.passed]" {
		t.Errorf("got %v, want only the new step", got)
	}
}

func TestClassifyNestedStepPath(t *testing.T) {
	st := NewState(Settings{Events: DefaultEvents(), Started: StartedDetached}, "wave", time.Time{})
	_, notes := classifyAll(t, st, running, `{"event":"question","id":"q1","step":"ticket[1]/checks/lint","ask":"?"}`)
	if len(notes) != 1 || notes[0].Step != "ticket[1]/checks/lint" {
		t.Fatalf("got %+v", notes)
	}
	if !strings.Contains(notes[0].Body(), "step ticket[1]/checks/lint\n") {
		t.Errorf("body %q does not name the nested step", notes[0].Body())
	}
}

func TestBody(t *testing.T) {
	for _, c := range []struct {
		started, want string
	}{
		{StartedDetached, "started with --detach"},
		{StartedWeb, "started with --web"},
		{StartedTUI, "started with --tui"},
		{StartedStd, "started with --std"},
	} {
		for _, detail := range []bool{false, true} {
			st := NewState(Settings{Events: DefaultEvents(), Started: c.started, Detail: detail}, "fix-login", time.Time{})
			_, notes := classifyAll(t, st, running, `{"event":"question","id":"q1","step":"approve","ask":"Ship the secret build?\nMore."}`)
			n := notes[0]
			if n.Summary() != "Looprail: fix-login needs an answer" {
				t.Errorf("summary %q", n.Summary())
			}
			want := "step approve\n" + c.want + ", run change-ab12cd34\n/work/.looprail/runs/change-ab12cd34\nlooprail runs status change-ab12cd34"
			if detail {
				want += "\nShip the secret build?"
			}
			if n.Body() != want {
				t.Errorf("started %s, detail %v: body\n%s\nwant\n%s", c.started, detail, n.Body(), want)
			}
		}
	}
}

func TestBodyOfDone(t *testing.T) {
	st := NewState(Settings{Events: DefaultEvents(), Started: StartedStd}, "fix-login", time.Time{})
	_, notes := classifyAll(t, st,
		`{"event":"run","state":"running","title":"Fix the login","dir":"/w/runs/r1"}`,
		`{"event":"step","step":"ci","status":"failed","loops":1}`,
		`{"event":"run","state":"done","dir":"/w/runs/r1","resume":"looprail runs resume r1"}`,
		`{"event":"done","exit":1,"end":"failed"}`)
	n := notes[len(notes)-1]
	if n.Summary() != "Looprail: Fix the login failed" {
		t.Errorf("summary %q", n.Summary())
	}
	if want := "failed at step ci\nstarted with --std, run r1\n/w/runs/r1\nlooprail runs resume r1"; n.Body() != want {
		t.Errorf("body\n%s\nwant\n%s", n.Body(), want)
	}
	if n.WebURL != "" {
		t.Error("a done notification carries a click")
	}

	st = NewState(Settings{Events: DefaultEvents()}, "fix", time.Time{})
	_, notes = classifyAll(t, st, running, `{"event":"done","exit":0,"end":"passed","changes":{"added":1231,"removed":123,"files_edited":17,"files_read":4}}`)
	if !strings.Contains(notes[0].Body(), "\n+1231 -123, 17 files\n") {
		t.Errorf("body %q lacks the changes", notes[0].Body())
	}
}

func TestClickOnlyWithAPage(t *testing.T) {
	st := NewState(Settings{Events: Keys(), Started: StartedWeb, WebURL: "http://127.0.0.1:1/tok/"}, "fix", time.Time{})
	_, notes := classifyAll(t, st, running,
		`{"event":"question","id":"q1","step":"a","ask":"?"}`,
		`{"event":"step","step":"b","status":"failed","loops":1}`,
		`{"event":"step","step":"c","status":"passed","loops":1}`,
		`{"event":"done","exit":0,"end":"passed"}`)
	for _, n := range notes {
		if n.close || n.Key == "" {
			continue
		}
		want := n.Group == GroupNeedsInput || n.Group == GroupError
		if got := n.WebURL != ""; got != want {
			t.Errorf("%s: click %v, want %v", n.Key, got, want)
		}
		if strings.Contains(n.Summary()+n.Body(), "tok") {
			t.Errorf("%s shows the page's token", n.Key)
		}
	}
}

func TestDetailOfIsCut(t *testing.T) {
	long := strings.Repeat("x", 400)
	if got := []rune(detailOf("\n  " + long + "\nsecond")); len(got) != detailMax {
		t.Errorf("got %d characters, want %d", len(got), detailMax)
	}
}
