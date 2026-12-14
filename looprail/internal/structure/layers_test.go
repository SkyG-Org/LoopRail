package structure

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// layersFile is the TOML file of the layer rules, and layersPath its path
// from the module's folder, as a failure names it.
const (
	layersFile = "layers.toml"
	layersPath = "internal/structure/" + layersFile
)

// layerModule is the module's import path, which an import of one of its
// packages starts with.
const layerModule = "github.com/SkyG-Org/Looprail/looprail/"

// layerFindings are the findings of the structure review that a debt may
// name in place of an issue: ST-01 is the rest of the run-to-front-end
// edges, which no issue owns.
var layerFindings = []string{"ST-01"}

// layerRule is a [[rule]] of layers.toml: the packages it holds, what they
// may not import, what is allowed inside that, why, and the edges it lets
// pass.
type layerRule struct {
	Name   string        `toml:"name"`
	From   []string      `toml:"from"`
	Deny   []string      `toml:"deny"`
	Allow  []string      `toml:"allow"`
	Why    string        `toml:"why"`
	Exempt []layerExempt `toml:"exempt"`
}

// layerExempt is one edge a rule lets pass, from one package to another,
// and why.
type layerExempt struct {
	From string `toml:"from"`
	To   string `toml:"to"`
	Debt string `toml:"debt"`
	Keep string `toml:"keep"`
}

// edge is the exemption as a failure names it.
func (e layerExempt) edge() string { return e.From + " -> " + e.To }

// layerMatches says whether the pattern names pkg: a pattern ending in
// /... names that package and every package below it, by path segment, and
// any other names only itself.
func layerMatches(pattern, pkg string) bool {
	if base, ok := strings.CutSuffix(pattern, "/..."); ok {
		return pkg == base || strings.HasPrefix(pkg, base+"/")
	}
	return pkg == pattern
}

// layerAny says whether one of patterns names pkg.
func layerAny(patterns []string, pkg string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return layerMatches(p, pkg) })
}

// layerImports is each package of files, by its folder from the module's
// folder, and the packages of the module its files import directly, the
// same way and sorted.
func layerImports(files []goFile) (map[string][]string, error) {
	out := map[string][]string{}
	for _, f := range files {
		if _, ok := out[f.pkg]; !ok {
			out[f.pkg] = nil
		}
		for _, imp := range f.ast.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return nil, err
			}
			pkg, ok := strings.CutPrefix(path, layerModule)
			if ok && !slices.Contains(out[f.pkg], pkg) {
				out[f.pkg] = append(out[f.pkg], pkg)
			}
		}
	}
	for _, imps := range out {
		slices.Sort(imps)
	}
	return out, nil
}

// layerTree is the imports of the module's packages, read once for every
// test that needs them.
var layerTree = sync.OnceValues(func() (map[string][]string, error) {
	files, err := goFiles(moduleDir)
	if err != nil {
		return nil, err
	}
	return layerImports(files)
})

// layerTable is the rules of layers.toml.
func layerTable(t *testing.T) []layerRule {
	t.Helper()
	var rules []layerRule
	if err := readTable(layersFile, "rule", &rules); err != nil {
		t.Fatal(err)
	}
	return rules
}

