package specdoc

import (
	"embed"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

//go:embed pages
var embedded embed.FS

var templates = func() fs.FS {
	sub, err := fs.Sub(embedded, "pages")
	if err != nil {
		panic(err)
	}
	return sub
}()

// Page is one page of the spec. Name is what `looprail spec <name>` and the
// MCP tool's page take, and Path where it is written, relative to Dir.
type Page struct {
	Name    string
	Path    string
	Title   string
	Summary string
	Text    []byte
}

// IndexName names the index, which `looprail spec` prints with no page.
const IndexName = "index"

// A page of a kind or a rule group is generated from it, and a page of the
// proposals has its body written from them; any other page has a template
// of its own.
type pageDef struct {
	Page
	kind  string
	group *rules.Group
	body  string
}

var subjects = []Page{
	{Name: "file", Title: "The file", Summary: "The top level of a looprail file, its `[metadata]` table and spec versions, its `[config]` table, its JSON form, and how errors name fields."},
	{Name: "inputs", Title: "Inputs", Summary: "The static inputs a caller passes, and the derived inputs worked out from them."},
	{Name: "types", Title: "Types", Summary: "The types of inputs, outputs and list items, their bounds and their descriptions."},
	{Name: "steps", Title: "Steps", Summary: "The fields every step shares, `needs`, and the kinds at a glance."},
}

var subjectsAfterKinds = []Page{
	{Name: "wait-api", Title: "Waiting for an API", Summary: "The wait condition `until.api`: the request it sends again and again, the tests of each answer, and how such a wait runs and ends."},
	{Name: "mcp-servers", Title: "MCP servers", Summary: "The top-level `[mcp-servers]` table: the servers mcp steps name, and signing in to one with OAuth before the steps start."},
	{Name: "runtimes", Title: "Runtimes", Summary: "The top-level `[runtimes]` table: the external runtimes script steps name, and how one runs a script."},
	{Name: "starlark", Title: "The starlark runtime", Summary: "The builtin runtime `starlark`: the contract of its scripts, when looprail checks them, and the budgets that bound them."},
	{Name: "jq", Title: "The jq runtime", Summary: "The builtin runtime `jq`: the contract of its filters, when looprail checks them, what they cannot reach, and where gojq differs from jq."},
	{Name: "agents", Title: "Agents", Summary: "Named agents, their llm rows and sessions."},
	{Name: "providers", Title: "Providers", Summary: "Who runs an agent's model: the built-in and extra ACP harnesses, and the providers removed in 1.0.0."},
	{Name: "briefs", Title: "Briefs", Summary: "The file an agent step's prompt comes from, and how a changed brief stops a run from continuing."},
	{Name: "outputs", Title: "Outputs", Summary: "What a step sets for later steps to read, and how each kind sets it."},
	{Name: "looprail-outputs", Title: "Looprail outputs", Summary: "What a looprail hands back to the looprail step that runs it: the top-level `[outputs]` table."},
	{Name: "state", Title: "State", Summary: "Values that live for the whole run, which steps read, agent and shell steps change, and any step sets from its outputs: the top-level `[state]` table."},
	{Name: "references", Title: "References", Summary: "References in templates, `when` and `for_each`."},
	{Name: "shell-quoting", Title: "Shell quoting", Summary: "How a reference becomes one word of a shell command, and the forms that fail."},
	{Name: "failure", Title: "Failure", Summary: "What happens when a step fails: `on_fail`, failover, retries, and gates that send a rejection ahead."},
	{Name: "tmpdirs", Title: "Temp folders", Summary: "The temp folders of a run: the `[config.tmpdirs]` table, the size limit of a folder, how child looprails share them, and when they go."},
	{Name: "limits", Title: "Limits", Summary: "How many steps of each sort run at once."},
	{Name: "operator", Title: "Operator", Summary: "The agent that watches a run, investigates its failures and proposes answers: the top-level `[operator]` table."},
}

func pagePath(name string) string {
	switch name {
	case IndexName:
		return "README.md"
	case "rules":
		return "rules/README.md"
	}
	return name + ".md"
}

func kindTitle(k string) string { return "`" + k + "` steps" }

func groupTitle(g rules.Group) string { return "Rules for " + g.Title }

// defs lists every page in the order of the index, the records of the
// proposals last.
func defs(records []pageDef) []pageDef {
	var out []pageDef
	add := func(p Page, kind string, group *rules.Group) {
		p.Path = pagePath(p.Name)
		out = append(out, pageDef{Page: p, kind: kind, group: group})
	}
	add(Page{Name: IndexName, Title: "Spec " + spec.Version, Summary: "What a looprail is, a first looprail, and every page of the spec."}, "", nil)
	for _, p := range subjects {
		add(p, "", nil)
	}
	for _, k := range spec.Kinds {
		add(Page{Name: "kinds/" + k, Title: kindTitle(k), Summary: firstSentence(kindDescs[k])}, k, nil)
	}
	for _, p := range subjectsAfterKinds {
		add(p, "", nil)
	}
	add(Page{Name: "rules", Title: "Load rules", Summary: "Every load rule, the file most of their examples build on, and what the schema can't check."}, "", nil)
	for i := range rules.Groups {
		g := &rules.Groups[i]
		add(Page{Name: "rules/" + g.ID, Title: groupTitle(*g), Summary: groupDescs[g.ID]}, "", g)
	}
	return append(out, records...)
}

func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}

