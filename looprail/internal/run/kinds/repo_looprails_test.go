package kinds

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// stub answers a step by its name, and counts how often each ran. A shell step it
// has no answer for runs for real.
type stub struct {
	mu    sync.Mutex
	calls map[string]int
	by    map[string]func(call int, tk *engine.Task) engine.Result
}

func (s *stub) Run(_ context.Context, tk *engine.Task) engine.Result {
	s.mu.Lock()
	s.calls[tk.Step.Name]++
	call := s.calls[tk.Step.Name]
	s.mu.Unlock()
	if fn := s.by[tk.Step.Name]; fn != nil {
		return fn(call, tk)
	}
	return engine.Result{}
}

// shellStub answers the shell steps by names the stub has an answer for, and
// leaves the others to the real runner.
type shellStub struct {
	*stub
	real engine.Runner
}

func (s shellStub) Run(ctx context.Context, tk *engine.Task) engine.Result {
	if s.by[tk.Step.Name] != nil {
		return s.stub.Run(ctx, tk)
	}
	return s.real.Run(ctx, tk)
}

// runRepoLooprail runs the looprail committed in .agents/looprails with its
// agents and the looprails it nests answered by by, and its shell steps real.
func runRepoLooprail(t *testing.T, name string, inputs map[string]any, by map[string]func(int, *engine.Task) engine.Result) (int, *stub, *stateStates) {
	t.Helper()
	return runRepoLooprailAsking(t, name, inputs, by, nil)
}

// runRepoLooprailAsking is runRepoLooprail with att answering its human steps.
func runRepoLooprailAsking(t *testing.T, name string, inputs map[string]any, by map[string]func(int, *engine.Task) engine.Result, att engine.Attention) (int, *stub, *stateStates) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(filepath.Join(root, ".agents", "looprails", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(root); err != nil {
		t.Fatal(err)
	}
	s := &stub{calls: map[string]int{}, by: by}
	runners := Runners()
	runners[spec.KindAgent] = s
	runners[spec.KindLooprail] = s
	runners[spec.KindShell] = shellStub{stub: s, real: runners[spec.KindShell]}
	st := &stateStates{dir: t.TempDir()}
	e := &engine.Engine{File: f, Inputs: inputs, Runners: runners, Attention: att, Observer: st, RunDir: st.dir}
	code := e.Run(context.Background())
	if code != 0 {
		filepath.Walk(st.dir, func(p string, i os.FileInfo, _ error) error {
			if !i.IsDir() {
				b, _ := os.ReadFile(p)
				t.Logf("%s: %s", p, b)
			}
			return nil
		})
	}
	return code, s, st
}

func failure(name string) map[string]any {
	return map[string]any{"name": name, "status": "failed", "report": name + " failed"}
}

func TestImplementLoopsBackToCodeWhileChecksFail(t *testing.T) {
	var sawFailures []any
	code, s, st := runRepoLooprail(t, "implement.toml", map[string]any{"task": "t", "worktree": ".", "feedback": ""}, map[string]func(int, *engine.Task) engine.Result{
		"code": func(call int, tk *engine.Task) engine.Result {
			if call == 2 {
				sawFailures, _ = tk.State.All()["failures"].([]any)
			}
			return engine.Result{Outputs: map[string]any{"summary": "done", "blocked": ""}}
		},
		"checks": func(call int, _ *engine.Task) engine.Result {
			failures := []any{}
			if call == 1 {
				failures = []any{failure("lint")}
			}
			return engine.Result{Outputs: map[string]any{"failures": failures}}
		},
	})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if s.calls["code"] != 2 || s.calls["checks"] != 2 {
		t.Errorf("code ran %d times and checks %d, want 2 and 2: the gate sends the run back once", s.calls["code"], s.calls["checks"])
	}
	if len(sawFailures) != 1 {
		t.Errorf("the coder's second round saw the failures %v, want the one lint left", sawFailures)
	}
	if got, _ := st.last()["failures"].([]any); len(got) != 0 {
		t.Errorf("the last checks left the failures %v, want none", got)
	}
}

func TestCodeReviewGatePassesOnTheThirdReviewOrWithNoFeedback(t *testing.T) {
	for _, tt := range []struct {
		name    string
		finds   func(call int) bool
		reviews int
	}{
		{"findings every time", func(int) bool { return true }, 3},
		{"findings only the first time", func(call int) bool { return call == 1 }, 2},
		{"no findings", func(int) bool { return false }, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, s, st := runRepoLooprail(t, "code.toml", map[string]any{"task": "t", "worktree": ".", "merge_main": "", "base": "", "remote": "origin/main"}, map[string]func(int, *engine.Task) engine.Result{
				"start": func(int, *engine.Task) engine.Result {
					return engine.Result{Outputs: map[string]any{"base": "abc123"}}
				},
				"implement": func(int, *engine.Task) engine.Result {
					return engine.Result{Outputs: map[string]any{"summary": "done"}}
				},
				"merge": func(int, *engine.Task) engine.Result {
					return engine.Result{Outputs: map[string]any{"feedback": []any{}}}
				},
				"review": func(call int, tk *engine.Task) engine.Result {
					item, _ := tk.Item.(map[string]any)
					if item["base"] != "abc123" || item["summary"] != "done" || item["task"] != "t" || item["worktree"] != "." {
						t.Errorf("review got the item %v, want the task, worktree, start's base and implement's summary", item)
					}
					must := []any{}
					if tt.finds(call) {
						must = []any{map[string]any{"title": "bug", "body": "fix it"}}
					}
					return engine.Result{Outputs: map[string]any{"must_fix": must, "optional_fix": []any{}}}
				},
			})
			if code != 0 {
				t.Fatalf("exit %d", code)
			}
			if s.calls["review"] != tt.reviews || s.calls["implement"] != tt.reviews {
				t.Errorf("review ran %d times and implement %d, want %d each", s.calls["review"], s.calls["implement"], tt.reviews)
			}
			if got, _ := st.last()["feedback"].([]any); (len(got) == 1) != (tt.name == "findings every time") {
				t.Errorf("the run ended with the feedback %v", got)
			}
		})
	}
}

