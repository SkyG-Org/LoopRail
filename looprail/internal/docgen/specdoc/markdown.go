package specdoc

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

type renderer struct {
	m        *model
	examples []example
	errs     map[string]string
	byRule   map[string][]example
	lrps     map[int]lrp.Proposal
	tables   map[string]int
	sections map[string]int
	funcs    template.FuncMap
	data     map[string]any
	// list is every page but the index, which lists them.
	list []Page
}

func (m *model) renderer(exs []example, set lrp.Set) (*renderer, error) {
	if err := described("kind", spec.Kinds, kindDescs); err != nil {
		return nil, err
	}
	if err := described("provider", spec.Providers, providerDescs); err != nil {
		return nil, err
	}
	var groups []string
	for _, g := range rules.Groups {
		groups = append(groups, g.ID)
	}
	if err := described("rule group", groups, groupDescs); err != nil {
		return nil, err
	}
	errs, err := checkExamples(exs)
	if err != nil {
		return nil, err
	}
	byRule, err := ruleExamples(exs)
	if err != nil {
		return nil, err
	}
	r := &renderer{m: m, examples: exs, errs: errs, byRule: byRule, lrps: map[int]lrp.Proposal{}, tables: map[string]int{}, sections: map[string]int{}}
	for _, p := range set.Proposals() {
		r.lrps[p.Number] = p
	}
	r.funcs = template.FuncMap{
		"table":      r.table,
		"examples":   r.section,
		"kinds":      r.kinds,
		"list":       func(items []string) string { return codeList(items, "and") },
		"orList":     func(items []string) string { return codeList(items, "or") },
		"statusList": statusList,
		"providers":  providerList,
		"ruleIndex":  r.ruleIndex,
		"rulesOf":    rulesOf,
		"lrps":       r.proposalsOf,
		"pages":      r.pageList,
	}
	r.data = map[string]any{
		"Generator":        Generator,
		"SystemError":      systemError,
		"JSONError":        jsonError,
		"URI":              ResourceURI,
		"Kinds":            spec.Kinds,
		"Providers":        spec.Providers,
		"Statuses":         spec.Statuses,
		"Questions":        spec.QuestionTypes,
		"OutputsEnv":       kinds.OutputsEnv,
		"CurrentRunDirEnv": kinds.CurrentRunDirEnv,
		"ReservedEnv":      reservedEnvText(),
		"StateEnv":         kinds.StateEnv,
		"StateUpdatesEnv":  kinds.StateUpdatesEnv,
		"Common":           r.commonFields(),
		"Denied":           spec.KindDenies[spec.KindLooprail],
		"SpecVersion":      spec.Version,
		"SchemaID":         schemaID,
		"SchemaURL":        install.SchemaURL,
		"SchemaGlob":       install.TombiGlob,
	}
	return r, nil
}

