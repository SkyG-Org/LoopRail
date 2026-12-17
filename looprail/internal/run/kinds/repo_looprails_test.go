package kinds

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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
			code, s, st := runRepoLooprail(t, "code-loop.toml", map[string]any{"task": "t", "worktree": ".", "merge_main": "", "base": "", "remote": "origin/main"}, map[string]func(int, *engine.Task) engine.Result{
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

// approver gives every question the same answer, and keeps the questions.
type approver struct {
	answer string
	mu     sync.Mutex
	asked  []engine.Question
}

func (a *approver) Ask(_ context.Context, q engine.Question) (engine.Answer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked = append(a.asked, q)
	return engine.Answer{Text: a.answer}, nil
}

func TestReleasePublishesOnlyOncePersonApproves(t *testing.T) {
	outputs := func(o map[string]any) func(int, *engine.Task) engine.Result {
		return func(int, *engine.Task) engine.Result { return engine.Result{Outputs: o} }
	}
	for _, tt := range []struct {
		answer    string
		published int
	}{
		{"yes", 1},
		{"no", 0},
	} {
		t.Run(tt.answer, func(t *testing.T) {
			att := &approver{answer: tt.answer}
			code, s, _ := runRepoLooprailAsking(t, "release.toml", map[string]any{"since": ""}, map[string]func(int, *engine.Task) engine.Result{
				"pending-ci": outputs(map[string]any{"run": 0}),
				"check":      outputs(map[string]any{"previous": "looprail-2026.12.1", "base": "abc", "commit": "def", "paths": []any{"looprail"}}),
				"notes":      outputs(map[string]any{"notes": "## Features\n\n- New."}),
				"build": outputs(map[string]any{"version": "2026.12.2+e67c989", "date": "2026.12.2", "tag": "looprail-2026.12.2", "title": "Looprails 2026.12.2",
					"commit": "e67c989", "dir": "/nix/store/x", "sums": "0123  looprail-linux-amd64"}),
				"publish": outputs(map[string]any{"url": "https://github.com/o/r/releases/tag/looprail-2026.12.2", "tag": "looprail-2026.12.2"}),
			}, att)
			if code != 0 {
				t.Errorf("exit %d, want 0", code)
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
				t.Errorf("publish ran %d times on %s, want %d", s.calls["publish"], tt.answer, tt.published)
			}
		})
	}
}

func TestCodeLoopHandsTheReviewsEvidenceToTheCoder(t *testing.T) {
	evidence := []any{map[string]any{"quote": "let x = 1", "source": "nix/a.nu:3"}}
	var fed []any
	code, s, _ := runRepoLooprail(t, "code-loop.toml", map[string]any{"task": "t", "worktree": ".", "merge_main": "", "base": "", "remote": "origin/main"}, map[string]func(int, *engine.Task) engine.Result{
		"start": func(int, *engine.Task) engine.Result {
			return engine.Result{Outputs: map[string]any{"base": "abc123"}}
		},
		"implement": func(call int, tk *engine.Task) engine.Result {
			if call == 2 {
				fed, _ = tk.Item.(map[string]any)["feedback"].([]any)
			}
			return engine.Result{Outputs: map[string]any{"summary": "done"}}
		},
		"merge": func(int, *engine.Task) engine.Result {
			return engine.Result{Outputs: map[string]any{"feedback": []any{}}}
		},
		"review": func(call int, _ *engine.Task) engine.Result {
			must := []any{}
			if call == 1 {
				must = []any{map[string]any{"title": "bug", "body": "fix it", "category": "bug", "files": []any{"nix/a.nu"}, "evidence": evidence}}
			}
			return engine.Result{Outputs: map[string]any{"must_fix": must, "optional_fix": []any{}}}
		},
	})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if s.calls["implement"] != 2 {
		t.Fatalf("implement ran %d times, want 2", s.calls["implement"])
	}
	if len(fed) != 1 || !reflect.DeepEqual(fed[0].(map[string]any)["evidence"], evidence) || fed[0].(map[string]any)["category"] != "bug" {
		t.Errorf("the coder's fix round got the feedback %v, want the finding with its category and evidence", fed)
	}
}

func TestSingleTicketFilesOnlyTheMustFixFindingsWithTheirEvidence(t *testing.T) {
	outputs := func(o map[string]any) func(int, *engine.Task) engine.Result {
		return func(int, *engine.Task) engine.Result { return engine.Result{Outputs: o} }
	}
	quote := func(q, s string) map[string]any { return map[string]any{"quote": q, "source": s} }
	for _, tt := range []struct {
		name     string
		mustFix  []any
		optional []any
		filed    int
	}{
		{"must-fix findings", []any{
			map[string]any{"title": "cite is loose", "body": "b1", "category": "bug", "files": []any{"a.go"}, "evidence": []any{quote("x := 1", "a.go:3")}},
			map[string]any{"title": "stale page", "body": "b2", "category": "docs_drift", "evidence": []any{}},
			map[string]any{"title": "cite is loose", "body": "b1 again", "category": "bug", "evidence": []any{quote("x := 1", "a.go:3"), quote("Add cite.", "task")}},
			map[string]any{"title": "unanswered", "body": "b3", "category": ""},
		}, []any{map[string]any{"title": "a nit", "body": "b", "category": "nit"}}, 1},
		{"only optional findings", []any{}, []any{map[string]any{"title": "a nit", "body": "b", "category": "nit"}}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var item map[string]any
			code, s, _ := runRepoLooprail(t, "ticket-single.toml", map[string]any{"issue": 5}, map[string]func(int, *engine.Task) engine.Result{
				"existing": outputs(map[string]any{"found": false, "url": "", "branch": "", "base": ""}),
				"decide":   outputs(map[string]any{"reuse": ""}),
				"ticket": outputs(map[string]any{"issue": 5, "title": "The ticket", "branch": "b", "worktree": ".", "task": "t", "start": "origin/main",
					"catch_up": []any{}, "items": []any{map[string]any{"task": "t", "worktree": ".", "merge_main": "m", "base": "main", "remote": "origin/main"}}}),
				"setup":       outputs(nil),
				"pr":          outputs(map[string]any{"url": "https://github.com/o/r/pull/12"}),
				"code":        outputs(map[string]any{"must_fix": tt.mustFix, "optional_fix": tt.optional}),
				"commit":      outputs(map[string]any{"sha": "abc1234"}),
				"docs-commit": outputs(nil),
				"merge":       outputs(map[string]any{"feedback": []any{}}),
				"land":        outputs(nil),
				"cleanup":     outputs(nil),
				"followups": func(_ int, tk *engine.Task) engine.Result {
					item, _ = tk.Item.(map[string]any)
					return engine.Result{Outputs: map[string]any{"url": "https://github.com/o/r/issues/13"}}
				},
			})
			if code != 0 {
				t.Fatalf("exit %d", code)
			}
			if s.calls["followups"] != tt.filed {
				t.Fatalf("followups ran %d times, want %d", s.calls["followups"], tt.filed)
			}
			if tt.filed == 0 {
				return
			}
			body, _ := item["body"].(string)
			if item["urgent"] != true || item["type"] != "follow-up" || !strings.Contains(body, "### bug: cite is loose\n\nb1") || strings.Contains(body, "b1 again") || strings.Contains(body, "a nit") {
				t.Errorf("filed %v, want one urgent follow-up with each must-fix finding once and no optional one", item)
			}
			found, _ := item["evidence"].([]any)
			var headings []string
			for _, f := range found {
				headings = append(headings, f.(map[string]any)["heading"].(string))
			}
			if want := []string{"bug: cite is loose", "docs_drift: stale page", "unanswered"}; !reflect.DeepEqual(headings, want) {
				t.Fatalf("the evidence holds the findings %v, want %v", headings, want)
			}
			first := found[0].(map[string]any)
			if want := []any{quote("x := 1", "a.go:3"), quote("Add cite.", "task")}; !reflect.DeepEqual(first["evidence"], want) {
				t.Errorf("the deduped finding's evidence is %v, want each quote once: %v", first["evidence"], want)
			}
			if first["category"] != "bug" || fmt.Sprint(first["review"]) != "12" || first["commit"] != "abc1234" {
				t.Errorf("the finding is %v, want its category, the reviewed pull request 12 and the commit step's commit abc1234", first)
			}
			if want := []any{"review-finding", "review:bug", "review:docs_drift"}; !reflect.DeepEqual(item["labels"], want) {
				t.Errorf("the labels are %v, want %v", item["labels"], want)
			}
		})
	}
}