// List is every page in the order of the index, without its text.
func List() []Page {
	var out []Page
	for _, d := range defs(embeddedRecords()) {
		out = append(out, d.Page)
	}
	return out
}

// Names lists the name of every page, in the order of the index.
func Names() []string {
	var out []string
	for _, d := range defs(embeddedRecords()) {
		out = append(out, d.Name)
	}
	return out
}

// PageName turns what a person may type for a page, such as kinds/api.md
// or rules/README.md, into its name.
func PageName(s string) string {
	s = strings.TrimSuffix(strings.Trim(s, "/"), ".md")
	if s == "" || s == "README" {
		return IndexName
	}
	for _, p := range List() {
		if p.Path == s+".md" {
			return p.Name
		}
	}
	return strings.TrimSuffix(s, "/README")
}

// NoPageError says a page does not exist, naming the pages that do.
type NoPageError struct{ Name string }

func (e NoPageError) Error() string {
	return fmt.Sprintf("the spec has no page %q; its pages are %s", e.Name, strings.Join(Names(), ", "))
}

// Pages generates every page, in the order of the index.
func Pages() ([]Page, error) {
	m, err := newModel()
	if err != nil {
		return nil, err
	}
	set, err := lrp.Embedded()
	if err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	return m.pages(templates, examples, set)
}

// One generates every page and returns the one named name.
func One(name string) ([]byte, error) {
	name = PageName(name)
	if !slices.Contains(Names(), name) {
		return nil, NoPageError{Name: name}
	}
	pages, err := Pages()
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		if p.Name == name {
			return p.Text, nil
		}
	}
	return nil, NoPageError{Name: name}
}

// All is every page as one document: the index, then each page with its
// headings one level down, and every link between pages turned into an
// anchor of the document.
func All() ([]byte, error) {
	pages, err := Pages()
	if err != nil {
		return nil, err
	}
	return combine(pages)
}

func (m *model) pages(tmpl fs.FS, exs []example, set lrp.Set) ([]Page, error) {
	if err := set.Check(); err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	if err := checkSince(spec.SinceTable, slices.Sorted(maps.Keys(m.fields)), set); err != nil {
		return nil, err
	}
	r, err := m.renderer(exs, set)
	if err != nil {
		return nil, err
	}
	ds := defs(recordDefs(set))
	if err := checkTemplates(tmpl, ds); err != nil {
		return nil, err
	}
	out := make([]Page, len(ds))
	var index int
	for i, d := range ds {
		if d.Name == IndexName {
			index = i
			continue
		}
		body, err := r.render(tmpl, d)
		if err != nil {
			return nil, err
		}
		out[i] = d.Page
		out[i].Text = []byte(body)
	}
	out[index] = ds[index].Page
	r.list = out
	body, err := r.render(tmpl, ds[index])
	if err != nil {
		return nil, err
	}
	out[index].Text = []byte(body)
	if err := r.complete(); err != nil {
		return nil, err
	}
	if err := resolveLinks(out); err != nil {
		return nil, err
	}
	if err := checkLinks(out); err != nil {
		return nil, err
	}
	all, err := combine(out)
	if err != nil {
		return nil, err
	}
	if err := checkLinks([]Page{{Name: "all", Path: "README.md", Text: all}}); err != nil {
		return nil, fmt.Errorf("%w, once the pages are one document", err)
	}
	return out, nil
}

func templateName(d pageDef) string { return d.Name + ".md.tmpl" }

// checkTemplates fails on a page with no template and on a template with
// no page: a new kind needs its page.
func checkTemplates(tmpl fs.FS, ds []pageDef) error {
	want := map[string]bool{}
	for _, d := range ds {
		if d.group != nil || d.body != "" {
			continue
		}
		name := templateName(d)
		want[name] = true
		if _, err := fs.Stat(tmpl, name); err != nil {
			if d.kind != "" {
				return fmt.Errorf("spec: the kind %s has no page; add pages/%s to internal/docgen/specdoc", d.kind, name)
			}
			return fmt.Errorf("spec: the page %s has no template; add pages/%s to internal/docgen/specdoc", d.Name, name)
		}
	}
	return fs.WalkDir(tmpl, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if !want[p] {
			return fmt.Errorf("spec: pages/%s is the template of no page; remove it, or add its page to pages.go", p)
		}
		return nil
	})
}

func (r *renderer) render(tmpl fs.FS, d pageDef) (string, error) {
	var b strings.Builder
	b.WriteString("# " + d.Title + "\n\n")
	if d.group != nil {
		text, err := r.groupPage(*d.group)
		if err != nil {
			return "", err
		}
		b.WriteString(text)
		return b.String(), nil
	}
	if d.body != "" {
		b.WriteString(d.body)
		return strings.TrimRight(b.String(), "\n") + "\n", nil
	}
	if d.kind != "" {
		b.WriteString(r.kindHeader(d.kind))
	}
	text, err := fs.ReadFile(tmpl, templateName(d))
	if err != nil {
		return "", err
	}
	body, err := r.execute(templateName(d), string(text))
	if err != nil {
		return "", err
	}
	b.WriteString(strings.TrimLeft(body, "\n"))
	return strings.TrimRight(b.String(), "\n") + "\n", nil
}
