package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
	"github.com/SkyG-Org/LoopRail/looprail/internal/rules"
)

func loadSchema(t *testing.T) checker {
	t.Helper()
	data, err := JSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	return checker{root: root}
}

// tomlAsJSON decodes TOML and returns it as JSON decodes, the way an
// editor or validator sees a TOML file.
func tomlAsJSON(t *testing.T, text string) any {
	t.Helper()
	var m map[string]any
	if _, err := toml.Decode(text, &m); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// keepFloats makes TOML floats marshal as JSON floats, so 2.0 stays 2.0
// rather than becoming 2.
func keepFloats(v any) any {
	switch v := v.(type) {
	case float64:
		if v == math.Trunc(v) {
			return json.Number(strconv.FormatFloat(v, 'f', 1, 64))
		}
		return json.Number(strconv.FormatFloat(v, 'g', -1, 64))
	case map[string]any:
		for k, e := range v {
			v[k] = keepFloats(e)
		}
	case []any:
		for i, e := range v {
			v[i] = keepFloats(e)
		}
	case []map[string]any:
		for _, e := range v {
			keepFloats(e)
		}
	}
	return v
}

func TestRepoLooprailsMatchTheSchema(t *testing.T) {
	c := loadSchema(t)
	cases := []struct {
		dir, name string
	}{
		{filepath.Join("..", "..", "testdata", "demo"), "demo.toml"},
		{filepath.Join("..", "..", "..", ".agents", "looprails"), "single-ticket.toml"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			checkLooprailSchema(t, c, tt.dir, tt.name)
		})
	}
}

func checkLooprailSchema(t *testing.T, c checker, dir, name string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	v := tomlAsJSON(t, string(data))
	if errs := c.check(c.root, v, name); len(errs) > 0 {
		t.Errorf("%s does not match the schema:\n%s", name, strings.Join(errs, "\n"))
	}
	js, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := looprail.Parse(js, looprail.Source{Dir: dir, JSON: true}); err != nil {
		t.Errorf("the JSON form of %s does not load:\n%v", name, err)
	}

	steps := v.(map[string]any)["step"].(map[string]any)
	for _, s := range steps {
		s.([]any)[0].(map[string]any)["bogus"] = true
		break
	}
	v.(map[string]any)["also_bogus"] = 1
	errs := strings.Join(c.check(c.root, v, name), "\n")
	if !strings.Contains(errs, ".bogus: not allowed") || !strings.Contains(errs, name+".also_bogus: not allowed") {
		t.Errorf("%s with unknown fields: %s", name, errs)
	}
}

func TestExamplesMatchTheSchema(t *testing.T) {
	c := loadSchema(t)
	for _, e := range examples {
		if e.Missing != "" {
			continue
		}
		v, ok := document(e)
		var errs []string
		if ok {
			errs = c.check(c.root, v, e.Name)
		} else {
			errs = []string{"not a document"}
		}
		switch {
		case e.Valid() && len(errs) > 0:
			t.Errorf("%s loads, but the schema rejects it:\n%s", e.Name, strings.Join(errs, "\n"))
		case e.SchemaRejects && len(errs) == 0:
			t.Errorf("%s fails to load, and the schema should reject it too", e.Name)
		case !e.Valid() && !e.SchemaRejects && len(errs) > 0:
			t.Errorf("%s is rejected by the schema too; set SchemaRejects:\n%s", e.Name, strings.Join(errs, "\n"))
		}
	}
}

