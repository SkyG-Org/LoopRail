package spec

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
)

const (
	dmTop   = "[metadata]\nspec_version = \"1.1.0\"\nname = \"x\"\n"
	dmStep  = "\n[[step.d]]\nkind = \"decision-model\"\ndescription = \"Decides.\"\nstate = \"s\"\n"
	dmUses  = dmStep + "decision-model = { name = \"triage\" }\n"
	dmYesNo = "\n[step.d.questions.ok]\ntype = \"yes-no\"\n"
	dmRow   = "\n[[decision-models.triage.llm]]\nprovider = \"typesafe\"\nmodel = \"jev-1.14.0\"\n"
	dmFile  = dmUses + dmYesNo + dmRow
	dmChild = "[metadata]\nspec_version = \"1.1.0\"\nname = \"c\"\n" + dmUses + dmYesNo
	dmRun   = "\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n"
	dmAgent = "\n[[step.code]]\nkind = \"agent\"\ndescription = \"Codes.\"\nbrief = \"b.md\"\nagent = { name = \"triage\" }\n\n[agents.triage]\nlifetime = \"step\"\n\n[[agents.triage.llm]]\nprovider = \"claude\"\n"
)

const (
	dmLocalRow = "\n[[decision-models.triage.llm]]\nprovider = \"local\"\nmodel = \"jev-latest\"\n"
	dmLocal    = "\n[decision-providers.local]\nformat = \"system-one\"\nendpoint = \"http://localhost:8080/v1/systemone\"\nauth_env = \"LOCAL_KEY\"\n"
)

func dmQuestion(name, body string) string {
	return "\n[step.d.questions." + name + "]\n" + body + "\n"
}

func manyQuestions(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(dmQuestion(fmt.Sprintf("q%d", i), "type = \"yes-no\""))
	}
	return b.String()
}

