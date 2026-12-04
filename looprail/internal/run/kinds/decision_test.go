package kinds

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone/systemonetest"
)

const triageSteps = `
[[step.d]]
kind = "decision-model"
description = "Triages the message."
decision-model = { name = "triage" }
state = "I was charged twice this month."

[step.d.questions.urgent]
type = "yes-no"
instructions = "Does it need an answer today?"

[step.d.questions.dept]
type = "choice"
criteria = { billing = "charges and payments", shipping = "delivery" }
probabilities = true

[step.d.questions.anger]
type = "score"
levels = ["Calm", "Frustrated", "Very angry"]
probabilities = true
`

// The outputs every fake answers the questions with, whatever its format.
var decisionWant = map[string]any{
	"urgent":          0.9,
	"dept":            "billing",
	"dept_confidence": 0.9,
	"dept_probabilities": []any{
		map[string]any{"value": "billing", "probability": 0.9},
		map[string]any{"value": "shipping", "probability": 0.1},
	},
	"anger":            int64(1),
	"anger_confidence": 0.9,
	"anger_probabilities": []any{
		map[string]any{"level": int64(0), "probability": 0.05},
		map[string]any{"level": int64(1), "probability": 0.9},
		map[string]any{"level": int64(2), "probability": 0.05},
	},
}

func noWait(context.Context, time.Duration) error { return nil }

// slotSpy runs decision-model steps, recording the limit key of each slot
// they take.
type slotSpy struct {
	mu   sync.Mutex
	keys []string
}

func (s *slotSpy) Run(ctx context.Context, t *engine.Task) engine.Result {
	t.Slot = func(_ context.Context, key string) (func(), error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.keys = append(s.keys, key)
		return func() {}, nil
	}
	return decisionModel{wait: noWait}.Run(ctx, t)
}

func runDecision(t *testing.T, rows string) (runResult, *slotSpy) {
	t.Helper()
	spy := &slotSpy{}
	runners := Runners()
	runners[spec.KindDecisionModel] = spy
	return runLooprailWith(t, triageSteps+rows, nil, nil, runners), spy
}

func row(provider, model, endpoint string) string {
	return fmt.Sprintf("\n[[decision-models.triage.llm]]\nprovider = %q\nmodel = %q\nendpoint = %q\n", provider, model, endpoint)
}

// fakeFor starts a fake server that speaks as the preset does, under path,
// and sets the preset's key variable to the key it takes.
func fakeFor(t *testing.T, provider, path string) *systemonetest.Server {
	t.Helper()
	b, ok := systemone.Lookup(provider)
	if !ok {
		t.Fatalf("no preset %s", provider)
	}
	key := "secret-" + provider + "-key"
	t.Setenv(b.AuthEnv, key)
	return systemonetest.New(t, systemonetest.Options{Key: key, Format: b.Format, AuthHeader: b.AuthHeader, Path: path})
}

// noKey fails the test when the key of a preset is in the step's error, its
// outputs, the run's output or any file of the run folder.
func noKey(t *testing.T, r runResult, provider string) {
	t.Helper()
	b, _ := systemone.Lookup(provider)
	key := os.Getenv(b.AuthEnv)
	st := r.st.get("d")
	if key == "" || strings.Contains(st.Error, key) || strings.Contains(fmt.Sprint(st.Outputs), key) || strings.Contains(r.output, key) {
		t.Errorf("the %s key shows: %+v\n%s", provider, st, r.output)
	}
	_ = filepath.WalkDir(r.runDir, func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			if data, _ := os.ReadFile(path); strings.Contains(string(data), key) {
				t.Errorf("the %s key is in %s", provider, path)
			}
		}
		return nil
	})
}

// A decision-model step sets the same outputs whichever preset answers, in
// its own wire format, at the preset's endpoint or the row's.
func TestDecisionModelOnEachPreset(t *testing.T) {
	for _, c := range []struct{ provider, model, path string }{
		{"typesafe", "jev-1.14.0", "/v1/systemone"},
		{"commandcode", "typesafe/jev", "/provider/v1/systemone"},
		{"opencode", "jev-1.14", "/inference/systemone/v1/systemone"},
		{"openrouter", "typesafe/jev-1.14", "/api/v1/systemone"},
		{"openrouter", "google/gemini-decision-1", "/api/alpha/decisions"},
		{"openai", "gpt-6-luna", "/v1/decisions"},
		// Unverified: the gemini-decisions format is built from Google's docs.
		{"google", "gemini-decision-1", "/v1beta/decisions"},
	} {
		t.Run(c.provider+c.path, func(t *testing.T) {
			fake := fakeFor(t, c.provider, c.path)
			r, spy := runDecision(t, row(c.provider, c.model, fake.URL))
			st := r.st.get("d")
			if r.code != 0 || !reflect.DeepEqual(st.Outputs, decisionWant) {
				t.Fatalf("exit %d, %s\noutputs %#v\nwant    %#v", r.code, st.Error, st.Outputs, decisionWant)
			}
			if calls := fake.Calls(); len(calls) != 1 || calls[0].Model != c.model || calls[0].Path != c.path {
				t.Errorf("calls %+v", calls)
			}
			if !reflect.DeepEqual(spy.keys, []string{"decision-model." + c.provider}) {
				t.Errorf("slots %v", spy.keys)
			}
			noKey(t, r, c.provider)
		})
	}
}

