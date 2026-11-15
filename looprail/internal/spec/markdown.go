package spec

import (
	"bytes"
	_ "embed"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/SkyG-Org/LoopRail/looprail/internal/kinds"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
	"github.com/SkyG-Org/LoopRail/looprail/internal/rules"
)

//go:embed spec.md.tmpl
var specTemplate string

func Markdown() ([]byte, error) {
	m, err := newModel()
	if err != nil {
		return nil, err
	}
	return m.markdown(specTemplate, examples)
}

type page struct {
	m        *model
	examples []example
	errs     map[string]string
	byRule   map[string][]example
	tables   map[string]int
	sections map[string]int
}

func (m *model) markdown(text string, exs []example) ([]byte, error) {
	if err := described("kind", looprail.Kinds, kindDescs); err != nil {
		return nil, err
	}
	if err := described("type", looprail.OutputTypes, typeDescs); err != nil {
		return nil, err
	}
	if err := described("provider", looprail.Providers, providerDescs); err != nil {
		return nil, err
	}
	for _, t := range looprail.OutputTypes {
		if _, ok := typeFields[t]; !ok {
			return nil, fmt.Errorf("spec: the type %s has no entry in typeFields in fields.go", t)
		}
	}
	errs, err := checkExamples(exs)
	if err != nil {
		return nil, err
	}
	byRule, err := ruleExamples(exs)
	if err != nil {
		return nil, err
	}
	p := &page{m: m, examples: exs, errs: errs, byRule: byRule, tables: map[string]int{}, sections: map[string]int{}}
	t, err := template.New("SPEC.md").Delims("{%", "%}").Option("missingkey=error").Funcs(template.FuncMap{
		"table":     p.table,
		"examples":  p.section,
		"kinds":     p.kinds,
		"types":     p.types,
		"list":      func(items []string) string { return codeList(items, "and") },
		"orList":    func(items []string) string { return codeList(items, "or") },
		"providers": providerList,
		"rules":     p.rules,
	}).Parse(text)
	if err != nil {
		return nil, fmt.Errorf("spec: spec.md.tmpl: %w", err)
	}
	var b bytes.Buffer
	data := map[string]any{
		"Generator":   Generator,
		"SystemError": systemError,
		"JSONError":   jsonError,
		"Kinds":       looprail.Kinds,
		"Providers":   looprail.Providers,
		"Statuses":    looprail.Statuses,
		"InputTypes":  looprail.InputTypes,
		"OutputTypes": looprail.OutputTypes,
		"Questions":   looprail.QuestionTypes,
		"OutputsEnv":  kinds.OutputsEnv,
		"RunDirEnv":   kinds.RunDirEnv,
		"Common":      p.commonFields(),
		"Denied":      looprail.KindDenies[looprail.KindLooprail],
	}
	if err := t.Execute(&b, data); err != nil {
		return nil, fmt.Errorf("spec: spec.md.tmpl: %w", err)
	}
	if err := p.complete(); err != nil {
		return nil, err
	}
	out := b.Bytes()
	if err := checkLinks(out); err != nil {
		return nil, err
	}
	return out, nil
}