// layerProblems is each way the imports break the rules: a rule with no
// why, an exemption without exactly one of debt and keep or whose debt
// names no issue, an import a rule denies that no exemption covers, and an
// exemption for an edge the rule does not deny.
func layerProblems(rules []layerRule, imports map[string][]string) []string {
	var out []string
	held := slices.Sorted(maps.Keys(imports))
	for _, r := range rules {
		if r.Why == "" {
			out = append(out, fmt.Sprintf("%s: the rule %s has no why; say why it holds.", layersPath, r.Name))
		}
		for _, e := range r.Exempt {
			if problem := entryProblem(e.Debt, e.Keep, layerFindings...); problem != "" {
				out = append(out, fmt.Sprintf("%s: the exemption %s of the rule %s %s.", layersPath, e.edge(), r.Name, problem))
			}
		}
		used := make([]bool, len(r.Exempt))
		for _, pkg := range held {
			if !layerAny(r.From, pkg) {
				continue
			}
			for _, imp := range imports[pkg] {
				if !layerAny(r.Deny, imp) || layerAny(r.Allow, imp) {
					continue
				}
				i := slices.IndexFunc(r.Exempt, func(e layerExempt) bool { return e.From == pkg && e.To == imp })
				if i >= 0 {
					used[i] = true
					continue
				}
				out = append(out, fmt.Sprintf("%s imports %s, which the rule %s denies: %s.\n"+
					"  Drop the import, or add { from = %s, to = %s, keep = \"<reason>\" } to the rule's exempt in %s.",
					pkg, imp, r.Name, r.Why, quote(pkg), quote(imp), layersPath))
			}
		}
		for i, e := range r.Exempt {
			if used[i] {
				continue
			}
			lacks := "which the tree does not have"
			if slices.Contains(imports[e.From], e.To) {
				lacks = "which the rule does not deny"
			}
			out = append(out, fmt.Sprintf("%s: the rule %s exempts %s, %s. Delete the exemption.", layersPath, r.Name, e.edge(), lacks))
		}
	}
	return out
}

// No package a rule of layers.toml holds imports what the rule denies,
// unless an exemption covers the edge, and every exemption covers one.
func TestLayerRulesHold(t *testing.T) {
	imports, err := layerTree()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range layerProblems(layerTable(t), imports) {
		t.Error(p)
	}
}

// layerWhy is the why of the invented rule of the tests.
const layerWhy = "a front end attaches to the runner"

// layerInvented is a rule like the table's, with the exemptions given.
func layerInvented(exempt ...layerExempt) layerRule {
	return layerRule{
		Name:   "run-imports-no-front-end",
		From:   []string{"internal/run/...", "internal/spec/..."},
		Deny:   []string{"internal/front/..."},
		Why:    layerWhy,
		Exempt: exempt,
	}
}