func TestDecisionModelOnAProviderOfTheFile(t *testing.T) {
	t.Setenv("LOCAL_KEY", "local-secret")
	fake := systemonetest.New(t, systemonetest.Options{Key: "local-secret"})
	r, spy := runDecision(t, "\n[[decision-models.triage.llm]]\nprovider = \"local\"\nmodel = \"jev-latest\"\n"+
		fmt.Sprintf("\n[decision-providers.local]\nformat = \"system-one\"\nendpoint = %q\nauth_env = \"LOCAL_KEY\"\n", fake.URL))
	if st := r.st.get("d"); r.code != 0 || !reflect.DeepEqual(st.Outputs, decisionWant) {
		t.Fatalf("exit %d, %s, %v", r.code, st.Error, st.Outputs)
	}
	if !reflect.DeepEqual(spy.keys, []string{"decision-model.local"}) {
		t.Errorf("slots %v", spy.keys)
	}
}

// A step moves to the next row when the provider is the problem, and fails
// without trying it when the request is rejected or the model refuses. It
// takes the slot of each row it tries.
func TestDecisionModelFailover(t *testing.T) {
	closed := httptest.NewServer(nil)
	unreachable := closed.URL + "/v1/systemone"
	closed.Close()
	for _, c := range []struct {
		name  string
		first func(t *testing.T, fake *systemonetest.Server) (provider, model, endpoint string)
		moves bool
		err   string
	}{
		{name: "unknown model", moves: true, first: func(t *testing.T, fake *systemonetest.Server) (string, string, string) {
			return "typesafe", "jev-0.0.0", fake.URL
		}},
		{name: "key rejected", moves: true, first: func(t *testing.T, fake *systemonetest.Server) (string, string, string) {
			t.Setenv("TYPESAFE_API_KEY", "wrong")
			return "typesafe", "jev-1.14.0", fake.URL
		}},
		{name: "key not set", moves: true, first: func(t *testing.T, fake *systemonetest.Server) (string, string, string) {
			t.Setenv("TYPESAFE_API_KEY", "")
			return "typesafe", "jev-1.14.0", fake.URL
		}},
		{name: "overloaded", moves: true, first: func(t *testing.T, fake *systemonetest.Server) (string, string, string) {
			fake.FailModel("jev-1.14.0", systemonetest.Reply{Status: 529})
			return "typesafe", "jev-1.14.0", fake.URL
		}},
		{name: "unreachable", moves: true, first: func(t *testing.T, fake *systemonetest.Server) (string, string, string) {
			return "typesafe", "jev-1.14.0", unreachable
		}},
		{name: "opencode's model is unavailable", moves: true, first: func(t *testing.T, fake *systemonetest.Server) (string, string, string) {
			fake.FailModel("jev-1.14", systemonetest.Reply{Status: 400, Body: `{"error":{"type":"server_error","message":"Upstream request failed: Model is unavailable."}}`})
			return "typesafe", "jev-1.14", fake.URL
		}},
		{name: "request rejected", err: "the request was rejected", first: func(t *testing.T, fake *systemonetest.Server) (string, string, string) {
			fake.FailModel("jev-1.14.0", systemonetest.Reply{Status: 422, Body: `{"detail":[{"type":"too_long","loc":["body","questions"],"msg":"Too many questions"}]}`})
			return "typesafe", "jev-1.14.0", fake.URL
		}},
		{name: "refused", err: "the model refused to answer", first: func(t *testing.T, fake *systemonetest.Server) (string, string, string) {
			fake.FailModel("jev-1.14.0", systemonetest.Reply{Status: 200, Body: `{"model":"jev-1.14.0","answers":{"urgent":{"type":"refusal","refusal":"I cannot judge this."}}}`})
			return "typesafe", "jev-1.14.0", fake.URL
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			first := fakeFor(t, "typesafe", "")
			second := fakeFor(t, "openrouter", "")
			provider, model, endpoint := c.first(t, first)
			r, spy := runDecision(t, row(provider, model, endpoint)+row("openrouter", "typesafe/jev-1.14", second.URL))
			st := r.st.get("d")
			if !c.moves {
				if r.code == 0 || !strings.Contains(st.Error, c.err) || len(second.Calls()) != 0 || len(spy.keys) != 1 {
					t.Errorf("exit %d, %q, second row called %d times, slots %v", r.code, st.Error, len(second.Calls()), spy.keys)
				}
				return
			}
			if r.code != 0 || !reflect.DeepEqual(st.Outputs, decisionWant) || len(second.Calls()) != 1 {
				t.Fatalf("exit %d, %q, second row called %d times\n%s", r.code, st.Error, len(second.Calls()), r.output)
			}
			if want := []string{"decision-model.typesafe", "decision-model.openrouter"}; c.name != "key not set" && !reflect.DeepEqual(spy.keys, want) {
				t.Errorf("slots %v, want %v", spy.keys, want)
			}
			if !strings.Contains(r.output, "trying the next llm row") {
				t.Errorf("output %q", r.output)
			}
		})
	}
}

