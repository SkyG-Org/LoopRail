package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// A sign-in to agent harnesses shows its harnesses, and the call that
// answers it names the actions its acting harness takes. method and skip
// are replies of the run; an input's text goes to the form's intake, and
// never into the run's replies.
func TestASignInToHarnessesTakesMethodInputAndSkip(t *testing.T) {
	var mu sync.Mutex
	var typed []events.AuthorizeChoice
	var run *scriptedRun
	// intakeURL is the intake the form names, the test's server.
	var intakeURL string
	form := func(h string) string {
		return `{"event":"authorize","id":"authorize-harness-1","file":"a.toml","servers":[],"redirect":"","intake":"` + intakeURL + `","harnesses":[` + h + `]}`
	}
	methods := `"methods":[{"id":"browser","name":"Browser","type":"agent"},{"id":"login","name":"Log in","type":"terminal","args":["login"]}]`
	pi := `{"name":"pi","command":["pi","--acp"],"agents":["coder"],"skippable":true,` + methods
	intake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c events.AuthorizeChoice
		json.NewDecoder(r.Body).Decode(&c)
		mu.Lock()
		typed = append(typed, c)
		mu.Unlock()
		run.write(form(pi + `,"state":"open","method":"login","terminal":["Code: ***","Signing in…"]}`))
	}))
	defer intake.Close()
	intakeURL = intake.URL + "/in"
	run = newScriptedRun(t, func(r *scriptedRun, l events.Line) {
		switch c := l.Value.(*events.AuthorizeReply).Authorize; c.Action {
		case events.AuthorizeMethodPick:
			r.write(form(pi + `,"state":"open","method":"` + c.Method + `","terminal":["Code:"]}`))
		case events.AuthorizeSkip:
			r.write(form(pi+`,"state":"skipped"}`), `{"event":"closed","id":"authorize-harness-1"}`)
		}
	})
	run.write(`{"event":"run","state":"starting"}`, form(pi+`,"state":"choose","hint":"run pi login"}`))
	stop := make(chan struct{})
	defer close(stop)
	go run.serve(stop)
	_, cs := resourceSession(t, run.runs, 0)
	provide := func(authorize map[string]any) RunOutput {
		return callStatus(t, cs, "provide_looprail_input", map[string]any{"run_id": "r-1", "authorize": authorize})
	}

	got := callStatus(t, cs, "get_looprail_status", map[string]any{"run_id": "r-1"})
	if len(got.Pending) != 1 || got.Pending[0].Authorize == nil || len(got.Pending[0].Authorize.Harnesses) != 1 {
		t.Fatalf("pending %+v, want the form of harnesses", got.Pending)
	}
	p := got.Pending[0]
	if want := `{"run_id":"r-1","id":"authorize-harness-1","authorize":{"action":"<method|skip|retry|cancel>","method":"<with method only: browser|login>"}}`; p.Answer != want {
		t.Errorf("the answer is\n%s\nwant\n%s", p.Answer, want)
	}
	if !strings.Contains(p.Ask, "agent harness pi (pi --acp): pick one of its methods") || !strings.Contains(p.Ask, "skip leaves it out") {
		t.Errorf("the ask is %q", p.Ask)
	}

	got = provide(map[string]any{"action": "method", "method": "login"})
	if p := got.Pending[0]; !strings.Contains(p.Answer, `"action":"<input|skip|retry|cancel>"`) || !strings.Contains(p.Answer, `"text":"<with input only`) || !strings.Contains(p.Ask, "Code:") {
		t.Errorf("once open, the request is %+v", p)
	}
	got = provide(map[string]any{"action": "input", "text": "s3cret"})
	if h := got.Pending[0].Authorize.Harnesses[0]; len(h.Terminal) != 2 || h.Terminal[0] != "Code: ***" {
		t.Errorf("after the input, the harness is %+v", h)
	}
	provide(map[string]any{"action": "skip"})
	waitfor.WaitFor(t, "the closed form", func() bool {
		return len(callStatus(t, cs, "get_looprail_status", map[string]any{"run_id": "r-1", "wait_seconds": 0}).Pending) == 0
	})

	mu.Lock()
	defer mu.Unlock()
	if len(typed) != 1 || typed[0].Action != events.AuthorizeInput || typed[0].Text != "s3cret" || typed[0].Form != "authorize-harness-1" {
		t.Errorf("the intake took %+v, want the input", typed)
	}
	var actions []string
	for _, l := range run.replies() {
		actions = append(actions, l.Value.(*events.AuthorizeReply).Authorize.Action)
	}
	if strings.Join(actions, " ") != "method skip" {
		t.Errorf("the run's replies are %q, want method and skip", actions)
	}
	if b, _ := os.ReadFile(filepath.Join(run.dir, rundir.RepliesFile)); strings.Contains(string(b), "s3cret") {
		t.Errorf("the input is in the replies:\n%s", b)
	}
}
