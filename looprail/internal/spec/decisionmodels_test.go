package spec

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	dmTop   = "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n"
	dmStep  = "\n[[step.d]]\nkind = \"decision-model\"\ndescription = \"Decides.\"\nstate = \"s\"\n"
	dmUses  = dmStep + "decision-model = { name = \"triage\" }\n"
	dmYesNo = "\n[step.d.questions.ok]\ntype = \"yes-no\"\n"
	dmRow   = "\n[[decision-models.triage.llm]]\nprovider = \"jev\"\n"
	dmFile  = dmUses + dmYesNo + dmRow
	dmChild = "[metadata]\nspec_version = \"1.0.0\"\nname = \"c\"\n" + dmUses + dmYesNo
	dmRun   = "\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n"
	dmAgent = "\n[[step.code]]\nkind = \"agent\"\ndescription = \"Codes.\"\nbrief = \"b.md\"\nagent = { name = \"triage\" }\n\n[agents.triage]\nlifetime = \"step\"\n\n[[agents.triage.llm]]\nprovider = \"claude\"\n"
)

func dmQuestion(name, body string) string {
	return "\n[step.d.questions." + name + "]\n" + body + "\n"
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
		{name: "child leaves out the default model", text: dmTop + dmRun + dmRow + "model = \"" + DefaultDecisionLLM + "\"\n", files: map[string]string{"c.toml": dmChild + dmRow}},
		{name: "used only by a child", text: dmTop + dmRun + "\n[[decision-models.triage.llm]]\nprovider = \"jev\"\n", files: map[string]string{"c.toml": dmChild}},

		{name: "1 step provider", text: dmTop + dmUses + "provider = \"jev\"\n" + dmYesNo + dmRow, rule: "step-provider", field: "step.d.provider", msg: `[decision-models.<name>] and set decision-model = { name = "..." }`},
		{name: "2 provider on the step's decision-model", text: dmTop + dmStep + "decision-model = { name = \"triage\", provider = \"jev\" }\n" + dmYesNo + dmRow, rule: "decision-model-only-name", field: "step.d.decision-model.provider", msg: "belongs on [[decision-models.<name>.llm]]"},
		{name: "2 model on the step's decision-model", text: dmTop + dmStep + "decision-model = { name = \"triage\", model = \"m\" }\n" + dmYesNo + dmRow, rule: "decision-model-only-name", field: "step.d.decision-model.model", msg: "belongs on [[decision-models.<name>.llm]]"},
		{name: "2 another field on the step's decision-model", text: dmTop + dmStep + "decision-model = { name = \"triage\", lifetime = \"run\" }\n" + dmYesNo + dmRow, rule: "decision-model-only-name", field: "step.d.decision-model.lifetime", msg: "has only name"},
		{name: "2 no name", text: dmTop + dmStep + "decision-model = {}\n" + dmYesNo, rule: "decision-model-name-required", field: "step.d.decision-model.name", msg: "is required"},
		{name: "2 unknown name", text: dmTop + dmUses + dmYesNo, rule: "decision-model-name-missing", field: "step.d.decision-model.name", msg: `no decision model is named "triage"`},
		{name: "3 no rows", text: dmTop + dmUses + dmYesNo + "\n[decision-models.triage]\n", rule: "decision-models-llm-empty", field: "decision-models.triage.llm", msg: "is required"},
		{name: "3 row with no provider", text: dmTop + dmUses + dmYesNo + "\n[[decision-models.triage.llm]]\nmodel = \"m\"\n", rule: "decision-models-llm-provider", field: "decision-models.triage.llm[0].provider", msg: "is required"},
		{name: "3 row with an unknown provider", text: dmTop + dmUses + dmYesNo + "\n[[decision-models.triage.llm]]\nprovider = \"gpt\"\n", rule: "decision-models-llm-provider", field: "decision-models.triage.llm[0].provider", msg: `"gpt" is not a provider`},
		{name: "4 shares a name with an agent", text: dmTop + dmFile + dmAgent, rule: "decision-models-agent-name", field: "decision-models.triage", msg: `share the name "triage"`},
		{name: "5 unused", text: dmTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n" + dmRow, rule: "decision-models-unused", field: "decision-models.triage", msg: `no step names the decision model "triage"`},
		{name: "5 unused by the file and what it runs", text: dmTop + dmRun + dmRow, files: map[string]string{"c.toml": "[metadata]\nspec_version = \"1.0.0\"\nname = \"c\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"}, rule: "decision-models-unused", field: "decision-models.triage", msg: "no step names"},
		{name: "6 child redefines it", text: dmTop + dmRun + dmRow, files: map[string]string{"c.toml": dmChild + dmRow + "model = \"other\"\n"}, rule: "decision-models-redefine", field: "step.c.looprail", msg: `c.toml defines decision model "triage" with different llm rows`},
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
	if m == nil || m.Name != "triage" || len(m.LLM) != 1 || m.LLM[0].Provider != "jev" || m.LLM[0].Model != DefaultDecisionLLM {
		t.Fatalf("got %+v", m)
	}
	child := f.Step("c").Child
	if len(child.DecisionModels) != 0 || child.DecisionModel("triage") != m {
		t.Errorf("the child finds %+v", child.DecisionModel("triage"))
	}
	for _, s := range []*Step{f.Step("d"), child.Step("d")} {
		if s.DecisionModel.Model != m || s.LimitKey() != "decision-model.jev" {
			t.Errorf("%s: model %+v, limit key %q", s.Field, s.DecisionModel.Model, s.LimitKey())
		}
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
	unit := func(name string, d *Decl) {
		t.Helper()
		if d.Type != "float" || *d.Min != 0 || *d.Max != 1 {
			t.Errorf("%s: %+v", name, d)
		}
	}
	unit("ok", out["ok"])
	unit("kind_confidence", out["kind_confidence"])
	unit("risk_confidence", out["risk_confidence"])
	if d := out["kind"]; d.Type != "enum" || !slices.Equal(d.Values, []string{"bug", "docs"}) {
		t.Errorf("kind: %+v", d)
	}
	if d := out["risk"]; d.Type != "float" || *d.Min != 0 || *d.Max != 2 {
		t.Errorf("risk: %+v", d)
	}
	pick := out["pick_probabilities"]
	if pick.Type != "list" || !slices.Equal(sortedKeys(pick.Items), []string{"probability", "value"}) || pick.Items["value"].Type != "enum" {
		t.Errorf("pick_probabilities: %+v", pick)
	}
	unit("a choice's probability", pick.Items["probability"])
	size := out["size_probabilities"]
	if size.Type != "list" || !slices.Equal(sortedKeys(size.Items), []string{"level", "probability"}) {
		t.Fatalf("size_probabilities: %+v", size)
	}
	if l := size.Items["level"]; l.Type != "int" || *l.Min != 0 || *l.Max != 1 {
		t.Errorf("level: %+v", l)
	}
	unit("a score's probability", size.Items["probability"])
}