// layerCheck is the problems of rules against imports, compared with want.
func layerCheck(t *testing.T, rules []layerRule, imports map[string][]string, want ...string) {
	t.Helper()
	if got := layerProblems(rules, imports); !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLayerAnImportOfAFrontEndByRunFlowIsNamed(t *testing.T) {
	found, err := layerTree()
	if err != nil {
		t.Fatal(err)
	}
	imports := maps.Clone(found)
	imports["internal/run/flow"] = append(slices.Clone(found["internal/run/flow"]), "internal/front/tui")
	layerCheck(t, layerTable(t), imports,
		"internal/run/flow imports internal/front/tui, which the rule run-and-spec-import-no-front-end denies: "+
			"a front end attaches to the runner, never the other way round; the --std protocol lives in internal/protocol/events.\n"+
			`  Drop the import, or add { from = "internal/run/flow", to = "internal/front/tui", keep = "<reason>" } to the rule's exempt in internal/structure/layers.toml.`)
}

func TestLayerRemovingANeededExemptionFails(t *testing.T) {
	imports, err := layerTree()
	if err != nil {
		t.Fatal(err)
	}
	rules := layerTable(t)
	rules[0].Exempt = slices.DeleteFunc(slices.Clone(rules[0].Exempt), func(e layerExempt) bool {
		return e.From == "internal/run/supervisor" && e.To == "internal/front/attach"
	})
	layerCheck(t, rules, imports,
		"internal/run/supervisor imports internal/front/attach, which the rule run-and-spec-import-no-front-end denies: "+
			"a front end attaches to the runner, never the other way round; the --std protocol lives in internal/protocol/events.\n"+
			`  Drop the import, or add { from = "internal/run/supervisor", to = "internal/front/attach", keep = "<reason>" } to the rule's exempt in internal/structure/layers.toml.`)
}

func TestLayerAStaleExemptionFails(t *testing.T) {
	layerCheck(t,
		[]layerRule{layerInvented(
			layerExempt{From: "internal/run/flow", To: "internal/front/attach", Debt: "ST-01"},
			layerExempt{From: "internal/run/flow", To: "internal/front/tui", Keep: "a reason"},
			layerExempt{From: "internal/runner", To: "internal/front/std", Keep: "a reason"},
		)},
		map[string][]string{
			"internal/run/flow": {"internal/front/tui"},
			"internal/runner":   {"internal/front/std"},
		},
		"internal/structure/layers.toml: the rule run-imports-no-front-end exempts internal/run/flow -> internal/front/attach, which the tree does not have. Delete the exemption.",
		"internal/structure/layers.toml: the rule run-imports-no-front-end exempts internal/runner -> internal/front/std, which the rule does not deny. Delete the exemption.")
}

func TestLayerAnExemptionNeedsOneOfDebtAndKeep(t *testing.T) {
	imports := map[string][]string{"internal/run/flow": {"internal/front/tui"}}
	for _, c := range []struct {
		exempt layerExempt
		want   string
	}{
		{layerExempt{Debt: "#1561"}, ""},
		{layerExempt{Debt: "ST-01"}, ""},
		{layerExempt{Keep: "a reason"}, ""},
		{layerExempt{Debt: "ST-03"}, `has debt = "ST-03", which names no issue as #<number>`},
		{layerExempt{Debt: "1561"}, `has debt = "1561", which names no issue as #<number>`},
		{layerExempt{Debt: "#1561", Keep: "a reason"}, "has both debt and keep; give it one of them"},
		{layerExempt{}, `has neither debt nor keep; give it debt = "#<issue>", the open issue whose fix removes it, or keep = "<reason>"`},
	} {
		c.exempt.From, c.exempt.To = "internal/run/flow", "internal/front/tui"
		var want []string
		if c.want != "" {
			want = []string{"internal/structure/layers.toml: the exemption internal/run/flow -> internal/front/tui of the rule run-imports-no-front-end " + c.want + "."}
		}
		layerCheck(t, []layerRule{layerInvented(c.exempt)}, imports, want...)
	}
}

func TestLayerARuleWithNoWhyFails(t *testing.T) {
	rule := layerInvented()
	rule.Why = ""
	layerCheck(t, []layerRule{rule}, nil,
		"internal/structure/layers.toml: the rule run-imports-no-front-end has no why; say why it holds.")
}

func TestLayerAPatternMatchesByPathSegment(t *testing.T) {
	for _, c := range []struct {
		pattern, pkg string
		want         bool
	}{
		{"internal/run/...", "internal/run", true},
		{"internal/run/...", "internal/run/flow", true},
		{"internal/run/...", "internal/run/operator/oprun", true},
		{"internal/run/...", "internal/runner", false},
		{"internal/run", "internal/run", true},
		{"internal/run", "internal/run/flow", false},
	} {
		if got := layerMatches(c.pattern, c.pkg); got != c.want {
			t.Errorf("%s matches %s: %v, want %v", c.pattern, c.pkg, got, c.want)
		}
	}
}

func TestLayerTheRunnerIsNotHeldAndAnAllowedImportPasses(t *testing.T) {
	rule := layerInvented()
	rule.Allow = []string{"internal/front/model"}
	layerCheck(t, []layerRule{rule}, map[string][]string{
		"internal/runner":                {"internal/front/std"},
		"internal/run/operator/optools":  {"internal/front/model", "internal/run/rundir"},
		"internal/protocol/events":       {"internal/spec"},
		"internal/spec/schema":           nil,
		"internal/front/mcpserver":       {"internal/run/supervisor"},
		"internal/run/operator/notfront": {"internal/frontier"},
	})
}

func TestLayerAKeyNoRuleReadsFails(t *testing.T) {
	dir := writeTree(t, map[string]string{"l.toml": "[[rule]]\nname = \"r\"\nexempt = [{ from = \"a\", to = \"b\", kep = \"typo\" }]\n"})
	var rules []layerRule
	err := readTable(filepath.Join(dir, "l.toml"), "rule", &rules)
	if err == nil || err.Error() != "l.toml has keys no gate reads: rule.exempt.kep" {
		t.Errorf("error %v, want the misspelt key named", err)
	}
}
