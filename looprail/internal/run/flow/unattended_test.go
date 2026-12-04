package flow

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// nobodyAgent is an agent step that asks a person through ask_human, and
// ends its unit with Stop when nobody can be asked, as the ask bridge does.
type nobodyAgent struct{}

func (nobodyAgent) Run(ctx context.Context, t *engine.Task) engine.Result {
	_, err := t.Attention.Ask(ctx, engine.Question{Step: t.Step.Name, Ask: "Which?", Source: engine.SourceAgent})
	var nobody *engine.NobodyError
	if errors.As(err, &nobody) {
		return engine.Result{Err: err, Stop: true}
	}
	return engine.Result{}
}

// An unattended run asks the front end nothing: a failure that would ask a
// person, a human step and an agent's question each stop it at their step,
// in a looprail step's run too. Its record keeps the question and the
// command that continues it, and continuing it attended asks a person.
func TestAnUnattendedRunStopsWhereItWouldAskAPerson(t *testing.T) {
	const (
		probe   = "\n[[step.probe]]\nkind = \"shell\"\ndescription = \"Probes.\"\nrun = [\"exit 3\"]\n"
		approve = "\n[[step.approve]]\nkind = \"human\"\ndescription = \"Asks.\"\nask = \"Go on?\"\n"
		code    = "\n[[step.code]]\nkind = \"shell\"\ndescription = \"Stands for an agent.\"\nrun = [\"true\"]\n"
		w       = "\n[[step.w]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\n"
		resume  = "looprail runs resume parent-1"
	)
	for _, tc := range []struct {
		name, parent, child string
		runners             map[string]engine.Runner
		step, ask, err      string
	}{
		{name: "failure", parent: probe, step: "probe", ask: "Step probe failed", err: "needs a person"},
		{name: "human", parent: approve, step: "approve", ask: "Go on?", err: "step approve asks a person, and nobody can be asked: Go on?"},
		{name: "agent", parent: code, runners: map[string]engine.Runner{spec.KindShell: nobodyAgent{}}, step: "code", ask: "Which?", err: "step code asks a person, and nobody can be asked: Which?"},
		{name: "child", parent: w, child: approve, step: "w/approve", ask: "Go on?", err: "child.toml exited 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			child := tc.child
			if child == "" {
				child = code
			}
			p := newParent(t, tc.parent, child, true)
			run := func(mode Mode, unattended bool) int {
				code, err := Run(context.Background(), Config{File: p.file, Static: map[string]any{}, Dir: p.runDir(), Mode: mode, Front: p.front,
					Output: io.Discard, Report: &p.report, runners: tc.runners, Unattended: unattended, Resume: resume})
				if err != nil {
					t.Fatal(err)
				}
				return code
			}
			if code := run(Fresh, true); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if len(p.front.asked) != 0 {
				t.Errorf("the front end was asked %+v", p.front.asked)
			}
			first := strings.SplitN(tc.step, "/", 2)[0]
			if _, msg := p.status(first, nil); !strings.Contains(msg, tc.err) {
				t.Errorf("%s failed with %q, want %q", first, msg, tc.err)
			}
			st, err := rundir.Read(p.runDir())
			if err != nil {
				t.Fatal(err)
			}
			n := st.NeedsPerson
			if st.End != rundir.EndFailed || n == nil || n.Question.Step != tc.step || !strings.Contains(n.Question.Ask, tc.ask) || n.Resume != resume {
				t.Fatalf("end %s, needs a person %+v", st.End, n)
			}
			if tc.name == "failure" && (n.Question.Failure == nil || !strings.Contains(n.Question.Failure.Error, "exited 3")) {
				t.Errorf("the question holds the failure %+v", n.Question.Failure)
			}
			for _, c := range append([]rundir.ChildRun{{}}, rundir.ChildRuns(p.runDir())...) {
				if act, err := rundir.ReadActivity(filepath.Join(p.runDir(), filepath.FromSlash(c.Rel))); err != nil || len(act.Open) != 0 {
					t.Errorf("the log of run %q has open %+v %v", c.Rel, act.Open, err)
				}
			}

			run(Continue, false)
			if len(p.front.asked) == 0 || p.front.asked[0].Step != tc.step {
				t.Errorf("continued attended, the front end was asked %+v", p.front.asked)
			}
		})
	}
}