// approver gives every question the same action, and keeps the questions.
type approver struct {
	action string
	mu     sync.Mutex
	asked  []engine.Question
}

func (a *approver) Ask(_ context.Context, q engine.Question) (engine.Answer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked = append(a.asked, q)
	return engine.Answer{Action: a.action}, nil
}

func TestReleasePublishesOnlyOncePersonApproves(t *testing.T) {
	outputs := func(o map[string]any) func(int, *engine.Task) engine.Result {
		return func(int, *engine.Task) engine.Result { return engine.Result{Outputs: o} }
	}
	for _, tt := range []struct {
		action    string
		code      int
		published int
	}{
		{"publish", 0, 1},
		{"stop", 1, 0},
	} {
		t.Run(tt.action, func(t *testing.T) {
			att := &approver{action: tt.action}
			code, s, _ := runRepoLooprailAsking(t, "release.toml", map[string]any{"since": ""}, map[string]func(int, *engine.Task) engine.Result{
				"check":       outputs(map[string]any{"previous": "looprail-2026.12.1", "base": "abc", "commit": "def", "paths": "looprail", "docs": []any{map[string]any{"since": "abc"}}}),
				"docs":        outputs(nil),
				"commit-docs": outputs(nil),
				"notes":       outputs(map[string]any{"notes": "## Features\n\n- New."}),
				"build": outputs(map[string]any{"version": "2026.12.2+e67c989", "date": "2026.12.2", "tag": "looprail-2026.12.2", "title": "Looprails 2026.12.2",
					"commit": "e67c989", "dir": "/nix/store/x", "sums": "0123  looprail-linux-amd64"}),
				"publish": outputs(map[string]any{"url": "https://github.com/o/r/releases/tag/looprail-2026.12.2", "tag": "looprail-2026.12.2"}),
			}, att)
			if code != tt.code {
				t.Errorf("exit %d, want %d", code, tt.code)
			}
			if len(att.asked) != 1 {
				t.Fatalf("asked %d questions, want the one approval", len(att.asked))
			}
			for _, want := range []string{"2026.12.2+e67c989", "e67c989", "0123  looprail-linux-amd64", "## Features"} {
				if !strings.Contains(att.asked[0].Ask, want) {
					t.Errorf("the approval does not show %q:\n%s", want, att.asked[0].Ask)
				}
			}
			if s.calls["publish"] != tt.published {
				t.Errorf("publish ran %d times on %s, want %d", s.calls["publish"], tt.action, tt.published)
			}
		})
	}
}