// pinned runs decision-model steps with their decision model pinned to row,
// as --set @<name> llm=<row> does.
type pinned struct {
	slotSpy
	row int
}

func (p *pinned) Run(ctx context.Context, t *engine.Task) engine.Result {
	t.Step.DecisionModel.Model.Pin = &p.row
	return p.slotSpy.Run(ctx, t)
}

// A pinned row is the only one asked: the rows before it are never called.
func TestDecisionModelPinnedRow(t *testing.T) {
	first := fakeFor(t, "typesafe", "")
	second := fakeFor(t, "openrouter", "")
	p := &pinned{row: 1}
	runners := Runners()
	runners[spec.KindDecisionModel] = p
	r := runLooprailWith(t, triageSteps+row("typesafe", "jev-1.14.0", first.URL)+row("openrouter", "typesafe/jev-1.14", second.URL), nil, nil, runners)
	if r.code != 0 || len(first.Calls()) != 0 || len(second.Calls()) != 1 || !reflect.DeepEqual(p.keys, []string{"decision-model.openrouter"}) {
		t.Errorf("exit %d, rows called %d and %d times, slots %v\n%s", r.code, len(first.Calls()), len(second.Calls()), p.keys, r.output)
	}
}

// Every row failing fails the step, naming each row, and a key a provider
// echoes in its error is hidden.
func TestDecisionModelEveryRowFails(t *testing.T) {
	fake := fakeFor(t, "typesafe", "")
	key := os.Getenv("TYPESAFE_API_KEY")
	fake.FailModel("jev-1.14.0", systemonetest.Reply{Status: 401, Body: `{"detail":{"error_type":"authentication_error","message":"Invalid key ` + key + `"}}`})
	t.Setenv("OPENAI_API_KEY", "")
	r, _ := runDecision(t, row("typesafe", "jev-1.14.0", fake.URL)+row("openai", "gpt-6-luna", fake.URL))
	st := r.st.get("d")
	for _, want := range []string{"every llm row failed", "llm[0] typesafe jev-1.14.0: the API key was rejected", "llm[1] openai gpt-6-luna: the API key was rejected", "$OPENAI_API_KEY is not set"} {
		if r.code == 0 || !strings.Contains(st.Error, want) {
			t.Errorf("exit %d, error %q, want %q", r.code, st.Error, want)
		}
	}
	noKey(t, r, "typesafe")
}

func TestDecisionState(t *testing.T) {
	for text, want := range map[string]any{
		"plain text":            "plain text",
		`{"a": 1}`:              map[string]any{"a": json.Number("1")},
		" [1, 2] ":              []any{json.Number("1"), json.Number("2")},
		`{"a": 1} trailing`:     `{"a": 1} trailing`,
		"{not json":             "{not json",
		`["a"] ["b"]`:           `["a"] ["b"]`,
		"":                      "",
		`"a quoted string"`:     `"a quoted string"`,
		"  leading spaces kept": "  leading spaces kept",
	} {
		if got := decisionState(text); !reflect.DeepEqual(got, want) {
			t.Errorf("decisionState(%q) = %#v, want %#v", text, got, want)
		}
	}
}

// An answer that leaves out the probability of a criterion or a level fails
// the step, rather than reporting 0 for it.
func TestDecisionOutputsMissingProbability(t *testing.T) {
	yes := true
	qs := map[string]*spec.Question{
		"dept":  {Type: spec.QuestionChoice, Probabilities: &yes, Criteria: map[string]string{"billing": "B.", "shipping": "S."}},
		"anger": {Type: spec.QuestionScore, Probabilities: &yes, Levels: []string{"low", "high"}},
	}
	for name, probs := range map[string]map[string]float64{"dept": {"billing": 1}, "anger": {"0": 1}} {
		res := &systemone.Response{Answers: map[string]systemone.Answer{
			"dept":  {Choice: "billing", Probabilities: map[string]float64{"billing": 0.9, "shipping": 0.1}},
			"anger": {Score: 0, Probabilities: map[string]float64{"0": 0.9, "1": 0.1}},
		}}
		a := res.Answers[name]
		a.Probabilities = probs
		res.Answers[name] = a
		if _, err := decisionOutputs(qs, res); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("question %q asks for probabilities, and the answer has none for", name)) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