func manyCriteria(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf("c%d = \"C %d.\"", i, i)
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

func TestDecisionModelRules(t *testing.T) {
	const choice = "type = \"choice\"\ncriteria = { bug = \"A bug.\" }"
	for _, tt := range []struct {
		name, text string
		files      map[string]string
		rule       string
		field, msg string
	}{
		{name: "the row alone", text: dmTop + dmFile},
		{name: "with its header", text: dmTop + dmUses + dmYesNo + "\n[decision-models.triage]\n" + dmRow},
		{name: "child names the parent's", text: dmTop + dmRun + dmRow, files: map[string]string{"c.toml": dmChild}},
		{name: "child defines it the same", text: dmTop + dmRun + dmRow, files: map[string]string{"c.toml": dmChild + dmRow}},
		{name: "child defines it with the same provider of its own", text: dmTop + dmRun + dmLocalRow + dmLocal, files: map[string]string{"c.toml": dmChild + dmLocalRow + dmLocal}},
		{name: "used only by a child", text: dmTop + dmRun + dmRow, files: map[string]string{"c.toml": dmChild}},
		{name: "every preset", text: dmTop + dmFile + "\n[[decision-models.triage.llm]]\nprovider = \"commandcode\"\nmodel = \"typesafe/jev\"\n\n[[decision-models.triage.llm]]\nprovider = \"opencode\"\nmodel = \"jev-1.14\"\n\n[[decision-models.triage.llm]]\nprovider = \"openrouter\"\nmodel = \"typesafe/jev-1.14\"\nendpoint = \"https://openrouter.ai/api/alpha/decisions\"\n\n[[decision-models.triage.llm]]\nprovider = \"openai\"\nmodel = \"gpt-6-luna\"\n\n[[decision-models.triage.llm]]\nprovider = \"google\"\nmodel = \"gemini-decision-1\"\n"},
		{name: "a provider of the file and its limit", text: dmTop + dmUses + dmYesNo + dmLocalRow + dmLocal + "\n[limits.decision-model.local]\nmax_parallel = 2\n"},
		{name: "a provider of the file with no key", text: dmTop + dmUses + dmYesNo + dmLocalRow + "\n[decision-providers.local]\nformat = \"openai-decisions\"\nendpoint = \"https://example.com/v1/decisions\"\n"},
		{name: "100 questions on commandcode", text: dmTop + dmUses + manyQuestions(100) + "\n[[decision-models.triage.llm]]\nprovider = \"commandcode\"\nmodel = \"typesafe/jev\"\n"},

		{name: "1 step provider", text: dmTop + dmUses + "provider = \"typesafe\"\n" + dmYesNo + dmRow, rule: "step-provider", field: "step.d.provider", msg: `[decision-models.<name>] and set decision-model = { name = "..." }`},
		{name: "2 provider on the step's decision-model", text: dmTop + dmStep + "decision-model = { name = \"triage\", provider = \"typesafe\" }\n" + dmYesNo + dmRow, rule: "decision-model-only-name", field: "step.d.decision-model.provider", msg: "belongs on [[decision-models.<name>.llm]]"},
		{name: "2 model on the step's decision-model", text: dmTop + dmStep + "decision-model = { name = \"triage\", model = \"m\" }\n" + dmYesNo + dmRow, rule: "decision-model-only-name", field: "step.d.decision-model.model", msg: "belongs on [[decision-models.<name>.llm]]"},
		{name: "2 another field on the step's decision-model", text: dmTop + dmStep + "decision-model = { name = \"triage\", lifetime = \"run\" }\n" + dmYesNo + dmRow, rule: "decision-model-only-name", field: "step.d.decision-model.lifetime", msg: "has only name"},
		{name: "2 no name", text: dmTop + dmStep + "decision-model = {}\n" + dmYesNo, rule: "decision-model-name-required", field: "step.d.decision-model.name", msg: "is required"},
		{name: "2 unknown name", text: dmTop + dmUses + dmYesNo, rule: "decision-model-name-missing", field: "step.d.decision-model.name", msg: `no decision model is named "triage"`},
		{name: "3 no rows", text: dmTop + dmUses + dmYesNo + "\n[decision-models.triage]\n", rule: "decision-models-llm-empty", field: "decision-models.triage.llm", msg: "is required"},
		{name: "3 row with no provider", text: dmTop + dmUses + dmYesNo + "\n[[decision-models.triage.llm]]\nmodel = \"m\"\n", rule: "decision-models-llm-provider", field: "decision-models.triage.llm[0].provider", msg: "is required"},
		{name: "3 row with an unknown provider", text: dmTop + dmUses + dmYesNo + "\n[[decision-models.triage.llm]]\nprovider = \"gpt\"\nmodel = \"m\"\n", rule: "decision-models-llm-provider", field: "decision-models.triage.llm[0].provider", msg: `"gpt" is not a provider; use one of typesafe, commandcode, opencode, openrouter, openai, google, or a [decision-providers.<name>] of the file`},
		{name: "3 row naming jev", text: dmTop + dmUses + dmYesNo + "\n[[decision-models.triage.llm]]\nprovider = \"jev\"\nmodel = \"m\"\n", rule: "decision-models-llm-provider", field: "decision-models.triage.llm[0].provider", msg: `"jev" is "typesafe" since spec 1.1.0`},
		{name: "3 row with no model", text: dmTop + dmUses + dmYesNo + "\n[[decision-models.triage.llm]]\nprovider = \"typesafe\"\n", rule: "decision-models-llm-model", field: "decision-models.triage.llm[0].model", msg: "is required"},
		{name: "3 row with a bad endpoint", text: dmTop + dmFile + "endpoint = \"ftp://example.com\"\n", rule: "decision-endpoint", field: "decision-models.triage.llm[0].endpoint", msg: `"ftp://example.com" is not an http or https URL`},
		{name: "3 row endpoint at 1.0.0", text: strings.Replace(dmTop, "1.1.0", "1.0.0", 1) + dmFile + "endpoint = \"https://example.com\"\n", rule: "spec-since", field: "decision-models.triage.llm.endpoint", msg: "1.1.0"},
		{name: "11 provider named like a preset", text: dmTop + dmFile + "\n[decision-providers.openai]\nformat = \"system-one\"\nendpoint = \"http://localhost:8080\"\n", rule: "decision-providers-name", field: "decision-providers.openai", msg: `"openai" is a preset`},
		{name: "11 provider with no format", text: dmTop + dmUses + dmYesNo + dmLocalRow + "\n[decision-providers.local]\nendpoint = \"http://localhost:8080\"\n", rule: "decision-providers-format", field: "decision-providers.local.format", msg: "is required; use one of system-one, openai-decisions, gemini-decisions"},
		{name: "11 provider with an unknown format", text: dmTop + dmUses + dmYesNo + dmLocalRow + "\n[decision-providers.local]\nformat = \"anthropic\"\nendpoint = \"http://localhost:8080\"\n", rule: "decision-providers-format", field: "decision-providers.local.format", msg: `"anthropic" is not a format`},
		{name: "11 provider with no endpoint", text: dmTop + dmUses + dmYesNo + dmLocalRow + "\n[decision-providers.local]\nformat = \"system-one\"\n", rule: "decision-providers-endpoint-required", field: "decision-providers.local.endpoint", msg: "is required"},
		{name: "11 provider with a bad endpoint", text: dmTop + dmUses + dmYesNo + dmLocalRow + "\n[decision-providers.local]\nformat = \"system-one\"\nendpoint = \"localhost:8080\"\n", rule: "decision-endpoint", field: "decision-providers.local.endpoint", msg: "is not an http or https URL"},
		{name: "11 provider with a bad auth_env", text: dmTop + dmUses + dmYesNo + dmLocalRow + "\n[decision-providers.local]\nformat = \"system-one\"\nendpoint = \"http://localhost:8080\"\nauth_env = \"1KEY\"\n", rule: "decision-providers-auth-env", field: "decision-providers.local.auth_env", msg: `"1KEY" is not a variable's name`},
		{name: "11 provider no row names", text: dmTop + dmFile + dmLocal, rule: "decision-providers-unused", field: "decision-providers.local", msg: `no llm row names the decision provider "local"`},
		{name: "11 provider at 1.0.0", text: strings.Replace(dmTop, "1.1.0", "1.0.0", 1) + dmUses + dmYesNo + dmLocalRow + dmLocal, rule: "spec-since", field: "decision-providers", msg: "1.1.0"},
		{name: "12 101 questions on commandcode", text: dmTop + dmUses + manyQuestions(101) + dmRow + "\n[[decision-models.triage.llm]]\nprovider = \"commandcode\"\nmodel = \"typesafe/jev\"\n", rule: "questions-provider-cap", field: "step.d.questions", msg: "commandcode takes at most 100 questions, and this has 101"},
		{name: "12 256 criteria on typesafe", text: dmTop + dmUses + dmRow + dmQuestion("q", "type = \"choice\"\ncriteria = "+manyCriteria(256)), rule: "questions-provider-cap", field: "step.d.questions.q.criteria", msg: "typesafe takes at most 255 criteria, and this has 256"},
		{name: "13 limit on a provider the file lacks", text: dmTop + dmFile + "\n[limits.decision-model.local]\nmax_parallel = 2\n", rule: "provider", field: "limits.decision-model.local", msg: `"local" is not a provider`},
		{name: "4 shares a name with an agent", text: dmTop + dmFile + dmAgent, rule: "decision-models-agent-name", field: "decision-models.triage", msg: `share the name "triage"`},
		{name: "5 unused", text: dmTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n" + dmRow, rule: "decision-models-unused", field: "decision-models.triage", msg: `no step names the decision model "triage"`},
		{name: "5 unused by the file and what it runs", text: dmTop + dmRun + dmRow, files: map[string]string{"c.toml": "[metadata]\nspec_version = \"1.0.0\"\nname = \"c\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"}, rule: "decision-models-unused", field: "decision-models.triage", msg: "no step names"},
		{name: "6 child redefines it", text: dmTop + dmRun + dmRow, files: map[string]string{"c.toml": dmChild + dmRow + "endpoint = \"https://example.com/v1/systemone\"\n"}, rule: "decision-models-redefine", field: "step.c.looprail", msg: `c.toml defines decision model "triage" with different llm rows`},
		{name: "7 score with no levels", text: dmTop + dmUses + dmRow + dmQuestion("q", "type = \"score\""), rule: "score-levels", field: "step.d.questions.q.levels", msg: "needs 2 to 10 levels"},
		{name: "7 score with one level", text: dmTop + dmUses + dmRow + dmQuestion("q", "type = \"score\"\nlevels = [\"a\"]"), rule: "score-levels", field: "step.d.questions.q.levels", msg: "has 1"},
		{name: "7 score with eleven levels", text: dmTop + dmUses + dmRow + dmQuestion("q", "type = \"score\"\nlevels = [\"0\", \"1\", \"2\", \"3\", \"4\", \"5\", \"6\", \"7\", \"8\", \"9\", \"10\"]"), rule: "score-levels", field: "step.d.questions.q.levels", msg: "has 11"},
		{name: "8 levels on a choice", text: dmTop + dmUses + dmRow + dmQuestion("q", choice+"\nlevels = [\"a\", \"b\"]"), rule: "levels-not-score", field: "step.d.questions.q.levels", msg: "only a score has levels"},
		{name: "8 levels on a yes-no", text: dmTop + dmUses + dmRow + dmQuestion("q", "type = \"yes-no\"\nlevels = [\"a\", \"b\"]"), rule: "levels-not-score", field: "step.d.questions.q.levels", msg: "only a score has levels"},
		{name: "9 probabilities on a yes-no", text: dmTop + dmUses + dmRow + dmQuestion("q", "type = \"yes-no\"\nprobabilities = false"), rule: "probabilities-yes-no", field: "step.d.questions.q.probabilities", msg: "has no probabilities"},
		{name: "10 named like a confidence", text: dmTop + dmUses + dmRow + dmQuestion("category", choice) + dmQuestion("category_confidence", "type = \"yes-no\""), rule: "question-output-name", field: "step.d.questions.category_confidence", msg: `an output question "category" sets`},
		{name: "10 named like probabilities", text: dmTop + dmUses + dmRow + dmQuestion("category", choice+"\nprobabilities = true") + dmQuestion("category_probabilities", "type = \"yes-no\""), rule: "question-output-name", field: "step.d.questions.category_probabilities", msg: `an output question "category" sets`},
		{name: "10 probabilities it does not set", text: dmTop + dmUses + dmRow + dmQuestion("category", choice) + dmQuestion("category_probabilities", "type = \"yes-no\"")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.files == nil {
				tt.files = map[string]string{}
			}
			err := loadAgents(t, tt.text, tt.files)
			if tt.rule == "" {
				if err != nil {
					t.Fatalf("should load, but: %v", err)
				}
				return
			}
			var errs Errors
			if !errors.As(err, &errs) {
				t.Fatalf("should fail with %s, but: %v", tt.rule, err)
			}
			for _, e := range errs {
				if e.Rule != tt.rule {
					t.Errorf("breaks %s, want only %s: %v", e.Rule, tt.rule, errs)
				}
			}
			if !slices.ContainsFunc(errs, func(e FieldError) bool { return e.Field == tt.field && strings.Contains(e.Msg, tt.msg) }) {
				t.Errorf("no error on %s with %q: %v", tt.field, tt.msg, errs)
			}
		})
	}
}

func TestDecisionModelSharesNameWithInheritedAgent(t *testing.T) {
	parentAgent := dmTop + dmRun + "\n[agents.triage]\nlifetime = \"step\"\n\n[[agents.triage.llm]]\nprovider = \"claude\"\n"
	childAgent := "[metadata]\nspec_version = \"1.0.0\"\nname = \"c\"\n" + dmAgent
	for name, tt := range map[string]struct{ text, child string }{
		"the parent's agent":          {parentAgent, dmChild + dmRow},
		"the parent's decision model": {dmTop + dmUses + dmYesNo + dmRow + dmRun, childAgent},
	} {
		err := loadAgents(t, tt.text, map[string]string{"c.toml": tt.child})
		var errs Errors
		if !errors.As(err, &errs) || len(errs) != 1 || errs[0].Rule != "looprail-invalid" {
			t.Fatalf("%s: %v", name, err)
		}
		if len(errs[0].Nested) != 1 || errs[0].Nested[0].Rule != "decision-models-agent-name" {
			t.Errorf("%s: nested %v", name, errs[0].Nested)
		}
	}
}

func loadDecisionModels(t *testing.T, text string, files map[string]string) *File {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := Parse([]byte(text), Source{Path: filepath.Join(dir, "x.toml"), Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestDecisionModelLookup(t *testing.T) {
	f := loadDecisionModels(t, dmTop+dmFile+dmRun, map[string]string{"c.toml": dmChild})
	m := f.DecisionModel("triage")
	if m == nil || m.Name != "triage" || len(m.LLM) != 1 || m.LLM[0].Provider != "typesafe" || m.LLM[0].Model != "jev-1.14.0" {
		t.Fatalf("got %+v", m)
	}
	child := f.Step("c").Child
	if len(child.DecisionModels) != 0 || child.DecisionModel("triage") != m {
		t.Errorf("the child finds %+v", child.DecisionModel("triage"))
	}
	for _, s := range []*Step{f.Step("d"), child.Step("d")} {
		if s.DecisionModel.Model != m || s.LimitKey() != "" || !slices.Equal(s.DecisionLimitKeys(), []string{"decision-model.typesafe"}) {
			t.Errorf("%s: model %+v, limit key %q", s.Field, s.DecisionModel.Model, s.LimitKey())
		}
	}
}

func TestSetPinsADecisionModel(t *testing.T) {
	second := "\n[[decision-models.triage.llm]]\nprovider = \"google\"\nmodel = \"gemini-decision-1\"\n"
	text := dmTop + dmFile + second + dmRun
	child := dmChild + dmRow + second
	f := loadDecisionModels(t, text, map[string]string{"c.toml": child})
	if err := f.ApplySets(Sets{"@triage": {LLM: new(1)}}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Step{f.Step("d"), f.Step("c").Child.Step("d")} {
		if m := s.DecisionModel.Model; !slices.Equal(m.Rows(), []int{1}) || !slices.Equal(s.DecisionLimitKeys(), []string{"decision-model.google"}) {
			t.Errorf("%s: rows %v, keys %v", s.Field, m.Rows(), s.DecisionLimitKeys())
		}
	}
	for _, tt := range []struct {
		set  AgentSet
		want string
	}{
		{AgentSet{LLM: new(2)}, "--set @triage: llm=2, but the decision model has 2 llm rows, from 0 to 1"},
		{AgentSet{Model: new("x")}, "--set @triage: a decision model takes only llm=<index>"},
		{AgentSet{LLM: new(0), Config: map[string]string{"a": "b"}}, "a decision model takes only llm=<index>"},
	} {
		f := loadDecisionModels(t, text, map[string]string{"c.toml": child})
		if err := f.ApplySets(Sets{"@triage": tt.set}); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%+v: %v, want %q", tt.set, err, tt.want)
		}
	}
	f = loadDecisionModels(t, text, map[string]string{"c.toml": child})
	if err := f.ApplySets(Sets{"@nosuch": {LLM: new(0)}}); err == nil || !strings.Contains(err.Error(), `no named agent is named "nosuch"; the looprail has none; the decision models are triage`) {
		t.Errorf("unknown name: %v", err)
	}
}

func TestDecisionLLMBackend(t *testing.T) {
	text := dmTop + dmUses + dmYesNo + dmLocalRow + dmLocal + dmRow + "endpoint = \"https://example.com/v1/systemone\"\n" +
		"\n[[decision-models.triage.llm]]\nprovider = \"google\"\nmodel = \"gemini-decision-1\"\n"
	rows := loadDecisionModels(t, text, nil).DecisionModel("triage").LLM
	for i, want := range []systemone.Backend{
		{Endpoint: "http://localhost:8080/v1/systemone", AuthEnv: "LOCAL_KEY", Format: systemone.FormatSystemOne},
		{Endpoint: "https://example.com/v1/systemone", AuthEnv: "TYPESAFE_API_KEY", Format: systemone.FormatSystemOne, MaxChoices: 255},
		{Endpoint: "https://generativelanguage.googleapis.com/v1beta/decisions", AuthEnv: "GEMINI_API_KEY", AuthHeader: "x-goog-api-key", Format: systemone.FormatGemini},
	} {
		if got, ok := rows[i].Backend(); !ok || got != want {
			t.Errorf("row %d: %+v, want %+v", i, got, want)
		}
	}
	if rows[0].Custom == nil || rows[0].Custom.Name != "local" {
		t.Errorf("the local row's provider is %+v", rows[0].Custom)
	}
}

func TestQuestionOutputs(t *testing.T) {
	text := dmTop + dmUses + dmRow +
		dmQuestion("ok", "type = \"yes-no\"") +
		dmQuestion("kind", "type = \"choice\"\ncriteria = { bug = \"A bug.\", docs = \"Docs.\" }") +
		dmQuestion("pick", "type = \"choice\"\nprobabilities = true\ncriteria = { a = \"An a.\" }") +
		dmQuestion("risk", "type = \"score\"\nlevels = [\"low\", \"mid\", \"high\"]") +
		dmQuestion("size", "type = \"score\"\nprobabilities = true\nlevels = [\"s\", \"l\"]")
	out := loadDecisionModels(t, text, nil).Step("d").Out
	want := []string{"kind", "kind_confidence", "ok", "pick", "pick_confidence", "pick_probabilities", "risk", "risk_confidence", "size", "size_confidence", "size_probabilities"}
	if got := sortedKeys(out); !slices.Equal(got, want) {
		t.Fatalf("outputs %v, want %v", got, want)
	}
	schemaJSON := func(d *Declaration) string {
		t.Helper()
		b, err := json.Marshal(d.Schema.Table())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const unit = `{"maximum":1,"minimum":0,"type":"number"}`
	for name, want := range map[string]string{
		"ok":                 unit,
		"kind_confidence":    unit,
		"risk_confidence":    unit,
		"kind":               `{"enum":["bug","docs"],"type":"string"}`,
		"risk":               `{"maximum":2,"minimum":0,"type":"number"}`,
		"pick_probabilities": `{"items":{"properties":{"probability":` + unit + `,"value":{"enum":["a"],"type":"string"}},"required":["value","probability"],"type":"object"},"type":"array"}`,
		"size_probabilities": `{"items":{"properties":{"level":{"maximum":1,"minimum":0,"type":"integer"},"probability":` + unit + `},"required":["level","probability"],"type":"object"},"type":"array"}`,
	} {
		if got := schemaJSON(out[name]); got != want {
			t.Errorf("%s: schema %s, want %s", name, got, want)
		}
	}
}