func (r *renderer) execute(name, text string) (string, error) {
	t, err := template.New(name).Delims("{%", "%}").Option("missingkey=error").Funcs(r.funcs).Parse(text)
	if err != nil {
		return "", fmt.Errorf("spec: %s: %w", name, err)
	}
	var b strings.Builder
	if err := t.Execute(&b, r.data); err != nil {
		return "", fmt.Errorf("spec: %s: %w", name, err)
	}
	return b.String(), nil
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

func (r *renderer) complete() error {
	for _, t := range r.m.order {
		if n := r.tables[t.Name]; n != 1 {
			return fmt.Errorf("spec: the pages show the table %s %d times; show it once, with {%% table %q %%}", show(t.Name), n, t.Name)
		}
	}
	for _, e := range r.examples {
		if e.Section == ruleSection && r.sections[e.Section] != 1 {
			return fmt.Errorf("spec: the example %s shows only its rule, and the pages show the rule index %d times; show it once, with {%% ruleIndex %%}", e.Name, r.sections[e.Section])
		}
		if r.sections[e.Section] != 1 {
			return fmt.Errorf("spec: the example %s is in the section %q, which the pages show %d times; show it once, with {%% examples %q %%}", e.Name, e.Section, r.sections[e.Section], e.Section)
		}
	}
	return nil
}

func cell(s string) string {
	return strings.ReplaceAll(s, "|", `\|`)
}

func (r *renderer) table(name string) (string, error) {
	t := r.m.byName[name]
	if t == nil {
		return "", fmt.Errorf("no table is named %q", name)
	}
	r.tables[name]++
	var b strings.Builder
	fmt.Fprintf(&b, "### %s fields\n\n", t.Title)
	var intro []string
	if t.Where != "" {
		intro = append(intro, "Written as "+t.Where+".")
	}
	if d := r.m.tables[name].Desc; d != "" {
		intro = append(intro, d)
	}
	if len(intro) > 0 {
		b.WriteString(strings.Join(intro, " ") + "\n\n")
	}
	b.WriteString("| Field | Type | Required | Since | Description |\n|---|---|---|---|---|\n")
	for _, row := range t.Rows {
		req, typ, desc := "", row.Type, row.Desc
		if row.Required {
			req = "yes"
		}
		if name == "step" {
			desc = kindNote(row.Key) + desc
		}
		if row.Not != "" {
			req, typ = "not allowed", "-"
			desc += fmt.Sprintf(" Setting it fails with `%s`.", row.Not)
		}
		if len(row.Rules) > 0 {
			desc += " " + strings.Join(row.Rules, " ")
		}
		if d, ok := spec.DeprecatedTable[row.Place]; ok {
			desc = r.deprecated(d) + " " + desc
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s |\n", row.Key, cell(typ), req, r.since(row.Place), cell(desc))
	}
	return b.String(), nil
}

// since is the spec version a field entered the format in, linked to the
// LRP that brought it in.
func (r *renderer) since(place string) string {
	s := spec.SinceTable[place]
	p, ok := r.lrps[s.LRP]
	if !ok {
		return s.Version
	}
	return fmt.Sprintf("[%s](#%s)", s.Version, slug(proposalTitle(p)))
}

// deprecated says when a field was deprecated, by which LRP, and what to
// use instead.
func (r *renderer) deprecated(d spec.Deprecated) string {
	s := fmt.Sprintf("**Deprecated** since %s by %s, and removed in the next major.", d.Version, proposalLink(r.lrps, d.LRP))
	if d.Only != "" {
		s = fmt.Sprintf("**Deprecated** since %s by %s, and removed in the next major, for %s.", d.Version, proposalLink(r.lrps, d.LRP), escapeAngles(d.Only))
	}
	if d.Use != "" {
		s += " Instead, use " + escapeAngles(d.Use) + "."
	}
	return s
}

// escapeAngles escapes each < outside a code span, so that Markdown shows
// `[harnesses.<name>]` as written and does not take `<name>` for an HTML tag.
func escapeAngles(text string) string {
	var b strings.Builder
	code := false
	for _, c := range text {
		switch {
		case c == '`':
			code = !code
		case c == '<' && !code:
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func (r *renderer) section(name string) (string, error) {
	r.sections[name]++
	var b strings.Builder
	n := 0
	for _, e := range r.examples {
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
		r.body(&b, e)
	}
	if n == 0 {
		return "", fmt.Errorf("no example is in the section %q", name)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func exampleAnchor(name string) string { return "example-" + name }

func (r *renderer) body(b *strings.Builder, e example) {
	lang := "toml"
	if e.JSON {
		lang = "json"
	}
	fmt.Fprintf(b, "```%s\n%s```\n\n", lang, strings.TrimPrefix(e.TOML, "\n"))
	for _, f := range slices.Sorted(maps.Keys(e.Files)) {
		fmt.Fprintf(b, "`%s`:\n\n```%s\n%s```\n\n", f, fileLang(f), e.Files[f])
	}
	if !e.Valid() {
		fmt.Fprintf(b, "```\n%s\n```\n\n", r.errs[e.Name])
	}
}

// ruleSection holds the examples that only show a rule. The page of its
// rule group shows each, under its rule.
const ruleSection = ""

func groupAnchor(g rules.Group) string { return slug(groupTitle(g)) }

func byGroup() [][]*rules.Rule {
	out := make([][]*rules.Rule, len(rules.Groups))
	for _, rule := range rules.All() {
		i := slices.Index(rules.Groups, rule.Group)
		out[i] = append(out[i], rule)
	}
	return out
}

// ruleIndex shows a table of every rule, and the base file most rule
// examples add to.
func (r *renderer) ruleIndex() (string, error) {
	r.sections[ruleSection]++
	groups := byGroup()
	var b strings.Builder
	b.WriteString("| Rule | Group | What breaks it | The schema rejects it |\n|---|---|---|---|\n")
	for i, g := range rules.Groups {
		if len(groups[i]) == 0 {
			return "", fmt.Errorf("no rule is in the group %s; give it a rule or remove it from rules.Groups", g.ID)
		}
		for _, rule := range groups[i] {
			fmt.Fprintf(&b, "| [`%s`](#%s) | [%s](#%s) | %s | %s |\n", rule.ID, rule.ID, g.Title, groupAnchor(g), cell(rule.Desc), r.schemaColumn(rule.ID))
		}
	}
	fmt.Fprintf(&b, "\n## The base file\n\n<a id=\"%s\"></a>Most examples on the rule pages add to this file, which loads:\n\n```toml\n%s```", baseAnchor, tight(exBase, ""))
	return b.String(), nil
}

// groupPage shows the rules of one group with the examples that break
// them: those of ruleSection in full, and for the others a link and the
// error.
func (r *renderer) groupPage(g rules.Group) (string, error) {
	rs := byGroup()[slices.Index(rules.Groups, g)]
	if len(rs) == 0 {
		return "", fmt.Errorf("no rule is in the group %s; give it a rule or remove it from rules.Groups", g.ID)
	}
	var b strings.Builder
	b.WriteString(groupDescs[g.ID] + " Every rule is in the [index of load rules](#load-rules).\n\n")
	for _, rule := range rs {
		para := fmt.Sprintf("<a id=\"%s\"></a>**`%s`**: %s", rule.ID, rule.ID, rule.Desc)
		if why, ok := noExample[rule.ID]; ok {
			para += " No example: " + why + "."
		}
		// Two or more examples shown on other pages go in a list under
		// the rule, so its paragraph stays short.
		var pointers []string
		for _, e := range r.byRule[rule.ID] {
			if text, blocks := r.ruleExample(e); e.Section != ruleSection && blocks == "" {
				pointers = append(pointers, "- "+text)
			}
		}
		listed := len(pointers) > 1
		if listed {
			b.WriteString(para + "\n\n" + strings.Join(pointers, "\n") + "\n\n")
			para = ""
		}
		for _, e := range r.byRule[rule.ID] {
			text, blocks := r.ruleExample(e)
			if listed && e.Section != ruleSection && blocks == "" {
				continue
			}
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
	return strings.TrimRight(b.String(), "\n") + "\n", nil
}

// rulesOf points a subject page at the pages of its rule groups.
func rulesOf(ids ...string) (string, error) {
	var links []string
	for _, id := range ids {
		i := slices.IndexFunc(rules.Groups, func(g rules.Group) bool { return g.ID == id })
		if i < 0 {
			return "", fmt.Errorf("no rule group is named %q", id)
		}
		links = append(links, fmt.Sprintf("[%s](#%s)", groupTitle(rules.Groups[i]), groupAnchor(rules.Groups[i])))
	}
	return "The load rules are in " + joinWords(links, "and") + ".", nil
}

// proposalsOf links the LRPs that brought in what a page sets out.
func (r *renderer) proposalsOf(numbers ...int) (string, error) {
	var links []string
	for _, n := range numbers {
		if _, ok := r.lrps[n]; !ok {
			return "", fmt.Errorf("no LRP is numbered %d", n)
		}
		links = append(links, proposalLink(r.lrps, n))
	}
	return "What this page sets out was brought in by " + joinWords(links, "and") + ".", nil
}

func joinWords(items []string, conj string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " " + conj + " " + items[len(items)-1]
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
func (r *renderer) ruleExample(e example) (string, string) {
	msg := r.errs[e.Name]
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
func (r *renderer) schemaColumn(id string) string {
	exs := r.byRule[id]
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

func kindLink(k string) string { return fmt.Sprintf("[`%s`](#%s)", k, slug(kindTitle(k))) }

func (r *renderer) kinds() string {
	var b strings.Builder
	b.WriteString("| Kind | Fields it needs | Its optional fields | May declare outputs | Fails over to an agent | What it does |\n|---|---|---|---|---|---|\n")
	for _, k := range spec.Kinds {
		fields := spec.KindFields[k]
		optional := codeList(spec.KindOptional[k], "and")
		if optional == "" {
			optional = "none"
		}
		outs, agent := "no", "no"
		if spec.HasOutputs(k) {
			outs = "yes"
		}
		if slices.Contains(fields, "agent") {
			agent = "yes"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", kindLink(k), codeList(fields, "and"), optional, outs, agent, cell(firstSentence(kindDescs[k])))
	}
	return b.String()
}

// kindHeader opens the page of a kind with what the code says of it.
func (r *renderer) kindHeader(k string) string {
	var b strings.Builder
	b.WriteString(kindDescs[k] + "\n\n")
	optional := codeList(spec.KindOptional[k], "and")
	if optional == "" {
		optional = "none of its own"
	}
	common := []string{"needs", "for_each", "state_update"}
	for _, f := range spec.CommonFields {
		if !slices.Contains(spec.KindDenies[k], f) {
			common = append(common, f)
		}
	}
	denied := codeList(spec.KindDenies[k], "or")
	if denied == "" {
		denied = "no common field"
	}
	declares := "no"
	if spec.HasOutputs(k) {
		declares = "yes, in `[step.<name>.outputs]`"
	}
	agent := "no"
	if slices.Contains(spec.KindFields[k], "agent") {
		agent = "yes, with `failover = \"agent\"`"
	}
	fmt.Fprintf(&b, "- **Needs:** %s.\n", codeList(append([]string{"kind", "description"}, spec.KindFields[k]...), "and"))
	fmt.Fprintf(&b, "- **May set:** %s, and of the fields every kind shares, %s.\n", optional, codeList(common, "and"))
	fmt.Fprintf(&b, "- **May not set:** %s, nor any field of another kind.\n", denied)
	fmt.Fprintf(&b, "- **Declares outputs:** %s.\n", declares)
	fmt.Fprintf(&b, "- **Sets outputs itself:** %s.\n", ownOutputs(k))
	fmt.Fprintf(&b, "- **Fails over to an agent:** %s.\n\n", agent)
	b.WriteString("The [step fields](#step-fields) table describes each field.\n\n")
	return b.String()
}

func ownOutputs(k string) string {
	if outs, ok := spec.KindOutputs[k]; ok {
		var items []string
		for _, name := range slices.Sorted(maps.Keys(outs)) {
			items = append(items, fmt.Sprintf("`%s` (%s %s)", name, article(outs[name]), outs[name]))
		}
		return joinWords(items, "and") + ", besides those it declares"
	}
	if d, ok := kindOutputDescs[k]; ok {
		return d
	}
	return "none"
}

func article(typ string) string {
	if strings.ContainsAny(typ[:1], "aeiou") {
		return "an"
	}
	return "a"
}

// pageList is the index's table of every other page but the proposals'
// own: the Proposals page lists each with its page name, and a row per
// LRP here would grow the index with every proposal.
func (r *renderer) pageList() string {
	var b strings.Builder
	b.WriteString("| Page | `page` | Resource | What it holds |\n|---|---|---|---|\n")
	for _, p := range r.list {
		if p.Name == IndexName || strings.HasPrefix(p.Name, proposalPrefix) {
			continue
		}
		fmt.Fprintf(&b, "| [%s](#%s) | `%s` | `%s/%s` | %s |\n", p.Title, slug(p.Title), p.Name, ResourceURI, p.Name, cell(p.Summary))
	}
	return b.String()
}

func (r *renderer) commonFields() []string {
	own := kindOwnFields()
	var out []string
	for _, row := range r.m.byName["step"].Rows {
		if row.Not == "" && row.Key != "kind" && row.Key != "description" && row.Key != "outputs" && !slices.Contains(own, row.Key) {
			out = append(out, row.Key)
		}
	}
	return out
}

// kindNote says which kinds have the field, or which may not set it. It
// names them without links: the kinds table on the same page links each
// kind and lists its fields.
func kindNote(key string) string {
	var ks []string
	for _, k := range spec.Kinds {
		if slices.Contains(spec.KindFields[k], key) || slices.Contains(spec.KindOptional[k], key) || key == "outputs" && spec.HasOutputs(k) {
			ks = append(ks, k)
		}
	}
	if len(ks) > 0 {
		return "Only for " + codeList(ks, "and") + ". "
	}
	var not []string
	for _, k := range spec.Kinds {
		if slices.Contains(spec.KindDenies[k], key) {
			not = append(not, k)
		}
	}
	if len(not) > 0 {
		return "Not for " + codeList(not, "or") + ". "
	}
	return ""
}

func providerList() string {
	lines := make([]string, len(spec.Providers))
	for i, p := range spec.Providers {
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

// statusList is the statuses as an enum lists them.
func statusList() string {
	quoted := make([]string, len(spec.Statuses))
	for i, s := range spec.Statuses {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(quoted, ", ")
}