// document decodes an example as a validator would, and fails on one
// that is not TOML or JSON at all.
func document(e example) (any, bool) {
	data := []byte(e.TOML)
	if !e.JSON {
		var m map[string]any
		if _, err := toml.Decode(e.TOML, &m); err != nil {
			return nil, false
		}
		var err error
		if data, err = json.Marshal(m); err != nil {
			return nil, false
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return nil, false
	}
	return v, true
}

func TestSchemaRejects(t *testing.T) {
	c := loadSchema(t)
	for _, tt := range []struct{ name, toml, want string }{
		{"no name", "[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "name is required"},
		{"no steps", "name = \"x\"\n", "step is required"},
		{"bad kind", "name = \"x\"\n[[step.a]]\nkind = \"bash\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "is not one of"},
		{"enum without values", "name = \"x\"\n[inputs.static]\nm = { type = \"enum\", description = \"The m.\" }\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "values is required"},
		{"bound on the wrong type", "name = \"x\"\n[inputs.static]\nn = { type = \"int\", description = \"The n.\", min_length = 1 }\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "min_length: not allowed"},
		{"choice without criteria", "name = \"x\"\n[[step.d]]\nkind = \"decision-model\"\ndescription = \"Runs d.\"\nprovider = \"jev\"\nstate = \"s\"\n[step.d.questions.q]\ntype = \"choice\"\n", "criteria is required"},
		{"two elements", "name = \"x\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "matches none of anyOf"},
		{"zero limit", "name = \"x\"\n[limits.shell]\nmax_parallel = 0\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "is below 1"},
	} {
		errs := strings.Join(c.check(c.root, tomlAsJSON(t, tt.toml), "file"), "\n")
		if !strings.Contains(errs, tt.want) {
			t.Errorf("%s: want %q, got %q", tt.name, tt.want, errs)
		}
	}
}

func TestJSONStepsMatchTheSchema(t *testing.T) {
	c := loadSchema(t)
	var v any
	if err := json.Unmarshal([]byte(`{"name": "hello", "step": {"hello": {"kind": "shell", "description": "Says hello.", "run": ["echo hello"]}}}`), &v); err != nil {
		t.Fatal(err)
	}
	if errs := c.check(c.root, v, "file"); len(errs) > 0 {
		t.Error(errs)
	}
}

func TestEveryFieldNeedsADescription(t *testing.T) {
	type inner struct {
		A string `toml:"a"`
	}
	type file struct {
		Name  string           `toml:"name"`
		Extra string           `toml:"extra"`
		Items map[string]inner `toml:"items"`
		Skip  string           `toml:"-"`
	}
	tabs := map[string]tableInfo{"": {Title: "Top"}, "item": {Title: "Item"}}
	fs := map[string]field{
		"name":   {Desc: "The name."},
		"items":  {Desc: "Items.", Key: "item", Def: "item"},
		"item.a": {Desc: "A."},
	}
	_, err := build(reflect.TypeFor[file](), fs, tabs)
	if err == nil || !strings.Contains(err.Error(), `the field extra has no description; add "extra"`) {
		t.Errorf("a field with no description: %v", err)
	}

	fs["extra"] = field{Desc: "Extra."}
	fs["item.b"] = field{Desc: "B."}
	_, err = build(reflect.TypeFor[file](), fs, tabs)
	if err == nil || !strings.Contains(err.Error(), "describes item.b, which the schema has no field for") {
		t.Errorf("a description with no field: %v", err)
	}

	delete(fs, "item.b")
	if _, err := build(reflect.TypeFor[file](), fs, tabs); err != nil {
		t.Errorf("a complete description fails: %v", err)
	}
}

func TestEveryKindTypeAndProviderNeedsADescription(t *testing.T) {
	if err := described("kind", append(slices.Clone(looprail.Kinds), "new-kind"), kindDescs); err == nil || !strings.Contains(err.Error(), "the kind new-kind has no description") {
		t.Errorf("a kind with no description: %v", err)
	}
	if err := described("kind", looprail.Kinds[1:], kindDescs); err == nil || !strings.Contains(err.Error(), "which the code does not list") {
		t.Errorf("a description with no kind: %v", err)
	}
}

func TestExamplesMustDoWhatTheySay(t *testing.T) {
	good := example{Name: "good", TOML: "\nname = \"x\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"}
	broken := good
	broken.Name, broken.TOML = "broken", strings.Replace(good.TOML, `run = ["true"]`, `run = []`, 1)
	twice := broken
	twice.Name, twice.TOML, twice.Err, twice.Rule = "twice", strings.Replace(broken.TOML, `kind = "shell"`, `kind = "shell"`+"\nneeds = [\"nope\"]", 1), "is empty", "run-empty"
	for _, tt := range []struct {
		ex   example
		want string
	}{
		{broken, "example broken should load, but fails:\nstep.a.run: is empty"},
		{example{Name: "loads", TOML: good.TOML, Err: "unknown field"}, `example loads should fail with "unknown field", but loads`},
		{example{Name: "other", TOML: broken.TOML, Err: "unknown field"}, `example other should fail with "unknown field", but fails with:`},
		{example{Name: "valid-rule", TOML: good.TOML, Rule: "run-empty"}, "example valid-rule loads, so it breaks no rule"},
		{example{Name: "wrong-rule", TOML: broken.TOML, Err: "is empty", Rule: "kind"}, `example wrong-rule should break only the rule "kind", but breaks ["run-empty"]`},
		{twice, `example twice should break only the rule "run-empty", but breaks ["run-empty" "no-such-step"]`},
	} {
		_, err := checkExamples([]example{good, tt.ex})
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: want %q, got %v", tt.ex.Name, tt.want, err)
		}
	}
	got, err := checkExamples([]example{good, {Name: "brief", TOML: "\nname = \"x\"\n\n[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = { command = [\"a\"] }\nbrief = \"b/brief.md\"\n", Files: map[string]string{"b/brief.md": "{{ inputs.nope }}"}, Err: "no input", Rule: "no-such-input"}})
	if err != nil || got["brief"] != `step.a.brief: {{ inputs.nope }}: no input is named "nope"` {
		t.Errorf("an example's error is not shown relative to its folder: %q, %v", got["brief"], err)
	}
}

func TestEveryRuleNeedsAnExample(t *testing.T) {
	if _, err := ruleExamples(examples); err != nil {
		t.Fatal(err)
	}
	without := slices.DeleteFunc(slices.Clone(examples), func(e example) bool { return e.Rule == "needs-cycle" })
	unknown := append(slices.Clone(examples), example{Name: "made-up", Err: "x", Rule: "made-up"})
	exempt := append(slices.Clone(examples), example{Name: "path", Err: "x", Rule: "looprail-path"})
	for _, tt := range []struct {
		name string
		exs  []example
		want string
	}{
		{"a rule with no example", without, `the rule needs-cycle has no example; add an invalid example with Rule: "needs-cycle"`},
		{"an unknown rule", unknown, `example made-up names the rule "made-up", which does not exist`},
		{"an exempt rule with an example", exempt, "the rule looprail-path has an example, so remove it from noExample"},
	} {
		_, err := ruleExamples(tt.exs)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: want %q, got %v", tt.name, tt.want, err)
		}
	}
}

func TestOutputIsDeterministic(t *testing.T) {
	for _, gen := range []func() ([]byte, error){Markdown, JSONSchema} {
		a, err := gen()
		if err != nil {
			t.Fatal(err)
		}
		for range 3 {
			b, err := gen()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(a, b) {
				t.Fatal("two generations differ")
			}
		}
	}
}

func TestTypeFieldsMatchTheLoader(t *testing.T) {
	values := map[string]string{
		"min_length": "1", "max_length": "2", "min": "1", "max": "2",
		"values": `["a"]`, "items": "{ f = { type = \"string\" } }",
	}
	for _, typ := range looprail.OutputTypes {
		for _, f := range slices.Sorted(maps.Keys(values)) {
			text := fmt.Sprintf("name = \"x\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n[step.a.outputs]\no = { type = %q, description = \"An output.\", %s = %s%s }\n", typ, f, values[f], enumValues(typ, f))
			_, err := looprail.Parse([]byte(text), looprail.Source{})
			allowed := slices.Contains(typeFields[typ], f)
			if allowed && err != nil || !allowed && err == nil {
				t.Errorf("%s with %s: typeFields says allowed=%v, the loader says %v", typ, f, allowed, err)
			}
		}
	}
}

func enumValues(typ, f string) string {
	if typ == "enum" && f != "values" {
		return `, values = ["a"]`
	}
	return ""
}

func TestMarkdownShowsEveryTable(t *testing.T) {
	m, err := newModel()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(specTemplate, `{% table "override" %}`, "", 1)
	if _, err := m.markdown(text, examples); err == nil || !strings.Contains(err.Error(), "shows the table override 0 times") {
		t.Errorf("a missing table: %v", err)
	}
	m, _ = newModel()
	text = strings.Replace(specTemplate, `{% examples "shell" %}`, "", 1)
	if _, err := m.markdown(text, examples); err == nil || !strings.Contains(err.Error(), `in the section "shell", which spec.md.tmpl shows 0 times`) {
		t.Errorf("a missing section: %v", err)
	}
	m, _ = newModel()
	text = strings.Replace(specTemplate, "## Briefs", "## Brief files", 1)
	if _, err := m.markdown(text, examples); err == nil || !strings.Contains(err.Error(), "the link #briefs goes to no heading") {
		t.Errorf("a broken link: %v", err)
	}
}

func TestSchemaAgreesWithTheLoader(t *testing.T) {
	c := loadSchema(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("Do it."), 0o644); err != nil {
		t.Fatal(err)
	}
	const (
		top   = "name = \"x\"\n"
		shell = "[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
		agent = "[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = { command = [\"a\"] }\n"
		gate  = "[[step.a]]\nkind = \"agent-gate\"\ndescription = \"Runs a.\"\nagent = { command = [\"a\"] }\n"
		human = "[[step.a]]\nkind = \"human\"\ndescription = \"Runs a.\"\n"
		run   = "[[step.r]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n"
		sgate = "[[step.a]]\nkind = \"shell-gate\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
		str   = "[inputs.static.s]\ndescription = \"The s.\"\ntype = \"string\"\n"
	)
	for _, tt := range []struct {
		name, toml string
		valid      bool
	}{
		{"shell", top + shell, true},
		{"shell with empty other-kind strings", top + shell + "brief = \"\"\naccept = \"\"\nprovider = \"\"\nstate = \"\"\nask = \"\"\n", true},
		{"shell with brief", top + shell + "brief = \"b.md\"\n", false},
		{"shell with a bad provider", top + shell + "provider = \"nope\"\n", false},
		{"empty optional strings", top + shell + "when = \"\"\ncwd = \"\"\non_fail = \"\"\nfor_each = \"\"\nfailover = \"\"\n", true},
		{"shell failover human", top + shell + "failover = \"human\"\n", true},
		{"shell failover agent", top + shell + "failover = \"agent\"\n", false},
		{"bad failover", top + shell + "failover = \"nobody\"\n", false},
		{"max_loops with on_fail", top + shell + "on_fail = \"a\"\nmax_loops = 1\n", true},
		{"max_loops with empty on_fail", top + shell + "on_fail = \"\"\nmax_loops = 1\n", false},
		{"max_loops with no on_fail", top + shell + "max_loops = 1\n", false},
		{"max_loops below 1", top + shell + "on_fail = \"a\"\nmax_loops = 0\n", false},
		{"agent", top + agent + "brief = \"b.md\"\n", true},
		{"agent failover empty", top + agent + "brief = \"b.md\"\nfailover = \"\"\n", true},
		{"agent failover agent", top + agent + "brief = \"b.md\"\nfailover = \"agent\"\n", true},
		{"agent with empty brief", top + agent + "brief = \"\"\n", false},
		{"agent with no brief", top + agent, false},
		{"agent with empty model", top + agent[:len(agent)-3] + ", model = \"\" }\nbrief = \"b.md\"\n", true},
		{"agent with an empty command", top + "[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = { command = [\"\"] }\nbrief = \"b.md\"\n", false},
		{"agent env", top + agent + "brief = \"b.md\"\nenv = { A_1 = \"x\", _B = \"\" }\n", true},
		{"agent empty env", top + agent + "brief = \"b.md\"\nenv = {}\n", true},
		{"agent-gate env", top + gate + "brief = \"b.md\"\naccept = \"ok\"\nenv = { A = \"x\" }\n", true},
		{"env PATH", top + agent + "brief = \"b.md\"\nenv = { PATH = \"/bin\" }\n", false},
		{"env PWD", top + agent + "brief = \"b.md\"\nenv = { PWD = \"/\" }\n", false},
		{"env NBOT_LR_RUN_DIR", top + agent + "brief = \"b.md\"\nenv = { NBOT_LR_RUN_DIR = \"/tmp\" }\n", false},
		{"env NBOT_LR_ANY", top + agent + "brief = \"b.md\"\nenv = { NBOT_LR_ANY = \"x\" }\n", false},
		{"env NBOT_LRX", top + agent + "brief = \"b.md\"\nenv = { NBOT_LRX = \"x\" }\n", true},
		{"env name with a digit first", top + agent + "brief = \"b.md\"\nenv = { 1A = \"x\" }\n", false},
		{"env name with a dash", top + agent + "brief = \"b.md\"\nenv = { A-B = \"x\" }\n", false},
		{"env value with a NUL", top + agent + "brief = \"b.md\"\nenv = { A = \"x\\u0000y\" }\n", false},
		{"env value not a string", top + agent + "brief = \"b.md\"\nenv = { A = 1 }\n", false},
		{"shell env", top + shell + "env = { A = \"x\" }\n", false},
		{"human env", top + human + "ask = \"Go?\"\nenv = { A = \"x\" }\n", false},
		{"agent-gate", top + gate + "brief = \"b.md\"\naccept = \"ok\"\n", true},
		{"agent-gate with empty accept", top + gate + "brief = \"b.md\"\naccept = \"\"\n", false},
		{"agent-gate with empty brief", top + gate + "brief = \"\"\naccept = \"ok\"\n", false},
		{"decision-model", top + "[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\nprovider = \"jev\"\nstate = \"s\"\n[step.a.questions.q]\ntype = \"score\"\n", true},
		{"decision-model with empty provider", top + "[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\nprovider = \"\"\nstate = \"s\"\n[step.a.questions.q]\ntype = \"score\"\n", false},
		{"decision-model with empty state", top + "[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\nprovider = \"jev\"\nstate = \"\"\n[step.a.questions.q]\ntype = \"score\"\n", false},
		{"human", top + human + "ask = \"Go?\"\n", true},
		{"human with empty ask", top + human + "ask = \"\"\n", false},
		{"human with empty brief", top + human + "ask = \"Go?\"\nbrief = \"\"\n", true},
		{"looprail", top + run, true},
		{"looprail with an override", top + run + "[[step.r.override]]\nmatch = { hard = true }\nagent = { command = [\"a\"] }\n", true},
		{"looprail with empty looprail", top + "[[step.r]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"\"\n", false},
		{"looprail with no looprail", top + "[[step.r]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\n", false},
		{"looprail with when", top + run + "when = \"{{ inputs.x }}\"\n", false},
		{"looprail with on_fail", top + run + "on_fail = \"r\"\n", false},
		{"looprail with failover human", top + run + "failover = \"human\"\n", false},
		{"looprail with run", top + run + "run = [\"true\"]\n", false},
		{"looprail with outputs", top + run + "[step.r.outputs]\no = { type = \"string\", description = \"An o.\" }\n", false},
		{"looprail with for_each and needs", top + shell + "[step.a.outputs]\nl = { type = \"list\", description = \"The l.\" }\n" + run + "needs = [\"a\"]\nfor_each = \"{{ steps.a.outputs.l }}\"\n", true},
		{"shell with an override", top + shell + "[[step.a.override]]\nmatch = { hard = true }\nagent = { command = [\"a\"] }\n", false},
		{"shell with looprail", top + shell + "looprail = \"c.toml\"\n", false},
		{"a top-level run", top + "run = \"c.toml\"\n" + shell, false},
		{"empty step name", top + "[[step.\"\"]]\nkind = \"shell\"\nrun = [\"true\"]\n", false},
		{"blank name", "name = \" \"\n" + shell, false},
		{"no steps", top, false},
		{"step = {}", top + "step = {}\n", false},
		{"max_loops 2.0", top + shell + "on_fail = \"a\"\nmax_loops = 2.0\n", true},
		{"max_loops 2.5", top + shell + "on_fail = \"a\"\nmax_loops = 2.5\n", false},
		{"accept_exit [1.0]", top + sgate + "accept_exit = [0, 1.0]\n", true},
		{"accept_exit [1.5]", top + sgate + "accept_exit = [0, 1.5]\n", false},
		{"max_parallel 2.0", top + shell + "[limits.shell]\nmax_parallel = 2.0\n", true},
		{"max_parallel 2.5", top + shell + "[limits.shell]\nmax_parallel = 2.5\n", false},
		{"min_length 1.0", top + str + "min_length = 1.0\nmax_length = 3.0\n" + shell, true},
		{"min_length 1.5", top + str + "min_length = 1.5\n" + shell, false},
		{"max_length 2.5", top + str + "max_length = 2.5\n" + shell, false},
		{"output max_length 2.0", top + shell + "[step.a.outputs.o]\ndescription = \"The o.\"\ntype = \"string\"\nmax_length = 2.0\n", true},
		{"output max_length 2.5", top + shell + "[step.a.outputs.o]\ndescription = \"The o.\"\ntype = \"string\"\nmax_length = 2.5\n", false},
		{"int input bounds and default 2.0", top + "[inputs.static.i]\ndescription = \"The i.\"\ntype = \"int\"\nmin = 1.0\nmax = 3.0\ndefault = 2.0\n" + shell, true},
	} {
		errs := c.check(c.root, tomlAsJSON(t, tt.toml), "file")
		var doc map[string]any
		if _, err := toml.Decode(tt.toml, &doc); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(keepFloats(doc))
		if err != nil {
			t.Fatal(err)
		}
		for _, src := range []looprail.Source{{Dir: dir}, {Dir: dir, JSON: true}} {
			text := []byte(tt.toml)
			if src.JSON {
				text = data
			}
			_, err := looprail.Parse(text, src)
			switch {
			case (err == nil) != tt.valid:
				t.Errorf("%s (JSON %v): want valid=%v, the loader says %v", tt.name, src.JSON, tt.valid, err)
			case (len(errs) == 0) != tt.valid:
				t.Errorf("%s: the loader says valid=%v, the schema says %v", tt.name, tt.valid, errs)
			}
		}
	}
}

func TestAllHoldsEveryPackagesRules(t *testing.T) {
	ids := map[string]bool{}
	for _, r := range rules.All() {
		ids[r.ID] = true
	}
	newRule := regexp.MustCompile(`rules\.New\(rules\.\w+, "([^"]+)"`)
	for _, file := range []string{"../looprail/rules.go", "../tmpl/rules.go"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found := newRule.FindAllSubmatch(src, -1)
		if len(found) == 0 {
			t.Fatalf("%s declares no rules", file)
		}
		for _, m := range found {
			if !ids[string(m[1])] {
				t.Errorf("rules.All() lacks %s from %s, so the spec would not list it; import its package from the generator", m[1], file)
			}
		}
	}
}

func TestPlatformTextIsElided(t *testing.T) {
	var m map[string]any
	jsonErr := json.Unmarshal([]byte(`["x"]`), &m)
	path := filepath.Join(t.TempDir(), "missing.toml")
	_, osErr := os.ReadFile(path)
	for _, tt := range []struct{ in, want string }{
		{"step.a.brief: " + osErr.Error(), "step.a.brief: open " + path + ": " + systemError},
		{"the file is not a JSON object: " + jsonErr.Error(), "the file is not a JSON object: " + jsonError},
	} {
		if got := normalize(tt.in); got != tt.want {
			t.Errorf("normalize(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
