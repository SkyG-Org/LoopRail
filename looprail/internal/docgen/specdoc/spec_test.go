package specdoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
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
	"testing/fstest"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/Looprail/looprail/lrp"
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
	const top = "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n"
	for _, tt := range []struct{ name, toml, want string }{
		{"no name", "[metadata]\nspec_version = \"1.0.0\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "name is required"},
		{"no steps", top, "step is required"},
		{"bad kind", top + "[[step.a]]\nkind = \"bash\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "is not one of"},
		{"an empty enum", top + "[inputs.static]\nm = { description = \"The m.\", schema = { type = \"string\", enum = [] } }\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "has fewer than 1 items"},
		{"a keyword the schema does not allow", top + "[inputs.static]\nn = { description = \"The n.\", schema = { type = \"integer\", format = \"uri\" } }\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "format: not allowed"},
		{"choice without criteria", top + "[[step.d]]\nkind = \"decision-model\"\ndescription = \"Runs d.\"\ndecision-model = { name = \"t\" }\nstate = \"s\"\n[step.d.questions.q]\ntype = \"choice\"\n", "criteria is required"},
		{"score without levels", top + "[[step.d]]\nkind = \"decision-model\"\ndescription = \"Runs d.\"\ndecision-model = { name = \"t\" }\nstate = \"s\"\n[step.d.questions.q]\ntype = \"score\"\n", "levels is required"},
		{"a step-level provider", top + "[[step.d]]\nkind = \"decision-model\"\ndescription = \"Runs d.\"\nprovider = \"typesafe\"\nstate = \"s\"\n[step.d.questions.q]\ntype = \"yes-no\"\n", "decision-model is required"},
		{"two elements", top + "[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "matches none of anyOf"},
		{"zero limit", top + "[limits.shell]\nmax_parallel = 0\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", "is below 1"},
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
	if err := json.Unmarshal([]byte(`{"metadata": {"spec_version": "1.0.0", "name": "hello"}, "step": {"hello": {"kind": "shell", "description": "Says hello.", "run": ["echo hello"]}}}`), &v); err != nil {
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
	if err := described("kind", append(slices.Clone(spec.Kinds), "new-kind"), kindDescs); err == nil || !strings.Contains(err.Error(), "the kind new-kind has no description") {
		t.Errorf("a kind with no description: %v", err)
	}
	if err := described("kind", spec.Kinds[1:], kindDescs); err == nil || !strings.Contains(err.Error(), "which the code does not list") {
		t.Errorf("a description with no kind: %v", err)
	}
}

func TestExamplesMustDoWhatTheySay(t *testing.T) {
	good := example{Name: "good", TOML: "\n[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"}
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
	got, err := checkExamples([]example{good, {Name: "brief", TOML: "\n[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = { name = \"a\" }\nbrief = \"b/brief.md\"\n\n[agents.a]\nlifetime = \"step\"\n\n[[agents.a.llm]]\nprovider = \"claude\"\n", Files: map[string]string{"b/brief.md": "{{ inputs.nope }}"}, Err: "no input", Rule: "no-such-input"}})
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
	joined := func() ([]byte, error) {
		pages, err := Pages()
		var b bytes.Buffer
		for _, p := range pages {
			b.WriteString(p.Path + "\n")
			b.Write(p.Text)
		}
		return b.Bytes(), err
	}
	for _, gen := range []func() ([]byte, error){joined, All, JSONSchema} {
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

// changed copies the page templates, with edit applied to one.
func changed(t *testing.T, name string, edit func(string) string) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	err := fs.WalkDir(templates, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := fs.ReadFile(templates, p)
		out[p] = &fstest.MapFile{Data: data}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	old, ok := out[name]
	if !ok {
		old = &fstest.MapFile{}
	}
	text := edit(string(old.Data))
	if text == string(old.Data) {
		t.Fatalf("the edit changes nothing in %s", name)
	}
	if text == "" {
		delete(out, name)
	} else {
		out[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return out
}

func TestPagesShowEverythingOnce(t *testing.T) {
	remove := func(s string) func(string) string {
		return func(text string) string { return strings.Replace(text, s, "", 1) }
	}
	add := func(s string) func(string) string {
		return func(text string) string { return text + s }
	}
	for _, tt := range []struct {
		name, page string
		edit       func(string) string
		want       string
	}{
		{"a missing table", "kinds/looprail.md.tmpl", remove(`{% table "override" %}`), "the pages show the table override 0 times"},
		{"a table twice", "types.md.tmpl", add(`{% table "override" %}`), "the pages show the table override 2 times"},
		{"a missing section", "shell-quoting.md.tmpl", remove(`{% examples "shell-quoting" %}`), `in the section "shell-quoting", which the pages show 0 times`},
		{"a missing rule index", "rules.md.tmpl", remove(`{% ruleIndex %}`), "the pages show the rule index 0 times"},
		{"a broken anchor", "agents.md.tmpl", func(s string) string { return strings.Replace(s, "## Named agents", "## Agents with names", 1) }, "the link #named-agents on "},
		{"a link to no page", "index.md.tmpl", add("[x](nope.md)\n"), "the link nope.md on README.md goes to no page"},
		{"a link to no heading of a page", "index.md.tmpl", add("[x](kinds/api.md#nope)\n"), "the link kinds/api.md#nope on README.md goes to no heading"},
		{"an anchor two pages share", "limits.md.tmpl", add("\n## Briefs\n"), "briefs.md and limits.md both have the id #briefs"},
		{"a kind with no page", "kinds/api.md.tmpl", func(string) string { return "" }, "the kind api has no page; add pages/kinds/api.md.tmpl"},
		{"a template with no page", "kinds/bash.md.tmpl", add("Runs bash."), "pages/kinds/bash.md.tmpl is the template of no page"},
	} {
		m, err := newModel()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.pages(changed(t, tt.page, tt.edit), examples, embeddedLRPs(t)); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: want %q, got %v", tt.name, tt.want, err)
		}
	}
}

func embeddedLRPs(t *testing.T) lrp.Set {
	t.Helper()
	s, err := lrp.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestProposalsArePages(t *testing.T) {
	pages, err := Pages()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Page{}
	for _, p := range pages {
		byName[p.Name] = p
	}
	for name, want := range map[string]string{
		"proposals":      "| [LRP-0001](0001.md) |",
		"proposals/0001": "## Motivation (LRP-0001)",
		"changelog":      "# Changelog",
	} {
		p, ok := byName[name]
		if !ok {
			t.Errorf("no page %s", name)
			continue
		}
		if !strings.Contains(string(p.Text), want) {
			t.Errorf("the page %s does not hold %q:\n%s", name, want, p.Text)
		}
	}
	if got := byName["changelog"].Path; got != "CHANGELOG.md" {
		t.Errorf("the changelog is written to %s", got)
	}
}

func TestABreakingProposalNeedsItsGuide(t *testing.T) {
	files := fstest.MapFS{}
	dir := filepath.Join("..", "..", "..", "lrp")
	for _, pattern := range []string{"proposals/*.md", "migrations/*.md"} {
		matches, err := fs.Glob(os.DirFS(dir), pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range matches {
			data, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				t.Fatal(err)
			}
			files[f] = &fstest.MapFile{Data: data}
		}
	}
	// The made-up proposal takes the number after the highest real one, so a
	// new real LRP never collides with it.
	real, err := lrp.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range real.Proposals() {
		n = max(n, p.Number+1)
	}
	breaking := fmt.Sprintf("---\nlrp: %d\ntitle: A break\nauthor: A. Writer\nstatus: draft\ntype: breaking\nsince:\nsupersedes:\nmigration: 9.0.0\n---\n\n## Motivation\n\nBecause.\n", n)
	guide := fmt.Sprintf("---\nto: 9.0.0\nfrom: 0.5.0\nlrp: %d\n---\n\n## Steps\n\n1. `do-it` (automatic): do it.\n", n)
	file := fmt.Sprintf("proposals/%04d-a-break.md", n)
	files[file] = &fstest.MapFile{Data: []byte(breaking)}
	set, err := lrp.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	m, err := newModel()
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%s (%s) is breaking, and its migration guide migrations/9.0.0.md does not exist", lrp.ID(n), file)
	if _, err := m.pages(templates, examples, set); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got %v", want, err)
	}

	files["migrations/9.0.0.md"] = &fstest.MapFile{Data: []byte(guide)}
	if set, err = lrp.Load(files); err != nil {
		t.Fatal(err)
	}
	pages, err := m.pages(templates, examples, set)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(pages, func(p Page) bool { return p.Name == "migrations/9.0.0" })
	if i < 0 || pages[i].Path != "migrations/9.0.0.md" || !strings.Contains(string(pages[i].Text), "## Steps (to 9.0.0)") {
		t.Errorf("no guide page to 9.0.0 in %d pages", len(pages))
	}
}

func TestEverySinceIsChecked(t *testing.T) {
	set := embeddedLRPs(t)
	places := slices.Sorted(maps.Keys(fields))
	if err := checkSince(spec.SinceTable, places, set); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		edit func(map[string]spec.Since)
		want string
	}{
		{"a field with none", func(m map[string]spec.Since) { delete(m, "agent.name") }, `the field agent.name has no since; add "agent.name" to SinceTable`},
		{"a kind with none", func(m map[string]spec.Since) { delete(m, spec.KindPlace(spec.KindMCP)) }, `the kind mcp has no since; add "kind:mcp"`},
		{"no such place", func(m map[string]spec.Since) { m["step.owner"] = spec.Since{Version: "0.1.0", LRP: 1} }, "SinceTable in spec/since.go has step.owner, which is no field or kind"},
		{"no such LRP", func(m map[string]spec.Since) { m["step.when"] = spec.Since{Version: "0.1.0", LRP: 999} }, "the since of step.when names LRP-0999, which does not exist"},
		{"a bad version", func(m map[string]spec.Since) { m["step.when"] = spec.Since{Version: "0.1", LRP: 1} }, `the since of step.when: "0.1" is not MAJOR.MINOR.PATCH`},
		{"above spec.Version", func(m map[string]spec.Since) { m["step.when"] = spec.Since{Version: exNextMinor, LRP: 1} }, "spec.Version is " + spec.Version + ", lower than " + exNextMinor + ", the since of step.when; raise it"},
	} {
		table := maps.Clone(spec.SinceTable)
		tt.edit(table)
		if err := checkSince(table, places, set); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: want %q, got %v", tt.name, tt.want, err)
		}
	}
}

func TestASinceNeedsAnImplementedOrAcceptedLRP(t *testing.T) {
	files := fstest.MapFS{"proposals/0001-spec-versioning.md": &fstest.MapFile{Data: []byte("---\nlrp: 1\ntitle: T\nauthor: A\nstatus: draft\ntype: feature\n---\n")}}
	set, err := lrp.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	want := "the since of metadata.name names LRP-0001, which is draft; name an implemented or accepted LRP"
	if err := checkSince(spec.SinceTable, slices.Sorted(maps.Keys(fields)), set); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got %v", want, err)
	}
}

func TestEveryRuleGroupHasAPage(t *testing.T) {
	var ids []string
	for _, g := range rules.Groups {
		ids = append(ids, g.ID)
	}
	if err := described("rule group", append(ids, "new-group"), groupDescs); err == nil || !strings.Contains(err.Error(), "the rule group new-group has no description") {
		t.Errorf("a rule group with no description: %v", err)
	}
	names := Names()
	for _, k := range spec.Kinds {
		if !slices.Contains(names, "kinds/"+k) {
			t.Errorf("the kind %s has no page", k)
		}
	}
	for _, id := range ids {
		if !slices.Contains(names, "rules/"+id) {
			t.Errorf("the rule group %s has no page", id)
		}
	}
}

func TestPageNames(t *testing.T) {
	for in, want := range map[string]string{
		"": IndexName, "README.md": IndexName, "kinds/api": "kinds/api", "kinds/api.md": "kinds/api",
		"rules/README.md": "rules", "rules/": "rules", "rules/steps.md": "rules/steps",
		"CHANGELOG.md": "changelog", "proposals/README.md": "proposals", "proposals/0001.md": "proposals/0001",
		"migrations/1.0.0.md": "migrations/1.0.0", "migrations/1.0.0": "migrations/1.0.0",
	} {
		if got := PageName(in); got != want {
			t.Errorf("PageName(%q) = %q, want %q", in, got, want)
		}
	}
	_, err := One("nope")
	if err == nil || !strings.Contains(err.Error(), `the spec has no page "nope"; its pages are index, file,`) {
		t.Errorf("an unknown page: %v", err)
	}
}

func TestAllLinksOnlyToItself(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range linkRe.FindAllStringSubmatch(outside(string(all)), -1) {
		if !strings.HasPrefix(l[1], "#") && !external(l[1]) && l[1] != "../../looprail/"+SchemaFile {
			t.Errorf("the whole spec links to %s", l[1])
		}
	}
}

// An interface-typed field takes any value, so its schema has no type, and
// marks a table there as open for strict-mode tools such as tombi.
func TestAnAnyFieldIsOpen(t *testing.T) {
	c := loadSchema(t)
	defs := c.root["$defs"].(map[string]any)
	for _, def := range []string{"input", "state-value"} {
		field := defs[def].(map[string]any)["properties"].(map[string]any)["default"].(map[string]any)
		if field["additionalProperties"] != true {
			t.Errorf("$defs.%s.properties.default: additionalProperties is %v, want true", def, field["additionalProperties"])
		}
		if typ, ok := field["type"]; ok {
			t.Errorf("$defs.%s.properties.default: has the type %v, want none", def, typ)
		}
	}
}

func TestSchemaAgreesWithTheLoader(t *testing.T) {
	c := loadSchema(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("Do it."), 0o644); err != nil {
		t.Fatal(err)
	}
	const (
		top   = "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n"
		shell = "[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
		agent = "[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = { name = \"a\" }\n"
		gate  = "[[step.a]]\nkind = \"agent-gate\"\ndescription = \"Runs a.\"\nagent = { name = \"a\" }\n"
		human = "[[step.a]]\nkind = \"human\"\ndescription = \"Runs a.\"\n"
		run   = "[[step.r]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n"
		sgate = "[[step.a]]\nkind = \"shell-gate\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
		str   = "[inputs.static.s]\ndescription = \"The s.\"\n"
		model = "[[decision-models.t.llm]]\nprovider = \"typesafe\"\nmodel = \"jev-latest\"\n"
		dm    = "[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\ndecision-model = { name = \"t\" }\nstate = \"s\"\n"
		yesNo = "[step.a.questions.q]\ntype = \"yes-no\"\n"
		score = "[step.a.questions.q]\ntype = \"score\"\n"
		pick  = "[step.a.questions.q]\ntype = \"choice\"\ncriteria = { a = \"An a.\" }\n"
		defs  = "[agents.a]\nlifetime = \"step\"\n\n[[agents.a.llm]]\nprovider = \"claude\"\n"
		wtop  = "[metadata]\nspec_version = \"1.2.2\"\nname = \"x\"\n"
		wait  = "[[step.w]]\nkind = \"wait\"\ndescription = \"A file.\"\n"
		ctop  = "[metadata]\nspec_version = \"1.2.3\"\nname = \"x\"\n"
	)
	for _, tt := range []struct {
		name, toml string
		valid      bool
	}{
		{"shell", top + shell, true},
		{"shell with empty other-kind strings", top + shell + "brief = \"\"\naccept = \"\"\nstate = \"\"\nask = \"\"\n", true},
		{"shell with an empty provider", top + shell + "provider = \"\"\n", false},
		{"shell with a decision-model", top + model + shell + "decision-model = { name = \"t\" }\n", false},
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
		{"agent", top + agent + "brief = \"b.md\"\n" + defs, true},
		{"agent failover empty", top + agent + "brief = \"b.md\"\nfailover = \"\"\n" + defs, true},
		{"agent failover agent", top + agent + "brief = \"b.md\"\nfailover = \"agent\"\n" + defs, true},
		{"agent with empty brief", top + agent + "brief = \"\"\n" + defs, false},
		{"agent with no brief", top + agent + defs, false},
		{"agent with a model", top + agent[:len(agent)-3] + ", model = \"\" }\nbrief = \"b.md\"\n" + defs, false},
		{"agent with an empty command", top + "[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = { command = [\"\"] }\nbrief = \"b.md\"\n", false},
		{"agent with a provider", top + "[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = { name = \"a\", provider = \"claude\" }\nbrief = \"b.md\"\n" + defs, false},
		{"agent with no name", top + "[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = {}\nbrief = \"b.md\"\n" + defs, false},
		{"an llm row with an endpoint", top + agent + "brief = \"b.md\"\n" + defs + "endpoint = \"http://h/v1\"\n", false},
		{"an llm row with an auth_env", top + agent + "brief = \"b.md\"\n" + defs + "auth_env = \"KEY\"\n", false},
		{"agent env", top + agent + "brief = \"b.md\"\nenv = { A_1 = \"x\", _B = \"\" }\n" + defs, true},
		{"agent empty env", top + agent + "brief = \"b.md\"\nenv = {}\n" + defs, true},
		{"agent-gate env", top + gate + "brief = \"b.md\"\naccept = \"ok\"\nenv = { A = \"x\" }\n" + defs, true},
		{"env PATH", top + agent + "brief = \"b.md\"\nenv = { PATH = \"/bin\" }\n" + defs, false},
		{"env PWD", top + agent + "brief = \"b.md\"\nenv = { PWD = \"/\" }\n" + defs, false},
		{"env LOOPRAIL_CURRENT_RUN_DIR", top + agent + "brief = \"b.md\"\nenv = { LOOPRAIL_CURRENT_RUN_DIR = \"/tmp\" }\n" + defs, false},
		{"env LOOPRAIL_ANY", top + agent + "brief = \"b.md\"\nenv = { LOOPRAIL_ANY = \"x\" }\n" + defs, false},
		{"env LOOPRAILX", top + agent + "brief = \"b.md\"\nenv = { LOOPRAILX = \"x\" }\n" + defs, true},
		{"env name with a digit first", top + agent + "brief = \"b.md\"\nenv = { 1A = \"x\" }\n" + defs, false},
		{"env name with a dash", top + agent + "brief = \"b.md\"\nenv = { A-B = \"x\" }\n" + defs, false},
		{"env value with a NUL", top + agent + "brief = \"b.md\"\nenv = { A = \"x\\u0000y\" }\n" + defs, false},
		{"env value not a string", top + agent + "brief = \"b.md\"\nenv = { A = 1 }\n" + defs, false},
		{"shell env", top + shell + "env = { A = \"x\" }\n", false},
		{"human env", top + human + "ask = \"Go?\"\nenv = { A = \"x\" }\n", false},
		{"agent-gate", top + gate + "brief = \"b.md\"\naccept = \"ok\"\n" + defs, true},
		{"agent-gate with empty accept", top + gate + "brief = \"b.md\"\naccept = \"\"\n" + defs, false},
		{"agent-gate with empty brief", top + gate + "brief = \"\"\naccept = \"ok\"\n" + defs, false},
		{"decision-model", top + model + dm + yesNo, true},
		{"decision-model with a model", top + "[[decision-models.t.llm]]\nprovider = \"typesafe\"\nmodel = \"jev-1.14.0\"\n" + dm + yesNo, true},
		{"decision-model with its header", top + "[decision-models.t]\n" + model + dm + yesNo, true},
		{"decision-model with no decision-model", top + "[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\nstate = \"s\"\n" + yesNo, false},
		{"decision-model with a provider", top + model + dm + "provider = \"typesafe\"\n" + yesNo, false},
		{"decision-model with an empty provider", top + model + dm + "provider = \"\"\n" + yesNo, false},
		{"decision-model with empty state", top + model + "[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\ndecision-model = { name = \"t\" }\nstate = \"\"\n" + yesNo, false},
		{"decision-model naming a provider", top + model + "[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\ndecision-model = { name = \"t\", provider = \"typesafe\" }\nstate = \"s\"\n" + yesNo, false},
		{"decision-model with no name", top + model + "[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\ndecision-model = {}\nstate = \"s\"\n" + yesNo, false},
		{"decision model with no rows", top + "[decision-models.t]\n" + dm + yesNo, false},
		{"decision model with a lifetime", top + "[decision-models.t]\nlifetime = \"run\"\n" + model + dm + yesNo, false},
		{"decision model row with no provider", top + "[[decision-models.t.llm]]\nmodel = \"m\"\n" + dm + yesNo, false},
		{"decision model row with a bad provider", top + "[[decision-models.t.llm]]\nprovider = \"gpt\"\n" + dm + yesNo, false},
		{"decision model row with a command", top + model + "command = [\"a\"]\n" + dm + yesNo, false},
		{"score with two levels", top + model + dm + score + "levels = [\"a\", \"b\"]\n", true},
		{"score with ten levels", top + model + dm + score + "levels = [\"0\", \"1\", \"2\", \"3\", \"4\", \"5\", \"6\", \"7\", \"8\", \"9\"]\n", true},
		{"score with probabilities", top + model + dm + score + "levels = [\"a\", \"b\"]\nprobabilities = true\n", true},
		{"score with no levels", top + model + dm + score, false},
		{"score with one level", top + model + dm + score + "levels = [\"a\"]\n", false},
		{"score with eleven levels", top + model + dm + score + "levels = [\"0\", \"1\", \"2\", \"3\", \"4\", \"5\", \"6\", \"7\", \"8\", \"9\", \"10\"]\n", false},
		{"choice with probabilities", top + model + dm + pick + "probabilities = false\n", true},
		{"choice with levels", top + model + dm + pick + "levels = [\"a\", \"b\"]\n", false},
		{"yes-no with levels", top + model + dm + yesNo + "levels = [\"a\", \"b\"]\n", false},
		{"yes-no with probabilities", top + model + dm + yesNo + "probabilities = true\n", false},
		{"yes-no with probabilities false", top + model + dm + yesNo + "probabilities = false\n", false},
		{"human", top + human + "ask = \"Go?\"\n", true},
		{"human with empty ask", top + human + "ask = \"\"\n", false},
		{"human with empty brief", top + human + "ask = \"Go?\"\nbrief = \"\"\n", true},
		{"looprail", top + run, true},
		{"looprail with an override", top + run + "[[step.r.override]]\nmatch = { hard = true }\nagent = { name = \"a\" }\n" + defs, true},
		{"looprail with empty looprail", top + "[[step.r]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"\"\n", false},
		{"looprail with no looprail", top + "[[step.r]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\n", false},
		{"looprail with when", top + run + "when = \"{{ inputs.x }}\"\n", false},
		{"looprail with on_fail", top + run + "on_fail = \"r\"\n", false},
		{"looprail with failover human", top + run + "failover = \"human\"\n", false},
		{"looprail with run", top + run + "run = [\"true\"]\n", false},
		{"looprail with outputs", top + run + "[step.r.outputs]\no = { description = \"An o.\", schema = { type = \"string\" } }\n", false},
		{"looprail with for_each and needs", top + shell + "[step.a.outputs]\nl = { description = \"The l.\", schema = { type = \"array\" } }\n" + run + "needs = [\"a\"]\nfor_each = \"{{ steps.a.outputs.l }}\"\n", true},
		{"shell with an override", top + shell + "[[step.a.override]]\nmatch = { hard = true }\nagent = { command = [\"a\"] }\n", false},
		{"shell with looprail", top + shell + "looprail = \"c.toml\"\n", false},
		{"a top-level run", "run = \"c.toml\"\n" + top + shell, false},
		{"empty step name", top + "[[step.\"\"]]\nkind = \"shell\"\nrun = [\"true\"]\n", false},
		{"blank name", "[metadata]\nspec_version = \"1.0.0\"\nname = \" \"\n" + shell, false},
		{"no spec_version", "[metadata]\nname = \"x\"\n" + shell, false},
		{"a name at the top level", "name = \"x\"\n" + shell, false},
		{"a name at the top level and in [metadata]", "name = \"x\"\n" + top + shell, false},
		{"no steps", top, false},
		{"step = {}", "step = {}\n" + top, false},
		{"max_loops 2.0", top + shell + "on_fail = \"a\"\nmax_loops = 2.0\n", true},
		{"max_loops 2.5", top + shell + "on_fail = \"a\"\nmax_loops = 2.5\n", false},
		{"accept_exit [1.0]", top + sgate + "accept_exit = [0, 1.0]\n", true},
		{"accept_exit [1.5]", top + sgate + "accept_exit = [0, 1.5]\n", false},
		{"max_parallel 2.0", top + shell + "[limits.shell]\nmax_parallel = 2.0\n", true},
		{"max_parallel 2.5", top + shell + "[limits.shell]\nmax_parallel = 2.5\n", false},
		{"minLength 1.0", top + str + "schema = { type = \"string\", minLength = 1.0, maxLength = 3.0 }\n" + shell, true},
		{"minLength 1.5", top + str + "schema = { type = \"string\", minLength = 1.5 }\n" + shell, false},
		{"maxLength 2.5", top + str + "schema = { type = \"string\", maxLength = 2.5 }\n" + shell, false},
		{"output max_length 2.0", top + shell + "[step.a.outputs.o]\ndescription = \"The o.\"\nschema = { type = \"string\", maxLength = 2.0 }\n", true},
		{"output max_length 2.5", top + shell + "[step.a.outputs.o]\ndescription = \"The o.\"\nschema = { type = \"string\", maxLength = 2.5 }\n", false},
		{"int input bounds and default 2.0", top + "[inputs.static.i]\ndescription = \"The i.\"\nschema = { type = \"integer\", minimum = 1.0, maximum = 3.0 }\ndefault = 2.0\n" + shell, true},
		{"wait on a path", wtop + wait + "until = { file = \"done\" }\n", true},
		{"wait on a table", wtop + wait + "until = { file = { path = \"done\", delete_file = [\"on_retry\", \"on_success\"] } }\n", true},
		{"wait on a blank path", wtop + wait + "until = { file = \" \" }\n", false},
		{"wait on a table with no path", wtop + wait + "until = { file = { delete_file = [] } }\n", false},
		{"wait removing twice", wtop + wait + "until = { file = { path = \"done\", delete_file = [\"on_retry\", \"on_retry\"] } }\n", false},
		{"wait on a number", wtop + wait + "until = { file = 1 }\n", false},
		{"wait with no until", wtop + wait, false},
		{"wait on commands", ctop + wait + "until = { command = [\"sh ci-wait.sh\", \"true\"] }\n", true},
		{"wait on no command", ctop + wait + "until = { command = [] }\n", false},
		{"wait on a command alone", ctop + wait + "until = { command = \"sh ci-wait.sh\" }\n", false},
		{"wait on a blank command", ctop + wait + "until = { command = [\" \"] }\n", false},
		{"wait on a command and a file", ctop + wait + "until = { command = [\"true\"], file = \"done\" }\n", false},
		{"wait with retries", wtop + wait + "until = { file = \"done\" }\ntimeout = \"1h\"\nretries = 2\nretry_delay = \"1m\"\n", true},
		{"wait with an idle_limit", wtop + wait + "until = { file = \"done\" }\nidle_limit = \"1h\"\n", false},
		{"wait with run", wtop + wait + "until = { file = \"done\" }\nrun = [\"true\"]\n", false},
		{"shell with until", wtop + shell + "until = { file = \"done\" }\n", false},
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
		for _, src := range []spec.Source{{Dir: dir}, {Dir: dir, JSON: true}} {
			text := []byte(tt.toml)
			if src.JSON {
				text = data
			}
			_, err := spec.Parse(text, src)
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
	for _, file := range []string{"../../spec/rules.go", "../../spec/tmpl/rules.go"} {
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

func TestFieldTablesMarkADeprecatedField(t *testing.T) {
	table := spec.DeprecatedTable
	t.Cleanup(func() { spec.DeprecatedTable = table })
	spec.DeprecatedTable = map[string]spec.Deprecated{
		"step.when":    {Version: "0.1.0", LRP: 1, Use: "`needs`"},
		"step.timeout": {Version: "0.1.0", LRP: 1, Use: "an ACP harness, which takes no endpoint, or a [harnesses.<name>] table"},
	}
	m, err := newModel()
	if err != nil {
		t.Fatal(err)
	}
	pages, err := m.pages(templates, examples, embeddedLRPs(t))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(pages, func(p Page) bool { return p.Path == "steps.md" })
	if i < 0 {
		t.Fatal("no steps.md page")
	}
	want := "| `when` | string |  | [0.1.0](proposals/0019.md) | **Deprecated** since 0.1.0 by [LRP-0001](proposals/0001.md), and removed in the next major. Instead, use `needs`. Not for "
	if !bytes.Contains(pages[i].Text, []byte(want)) {
		t.Errorf("steps.md has no row %q", want)
	}
	wantUse := "Instead, use an ACP harness, which takes no endpoint, or a [harnesses.\\<name>] table."
	if !bytes.Contains(pages[i].Text, []byte(wantUse)) {
		t.Errorf("steps.md has no %q: the wrapper reads badly or <name> is not escaped", wantUse)
	}
	if n := bytes.Count(pages[i].Text, []byte("**Deprecated**")); n != 2 {
		t.Errorf("steps.md marks %d fields deprecated, want 2", n)
	}
}