func described(what string, list []string, descs map[string]string) error {
	for _, k := range list {
		if descs[k] == "" {
			return fmt.Errorf("spec: the %s %s has no description; add it to %sDescs in fields.go", what, k, what)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(descs)) {
		if !slices.Contains(list, k) {
			return fmt.Errorf("spec: fields.go describes the %s %s, which the code does not list; remove it", what, k)
		}
	}
	return nil
}

func (p *page) complete() error {
	for _, t := range p.m.order {
		if n := p.tables[t.Name]; n != 1 {
			return fmt.Errorf("spec: spec.md.tmpl shows the table %s %d times; show it once, with {{ table %q }}", show(t.Name), n, t.Name)
		}
	}
	for _, e := range p.examples {
		if e.Section == ruleSection && p.sections[e.Section] != 1 {
			return fmt.Errorf("spec: the example %s shows only its rule, and spec.md.tmpl shows the rules %d times; show them once, with {{ rules }}", e.Name, p.sections[e.Section])
		}
		if p.sections[e.Section] != 1 {
			return fmt.Errorf("spec: the example %s is in the section %q, which spec.md.tmpl shows %d times; show it once, with {{ examples %q }}", e.Name, e.Section, p.sections[e.Section], e.Section)
		}
	}
	return nil
}

func cell(s string) string {
	return strings.ReplaceAll(s, "|", `\|`)
}

func (p *page) table(name string) (string, error) {
	t := p.m.byName[name]
	if t == nil {
		return "", fmt.Errorf("no table is named %q", name)
	}
	p.tables[name]++
	var b strings.Builder
	fmt.Fprintf(&b, "### %s fields\n\n", t.Title)
	var intro []string
	if t.Where != "" {
		intro = append(intro, "Written as "+t.Where+".")
	}
	if d := p.m.tables[name].Desc; d != "" {
		intro = append(intro, d)
	}
	if len(intro) > 0 {
		b.WriteString(strings.Join(intro, " ") + "\n\n")
	}
	b.WriteString("| Field | Type | Required | Description |\n|---|---|---|---|\n")
	for _, r := range t.Rows {
		req, typ, desc := "", r.Type, r.Desc
		if r.Required {
			req = "yes"
		}
		if name == "step" {
			desc = kindNote(r.Key) + desc
		}
		if r.Not != "" {
			req, typ = "not allowed", "-"
			desc += fmt.Sprintf(" Setting it fails with `%s`.", r.Not)
		}
		if len(r.Rules) > 0 {
			desc += " " + strings.Join(r.Rules, " ")
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", r.Key, cell(typ), req, cell(desc))
	}
	return b.String(), nil
}

func (p *page) section(name string) (string, error) {
	p.sections[name]++
	var b strings.Builder
	n := 0
	for _, e := range p.examples {
		if e.Section != name {
			continue
		}
		n++
		if e.Title == "" {
			return "", fmt.Errorf("the example %s has no Title", e.Name)
		}
		fmt.Fprintf(&b, "<a id=\"%s\"></a>**%s** (`%s`)", exampleAnchor(e.Name), e.Title, e.Name)
		if e.Valid() {
			b.WriteString(" Loads.\n\n")
		} else {
			fmt.Fprintf(&b, " Fails to load, breaking [`%s`](#%s):\n\n", e.Rule, e.Rule)
		}
		p.body(&b, e)
	}
	if n == 0 {
		return "", fmt.Errorf("no example is in the section %q", name)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func exampleAnchor(name string) string { return "example-" + name }

func (p *page) body(b *strings.Builder, e example) {
	lang := "toml"
	if e.JSON {
		lang = "json"
	}
	fmt.Fprintf(b, "```%s\n%s```\n\n", lang, strings.TrimPrefix(e.TOML, "\n"))
	for _, f := range slices.Sorted(maps.Keys(e.Files)) {
		fmt.Fprintf(b, "`%s`:\n\n```%s\n%s```\n\n", f, fileLang(f), e.Files[f])
	}
	if !e.Valid() {
		fmt.Fprintf(b, "```\n%s\n```\n\n", p.errs[e.Name])
	}
}

// ruleSection holds the examples that only show a rule. The list of rules
// shows them, each under its rule.
const ruleSection = ""

func groupAnchor(g rules.Group) string { return slug("Rules for " + g.Title) }

func byGroup() [][]*rules.Rule {
	out := make([][]*rules.Rule, len(rules.Groups))
	for _, r := range rules.All() {
		i := slices.Index(rules.Groups, r.Group)
		out[i] = append(out[i], r)
	}
	return out
}

// rules shows an index of every rule, then the rules group by group with
// the examples that break them: those of ruleSection in full, and for the
// others a link and the error.
func (p *page) rules() (string, error) {
	p.sections[ruleSection]++
	groups := byGroup()
	var b strings.Builder
	b.WriteString("| Rule | Group | What breaks it | The schema rejects it |\n|---|---|---|---|\n")
	for i, g := range rules.Groups {
		if len(groups[i]) == 0 {
			return "", fmt.Errorf("no rule is in the group %s; give it a rule or remove it from rules.Groups", g.ID)
		}
		for _, r := range groups[i] {
			fmt.Fprintf(&b, "| [`%s`](#%s) | [%s](#%s) | %s | %s |\n", r.ID, r.ID, g.Title, groupAnchor(g), cell(r.Desc), p.schemaColumn(r.ID))
		}
	}
	fmt.Fprintf(&b, "\n<a id=\"%s\"></a>Most examples below add to this file, which loads:\n\n```toml\n%s```\n\n", baseAnchor, tight(exBase, ""))
	for i, g := range rules.Groups {
		fmt.Fprintf(&b, "### Rules for %s\n\n", g.Title)
		for _, r := range groups[i] {
			para := fmt.Sprintf("<a id=\"%s\"></a>**`%s`**: %s", r.ID, r.ID, r.Desc)
			if why, ok := noExample[r.ID]; ok {
				para += " No example: " + why + "."
			}
			for _, e := range p.byRule[r.ID] {
				text, blocks := p.ruleExample(e)
				para = strings.TrimSpace(para + " " + text)
				if blocks != "" {
					b.WriteString(para + "\n\n" + blocks)
					para = ""
				}
			}
			if para != "" {
				b.WriteString(para + "\n\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

const baseAnchor = "base-file"

var lineRe = regexp.MustCompile(`\bline \d+`)

// tight drops blank lines, unless msg counts lines or a string may span
// them.
func tight(toml, msg string) string {
	toml = strings.TrimPrefix(toml, "\n")
	if lineRe.MatchString(msg) || strings.Contains(toml, `"""`) || strings.Contains(toml, "'''") {
		return toml
	}
	return strings.ReplaceAll(toml, "\n\n", "\n")
}

// ruleExample shows an example more tightly than a section does: a
// sentence, with a one-line error in it, and the blocks that follow. An
// example that builds on the base file shows only what it adds.
func (p *page) ruleExample(e example) (string, string) {
	msg := p.errs[e.Name]
	inline := !strings.Contains(msg, "\n") && !strings.Contains(msg, "`")
	fails := ":"
	if inline {
		fails = " `" + msg + "`."
	}
	errBlock := ""
	if !inline {
		errBlock = "```\n" + msg + "\n```\n\n"
	}
	switch {
	case e.Section != ruleSection:
		return fmt.Sprintf("The example [`%s`](#%s) fails with%s", e.Name, exampleAnchor(e.Name), fails), errBlock
	case e.Missing != "":
		return fmt.Sprintf("Loading `%s`, which does not exist, fails with%s", e.Missing, fails), errBlock
	}
	lang, text, what := "toml", e.TOML, "This file"
	if e.JSON {
		lang = "json"
	}
	if rest, ok := strings.CutPrefix(e.TOML, exBase); ok && rest != "" {
		text, what = rest, "Adding this to the end of the [base file](#"+baseAnchor+")"
	}
	var blocks strings.Builder
	fmt.Fprintf(&blocks, "```%s\n%s```\n\n", lang, tight(text, msg))
	for _, f := range slices.Sorted(maps.Keys(e.Files)) {
		fmt.Fprintf(&blocks, "`%s`:\n\n```%s\n%s```\n\n", f, fileLang(f), e.Files[f])
	}
	if len(e.Files) > 0 {
		what += ", with the files below"
	}
	if inline {
		if len(e.Files) > 0 {
			what += ","
		}
		return what + " fails with `" + msg + "`:", blocks.String()
	}
	return what + ":", blocks.String() + "It fails with:\n\n" + errBlock
}

// schemaColumn says whether the schema rejects every example of the rule,
// as TestExamplesMatchTheSchema checks.
func (p *page) schemaColumn(id string) string {
	exs := p.byRule[id]
	switch {
	case len(exs) == 0:
		return "not known: no example"
	case slices.ContainsFunc(exs, func(e example) bool { return e.Missing != "" }):
		return "no: there is no file"
	case slices.ContainsFunc(exs, func(e example) bool { return !e.SchemaRejects }):
		return "no"
	}
	return "yes"
}

func (p *page) kinds() string {
	var b strings.Builder
	b.WriteString("| Kind | Fields it needs | Its optional fields | May declare outputs | Fails over to an agent | What it does |\n|---|---|---|---|---|---|\n")
	for _, k := range looprail.Kinds {
		fields := looprail.KindFields[k]
		optional := codeList(looprail.KindOptional[k], "and")
		if optional == "" {
			optional = "none"
		}
		outs, agent := "no", "no"
		if looprail.HasOutputs(k) {
			outs = "yes"
		}
		if slices.Contains(fields, "agent") {
			agent = "yes"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", k, codeList(fields, "and"), optional, outs, agent, cell(kindDescs[k]))
	}
	return b.String()
}

func (p *page) types() string {
	var b strings.Builder
	b.WriteString("| Type | Input | Output or item field | Fields besides `type` | Holds |\n|---|---|---|---|---|\n")
	for _, t := range looprail.OutputTypes {
		in := "no"
		if slices.Contains(looprail.InputTypes, t) {
			in = "yes"
		}
		extra := codeList(typeFields[t], "and")
		if extra == "" {
			extra = "none"
		}
		fmt.Fprintf(&b, "| `%s` | %s | yes | %s | %s |\n", t, in, extra, cell(typeDescs[t]))
	}
	return b.String()
}

var (
	headingRe = regexp.MustCompile(`(?m)^#+ (.+)$`)
	idRe      = regexp.MustCompile(`<a id="([^"]+)"></a>`)
	linkRe    = regexp.MustCompile(`\]\(#([^)]+)\)`)
)

func slug(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(heading) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		}
	}
	return b.String()
}

func checkLinks(md []byte) error {
	var outside bytes.Buffer
	for i, part := range strings.Split(string(md), "```") {
		if i%2 == 0 {
			outside.WriteString(part)
		}
	}
	anchors := map[string]bool{}
	var ids []string
	for _, h := range headingRe.FindAllStringSubmatch(outside.String(), -1) {
		ids = append(ids, slug(h[1]))
	}
	for _, a := range idRe.FindAllStringSubmatch(outside.String(), -1) {
		ids = append(ids, a[1])
	}
	for _, s := range ids {
		if anchors[s] {
			return fmt.Errorf("spec: two headings or anchors have the id #%s", s)
		}
		anchors[s] = true
	}
	for _, l := range linkRe.FindAllStringSubmatch(outside.String(), -1) {
		if !anchors[l[1]] {
			return fmt.Errorf("spec: the link #%s goes to no heading", l[1])
		}
	}
	return nil
}

func (p *page) commonFields() []string {
	own := kindOwnFields()
	var out []string
	for _, r := range p.m.byName["step"].Rows {
		if r.Key != "kind" && r.Key != "description" && r.Key != "outputs" && !slices.Contains(own, r.Key) {
			out = append(out, r.Key)
		}
	}
	return out
}

func kindNote(key string) string {
	var ks []string
	for _, k := range looprail.Kinds {
		if slices.Contains(looprail.KindFields[k], key) || slices.Contains(looprail.KindOptional[k], key) || key == "outputs" && looprail.HasOutputs(k) {
			ks = append(ks, "`"+k+"`")
		}
	}
	if len(ks) > 0 {
		return "Only for " + strings.Join(ks, ", ") + ". "
	}
	var not []string
	for _, k := range looprail.Kinds {
		if slices.Contains(looprail.KindDenies[k], key) {
			not = append(not, "`"+k+"`")
		}
	}
	if len(not) > 0 {
		return "Not for " + strings.Join(not, ", ") + ". "
	}
	return ""
}

func providerList() string {
	lines := make([]string, len(looprail.Providers))
	for i, p := range looprail.Providers {
		lines[i] = "- `" + p + "`: " + providerDescs[p]
	}
	return strings.Join(lines, "\n")
}

func fileLang(name string) string {
	if strings.HasSuffix(name, ".toml") {
		return "toml"
	}
	return "markdown"
}
