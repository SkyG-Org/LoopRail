// Package guidedoc writes the human-readable protocol and MCP pages, the
// tables of the telemetry page, and the interactive looprail guide, from the
// code that speaks them.
package guidedoc

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

const (
	protocolFile = "PROTOCOL.md"
	mcpFile      = "MCP.md"
	telemetryMD  = "../docs/telemetry.md"
	pageFile     = "../docs/looprail.html"
	installFile  = "../docs/guide/looprail-install.md"
	iconFile     = "../assets/looprails.svg"
	examplesDir  = "../docs/examples"
	picturesDir  = "../assets/diagrams"
)

// shownFiles are the hand-written Markdown files that show a file of
// docs/examples between generated markers, so the page and the file never
// differ.
var shownFiles = []string{"../README.md", "../docs/guide/examples.md"}

// Write regenerates the protocol, MCP and telemetry tables and the
// interactive guide. The guide, docs/looprail.html, is not committed: the
// site's build makes it too.
// Run it from the module root, looprail/.
func Write() error {
	g, err := build()
	if err != nil {
		return err
	}
	for path, data := range g.files() {
		if err := put(path, data); err != nil {
			return err
		}
	}
	return put(pageFile, g.page)
}

// Files is what Write would write that is committed, keyed by the path
// relative to the module root, looprail/: the protocol, MCP and telemetry
// pages, and the Markdown files that show the examples. The guide is left
// out; Page makes it.
func Files() (map[string][]byte, error) {
	g, err := build()
	if err != nil {
		return nil, err
	}
	return g.files(), nil
}

// Page is the interactive looprail guide, the page WritePage writes to
// docs/looprail.html and the site serves as guide/index.html.
// Run it from the module root, looprail/.
func Page() ([]byte, error) {
	g, err := build()
	if err != nil {
		return nil, err
	}
	return g.page, nil
}

// WritePage regenerates only the interactive looprail guide, docs/looprail.html.
// Run it from the module root, looprail/.
func WritePage() error {
	page, err := Page()
	if err != nil {
		return err
	}
	return put(pageFile, page)
}

// generated is what build makes: the filled Markdown files and the page.
type generated struct {
	protocol, mcp, telemetry, page []byte
	// shown are the shownFiles, with the example files they show filled in.
	shown map[string][]byte
}

// files are the committed files of g, keyed as Files keys them.
func (g generated) files() map[string][]byte {
	out := map[string][]byte{protocolFile: g.protocol, mcpFile: g.mcp, telemetryMD: g.telemetry}
	for path, data := range g.shown {
		out[path] = data
	}
	return out
}

func build() (generated, error) {
	var g generated
	proto, err := events.Protocol()
	if err != nil {
		return g, err
	}
	tools, err := mcpserver.Catalog()
	if err != nil {
		return g, err
	}
	g.protocol, err = filled(protocolFile, "events", eventsTable(proto, "event"), "replies", eventsTable(proto, "reply"))
	if err != nil {
		return g, err
	}
	g.mcp, err = filled(mcpFile, "tools", toolsTable(tools), "states", statesTable(mcpserver.States()))
	if err != nil {
		return g, err
	}
	events, err := telemetryEventsTable()
	if err != nil {
		return g, err
	}
	g.telemetry, err = filled(telemetryMD, "events", events, "errors", telemetryErrorsTable())
	if err != nil {
		return g, err
	}
	if err := loadExamples(); err != nil {
		return g, err
	}
	g.shown = map[string][]byte{}
	for _, path := range shownFiles {
		if g.shown[path], err = showFiles(path); err != nil {
			return g, err
		}
	}
	g.page, err = pageBytes(proto, tools, g)
	return g, err
}

// files is where each Markdown file sits on the page, so a link between them
// becomes an anchor. Each page of the spec is a section of the format.
var files = func() map[string]lrinfo.File {
	out := map[string]lrinfo.File{
		"README.md":           {Home: "summary"},
		"quickstart.md":       {Home: "quickstart", Prefix: "quickstart-"},
		"glossary.md":         {Home: "glossary", Prefix: "glossary-"},
		"examples.md":         {Home: "examples", Prefix: "examples-"},
		"running.md":          {Home: "ways-to-run-one"},
		"run-control.md":      {Home: "answering-a-failure"},
		"web-server.md":       {Home: "routes"},
		"cli.md":              {Home: "commands"},
		"operator.md":         {Home: "what-the-operator-is"},
		"run-folder.md":       {Home: "the-runs-folder"},
		"looprail-install.md": {Home: "install", Prefix: "install-"},
		"agent-setup.md":      {Home: "agent-setup", Prefix: "agent-setup-"},
		"notifications.md":    {Home: "notifications", Prefix: "notifications-"},
		"MCP.md":              {Home: "mcp", Prefix: "mcp-"},
		"PROTOCOL.md":         {Home: "protocol", Prefix: "protocol-"},
	}
	// The paths the reference pages move to, which docs/cli.md links already.
	out["protocol/README.md"] = out["PROTOCOL.md"]
	out["mcp/README.md"] = out["MCP.md"]
	// A spec page is keyed under the last folder of its path, spec/, which
	// both docs/spec/ from README.md and ../spec/ from docs/guide/ end with.
	specKey := filepath.Base(specdoc.DirFromRoot) + "/"
	for _, p := range specdoc.List() {
		home := "format-" + lrinfo.Slug(p.Title)
		if p.Name == specdoc.IndexName {
			home = "format"
		}
		out[specKey+p.Path] = lrinfo.File{Home: home, Prefix: "format-"}
		out["LRPS/"+p.Path] = out[specKey+p.Path]
	}
	return out
}()

// usageFiles are the hand-written guides whose sections the page shows.
var usageFiles = []string{"../README.md", "../docs/guide/running.md", "../docs/guide/run-control.md", "../docs/guide/web-server.md", "../docs/guide/operator.md", "../docs/guide/run-folder.md", "../docs/cli.md"}

// wholeFiles are the hand-written guides the page shows as one section
// each, their headings one level down.
var wholeFiles = []struct{ path, id, title string }{
	{"../docs/guide/quickstart.md", "quickstart", "Quickstart"},
	{"../docs/guide/glossary.md", "glossary", "Glossary"},
	{installFile, "install", "Install"},
	{"../docs/guide/agent-setup.md", "agent-setup", "Setting up agents"},
	{"../docs/guide/agent-questions.md", "agent-questions", "Agent questions"},
	{"../docs/guide/notifications.md", "notifications", "Notifications"},
	{"../docs/guide/examples.md", "examples", "Worked examples"},
}

// usageGroups places the sections of usageFiles and wholeFiles in the page's
// contents, under the user guide. A section that is neither here nor in
// usageLeftOut fails the build of the page.
var usageGroups = []lrinfo.Nav{
	{Label: "Overview", Sub: []lrinfo.Nav{{ID: "summary"}, {ID: "quickstart"}, {ID: "how-a-looprail-runs"}, {ID: "glossary"}, {ID: "install"}, {ID: "agent-setup"}}},
	{Label: "Running a looprail", Sub: []lrinfo.Nav{
		{ID: "ways-to-run-one"}, {ID: "updating-an-older-file"}, {ID: "confirming-a-new-run"}, {ID: "in-a-terminal"}, {ID: "in-a-browser"}, {ID: "leaving-a-run"}, {ID: "from-an-agent"}, {ID: "desktop-notifications"},
		{ID: "limits-across-runs"}, {ID: "agent-steps-during-a-run"}, {ID: "agent-questions"}, {ID: "notifications"},
	}},
	{Label: "The --web server", Sub: []lrinfo.Nav{{ID: "routes"}, {ID: "before-the-file-loads"}, {ID: "the-operators-replies-and-content"}}},
	{Label: "Common patterns and failures", Sub: []lrinfo.Nav{
		{ID: "examples"}, {ID: "answering-a-failure"}, {ID: "changing-a-step-for-one-run"},
	}},
	{Label: "The operator", Sub: []lrinfo.Nav{
		{ID: "what-the-operator-is"}, {ID: "turning-it-on"}, {ID: "what-it-does-on-each-event"}, {ID: "the-runs-title"},
		{ID: "a-failure-from-question-to-fix-to-retry"}, {ID: "notes-and-stuck-checks"}, {ID: "asking-it-a-question"},
		{ID: "self-reflect"}, {ID: "where-each-run-mode-shows-it"}, {ID: "its-budget-and-its-slot"}, {ID: "its-sessions"},
		{ID: "what-it-can-read-and-write"}, {ID: "measuring-time-to-resolution"},
	}},
	{Label: "The run folder", Sub: []lrinfo.Nav{
		{ID: "the-runs-folder"}, {ID: "what-a-run-folder-holds"}, {ID: "the-logs"}, {ID: "the-runner"}, {ID: "the-operator-folder"}, {ID: "checkpoints"},
		{ID: "listing-and-resuming-runs"}, {ID: "watching-a-run"}, {ID: "runs-whose-process-died"}, {ID: "where-the-temp-folders-go"},
	}},
	{Label: "Command line", Sub: []lrinfo.Nav{
		{ID: "commands"}, {ID: "arguments-of-run"}, {ID: "exit-codes"}, {ID: "the-nix-dev-shell"}, {ID: "answer"}, {ID: "ask"}, {ID: "reflect"}, {ID: "validate"}, {ID: "migrate"}, {ID: "list"},
		{ID: "doctor"}, {ID: "render"}, {ID: "spec"}, {ID: "help---json"}, {ID: "version"},
	}},
}

// starts are the banner's links, the first one the main one.
var starts = []lrinfo.Link{
	{Label: "Quickstart", Href: "#quickstart"},
	{Label: "Glossary", Href: "#glossary"},
	{Label: "Install", Href: "#install"},
	{Label: "MCP tools", Href: "#mcp-tools"},
	{Label: "Stdio protocol", Href: "#protocol"},
}

// bar are the top bar's links, there in every section.
var bar = []lrinfo.Link{
	{Label: "Quickstart", Href: "#quickstart"},
}

// lead is the banner's first words: what a looprail is, in plain words. The
// first paragraph of README.md, above its Summary, says the same.
const lead = "Tired of agents skipping steps, babysitting CI, or ignoring failed checks? Looprail is for you! Enforcing every check and resume where it stopped."

// specGroup is the group of the contents a section of the file format goes
// in: the load rules and the proposals fold away, as most readers want
// neither.
func specGroup(id string) int {
	switch {
	case id == "format-load-rules" || strings.HasPrefix(id, "format-rules-for-"):
		return 1
	case id == "format-proposals" || strings.HasPrefix(id, "format-lrp-") || id == "format-changelog":
		return 2
	}
	return 0
}

// usageLeftOut are the README sections that list files a reader of the page
// does not have.
var usageLeftOut = map[string]bool{"getting-started": true, "docs": true, "working-on-this-repo": true}

func pageBytes(proto []events.Message, tools []mcpserver.Tool, g generated) ([]byte, error) {
	pictures, err := readPictures()
	if err != nil {
		return nil, err
	}
	format, err := specdoc.All()
	if err != nil {
		return nil, err
	}

	var usageBlocks []lrinfo.Block
	byID := map[string]lrinfo.Block{}
	for _, path := range usageFiles {
		usage, ok := g.shown[path]
		if !ok {
			if usage, err = os.ReadFile(path); err != nil {
				return nil, err
			}
		}
		_, sections := lrinfo.MD{Files: files, Pictures: pictures}.Sections(string(usage))
		for _, b := range sections {
			if _, shared := byID[b.ID]; shared {
				return nil, fmt.Errorf("%s section %q shares its anchor with a section of another guide", path, b.Title)
			}
			byID[b.ID] = b
		}
		usageBlocks = append(usageBlocks, sections...)
	}
	for _, w := range wholeFiles {
		text, ok := g.shown[w.path]
		if !ok {
			if text, err = os.ReadFile(w.path); err != nil {
				return nil, err
			}
		}
		body, sub := lrinfo.MD{Files: files, Prefix: w.id + "-", Demote: 1, Pictures: pictures}.HTML(stripTitle(string(text)))
		byID[w.id] = lrinfo.Block{ID: w.id, Title: w.title, HTML: body, Sub: sub}
	}

	nav := []lrinfo.Nav{{Part: "User guide"}}
	var blocks []lrinfo.Block
	placed := map[string]bool{}
	for _, g := range usageGroups {
		group := lrinfo.Nav{Label: g.Label, Closed: true}
		for _, e := range g.Sub {
			b, ok := byID[e.ID]
			if !ok {
				return nil, fmt.Errorf("the page's contents name %q, and no guide has a section with that anchor", e.ID)
			}
			placed[e.ID] = true
			blocks = append(blocks, b)
			group.Sub = append(group.Sub, lrinfo.Nav{ID: b.ID, Label: b.Title})
		}
		nav = append(nav, group)
	}
	for _, b := range usageBlocks {
		if !placed[b.ID] && !usageLeftOut[b.ID] {
			return nil, fmt.Errorf("the guides' section %q is not in the page's contents (usageGroups in internal/docgen/guidedoc)", b.Title)
		}
	}
	add := func(label string, group []lrinfo.Block) {
		g := lrinfo.Nav{Label: label, Closed: true}
		for _, b := range group {
			g.Sub = append(g.Sub, lrinfo.Nav{ID: b.ID, Label: b.Title})
		}
		nav = append(nav, g)
		blocks = append(blocks, group...)
	}

	nav = append(nav, lrinfo.Nav{Part: "Specification"})
	formatMD := lrinfo.MD{Files: files, Prefix: "format-", Pictures: pictures}
	formatIntro, formatBlocks := formatMD.Sections(stripTitle(string(format)))
	parts := [3][]lrinfo.Block{{{ID: "format", Title: "The format", HTML: formatIntro}}}
	for _, b := range formatBlocks {
		parts[specGroup(b.ID)] = append(parts[specGroup(b.ID)], b)
	}
	add("Looprail file format", parts[0])
	add("Load rules", parts[1])
	add("Proposals and changelog", parts[2])

	mcpMD := lrinfo.MD{Files: files, Prefix: "mcp-", Slots: map[string]string{
		"tools":  toolCards(tools),
		"states": stateRows(mcpserver.States()),
	}}
	mcpIntro, mcpBlocks := mcpMD.Sections(slotted(stripTitle(string(g.mcp)), "tools", "states"))
	for i := range mcpBlocks {
		if mcpBlocks[i].ID == "mcp-tools" {
			for _, t := range tools {
				mcpBlocks[i].Sub = append(mcpBlocks[i].Sub, lrinfo.Nav{ID: "tool-" + t.Name, Label: t.Name})
			}
		}
	}
	add("MCP server", append([]lrinfo.Block{{ID: "mcp", Title: "The MCP server", HTML: mcpIntro}}, mcpBlocks...))

	protoMD := lrinfo.MD{Files: files, Prefix: "protocol-", Slots: map[string]string{
		"events":  messageCards(proto, "event"),
		"replies": messageCards(proto, "reply"),
	}}
	protoIntro, protoBlocks := protoMD.Sections(slotted(stripTitle(string(g.protocol)), "events", "replies"))
	for i := range protoBlocks {
		dir := strings.TrimSuffix(strings.TrimPrefix(protoBlocks[i].ID, "protocol-"), "s")
		if dir == "replie" {
			dir = "reply"
		}
		for _, m := range proto {
			if m.Direction == dir {
				protoBlocks[i].Sub = append(protoBlocks[i].Sub, lrinfo.Nav{ID: dir + "-" + m.Name, Label: m.Name})
			}
		}
	}
	add("Stdio protocol", append([]lrinfo.Block{{ID: "protocol", Title: "The stdio protocol", HTML: protoIntro}}, protoBlocks...))

	logo, err := os.ReadFile(iconFile)
	if err != nil {
		return nil, err
	}
	icon := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(logo)
	if icon != render.Favicon {
		return nil, fmt.Errorf("%s differs from internal/front/render/assets/favicon.svg, the icon the binary embeds: copy one over the other", iconFile)
	}
	ids := map[string]bool{}
	for _, b := range blocks {
		ids[b.ID] = true
	}
	for _, l := range starts {
		if !ids[strings.TrimPrefix(l.Href, "#")] {
			return nil, fmt.Errorf("the page's banner links to %q, and the page has no section with that anchor", l.Href)
		}
	}
	page := lrinfo.Page(lrinfo.Doc{
		Title:   "Looprail guide",
		Brand:   "Looprail",
		Lead:    lead,
		Icon:    icon,
		Picture: icon,
		Starts:  starts,
		Bar:     bar,
		Nav:     nav,
		Blocks:  blocks,
	})
	if err := checkAnchors(page); err != nil {
		return nil, err
	}
	return []byte(page), nil
}

// loadExamples loads every looprail of docs/examples with its briefs, as
// looprail validate does, so a page never shows one that fails.
func loadExamples() error {
	paths, err := filepath.Glob(filepath.Join(examplesDir, "*", "*.toml"))
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("%s holds no looprail", examplesDir)
	}
	for _, path := range paths {
		if _, err := spec.Load(path); err != nil {
			return fmt.Errorf("the example %s does not load:\n%w", path, err)
		}
	}
	return nil
}

var shownRE = regexp.MustCompile(`<!-- BEGIN generated file ([^ ]+) -->\n`)

// showFiles fills each "generated file" marker of a Markdown file with the
// file it names, relative to the Markdown file, as a fenced code block.
func showFiles(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := string(b)
	var out strings.Builder
	for {
		loc := shownRE.FindStringSubmatchIndex(s)
		if loc == nil {
			out.WriteString(s)
			return []byte(out.String()), nil
		}
		name := s[loc[2]:loc[3]]
		end := "<!-- END generated file " + name + " -->"
		_, tail, ok := strings.Cut(s[loc[1]:], end)
		if !ok {
			return nil, fmt.Errorf("%s has no %q marker", path, end)
		}
		shown, err := os.ReadFile(filepath.Join(filepath.Dir(path), name))
		if err != nil {
			return nil, fmt.Errorf("%s shows %s: %w", path, name, err)
		}
		if strings.Contains(string(shown), "```") {
			return nil, fmt.Errorf("%s shows %s, which holds a code fence of its own", path, name)
		}
		lang := strings.TrimPrefix(filepath.Ext(name), ".")
		if lang == "md" {
			lang = "markdown"
		}
		out.WriteString(s[:loc[1]] + "```" + lang + "\n" + strings.TrimRight(string(shown), "\n") + "\n```\n" + end)
		s = tail
	}
}

// readPictures reads the SVG diagrams the guides draw, by file name.
func readPictures() (map[string]string, error) {
	paths, err := filepath.Glob(filepath.Join(picturesDir, "*.svg"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		svg := string(b)
		if i := strings.Index(svg, "<svg "); i >= 0 {
			svg = svg[i:]
		}
		out[filepath.Base(path)] = svg
	}
	return out, nil
}

var (
	hrefRE = regexp.MustCompile(`href="#([^"]+)"`)
	idRE   = regexp.MustCompile(`id="([^"]+)"`)
)

// checkAnchors fails on a link of the page to an anchor it does not have.
func checkAnchors(page string) error {
	ids := map[string]bool{}
	for _, m := range idRE.FindAllStringSubmatch(page, -1) {
		ids[m[1]] = true
	}
	for _, m := range hrefRE.FindAllStringSubmatch(page, -1) {
		if !ids[m[1]] {
			return fmt.Errorf("the page links to #%s, and it has no such anchor", m[1])
		}
	}
	return nil
}

// slotted puts a slot where each generated table of a Markdown file is, so
// the page shows the same data as cards.
func slotted(s string, names ...string) string {
	for _, name := range names {
		begin := "<!-- BEGIN generated " + name + " -->"
		end := "<!-- END generated " + name + " -->"
		head, rest, ok := strings.Cut(s, begin)
		if !ok {
			continue
		}
		_, tail, ok := strings.Cut(rest, end)
		if !ok {
			continue
		}
		s = head + "\n" + lrinfo.Slot(name) + "\n" + tail
	}
	return s
}

var text = lrinfo.MD{}

func index(prefix string, names, whats []string) string {
	var b strings.Builder
	b.WriteString("<div class=\"index\">\n")
	for i, name := range names {
		fmt.Fprintf(&b, "<a href=\"#%s%s\"><code>%s</code><span>%s</span></a>\n", prefix, lrinfo.Esc(name), lrinfo.Esc(name), lrinfo.Esc(oneLine(whats[i])))
	}
	b.WriteString("</div>\n")
	return b.String()
}

func toolCards(tools []mcpserver.Tool) string {
	var b strings.Builder
	names, whats := make([]string, len(tools)), make([]string, len(tools))
	for i, t := range tools {
		names[i], whats[i] = t.Name, t.Description
	}
	b.WriteString(index("tool-", names, whats))
	for _, t := range tools {
		fmt.Fprintf(&b, "<article class=\"card\" id=\"tool-%s\" data-kind=\"MCP tool\" data-name=\"%s\">\n<header><h3>%s</h3><span class=\"badge mcp\">MCP tool</span></header>\n<div class=\"body\">\n<p>%s</p>\n",
			lrinfo.Esc(t.Name), lrinfo.Esc(t.Name), lrinfo.Esc(t.Name), text.Inline(t.Description))
		if len(t.Args) == 0 {
			b.WriteString("<p class=\"note\">Takes no arguments.</p>\n")
		} else {
			b.WriteString("<div class=\"tablewrap\"><table>\n<thead><tr><th>Argument</th><th>Type</th><th>What</th></tr></thead>\n<tbody>\n")
			for _, a := range t.Args {
				need := ""
				if a.Required {
					need = " <span class=\"badge required\">required</span>"
				}
				fmt.Fprintf(&b, "<tr><td><code>%s</code>%s</td><td>%s</td><td>%s</td></tr>\n", lrinfo.Esc(a.Name), need, lrinfo.Esc(a.Type), text.Inline(a.What))
			}
			b.WriteString("</tbody>\n</table></div>\n")
		}
		if t.Example != "" {
			fmt.Fprintf(&b, "%s%s%s\n", lrinfo.CodeOpen("json"), lrinfo.Esc(t.Example), lrinfo.CodeClose("json"))
		}
		b.WriteString("</div>\n</article>\n")
	}
	return b.String()
}

func stateRows(states []mcpserver.State) string {
	var b strings.Builder
	b.WriteString("<div class=\"tablewrap\"><table>\n<thead><tr><th>State</th><th>Meaning</th></tr></thead>\n<tbody>\n")
	for _, s := range states {
		fmt.Fprintf(&b, "<tr id=\"state-%s\" data-kind=\"State\" data-name=\"%s\"><td><code>%s</code></td><td>%s</td></tr>\n",
			lrinfo.Esc(s.Name), lrinfo.Esc(s.Name), lrinfo.Esc(s.Name), text.Inline(s.Meaning))
	}
	b.WriteString("</tbody>\n</table></div>\n")
	return b.String()
}

func messageCards(msgs []events.Message, dir string) string {
	kind, flow := "Event", "Looprail writes it to stdout"
	if dir == "reply" {
		kind, flow = "Reply", "you write it to stdin"
	}
	var b strings.Builder
	var names, whats []string
	for _, m := range msgs {
		if m.Direction == dir {
			names, whats = append(names, m.Name), append(whats, m.When)
		}
	}
	b.WriteString(index(dir+"-", names, whats))
	for _, m := range msgs {
		if m.Direction != dir {
			continue
		}
		fmt.Fprintf(&b, "<article class=\"card\" id=\"%s-%s\" data-kind=\"%s\" data-name=\"%s\">\n<header><h3>%s</h3><span class=\"also\">%s</span><span class=\"badge %s\">%s</span></header>\n<div class=\"body\">\n<p>%s</p>\n",
			dir, lrinfo.Esc(m.Name), kind, lrinfo.Esc(m.Name), lrinfo.Esc(m.Name), flow, dir, kind, text.Inline(m.When))
		fmt.Fprintf(&b, "%s%s%s\n", lrinfo.CodeOpen("json"), lrinfo.Esc(m.Example), lrinfo.CodeClose("json"))
		fields := "fields"
		if len(m.Fields) == 1 {
			fields = "field"
		}
		fmt.Fprintf(&b, "<details class=\"fields\"><summary>%d %s</summary>\n", len(m.Fields), fields)
		b.WriteString("<div class=\"tablewrap\"><table>\n<thead><tr><th>Field</th><th>Type</th><th>What</th></tr></thead>\n<tbody>\n")
		for _, f := range m.Fields {
			fmt.Fprintf(&b, "<tr><td><code>%s</code></td><td>%s</td><td>%s</td></tr>\n", lrinfo.Esc(f.Name), lrinfo.Esc(f.Type), text.Inline(f.Description))
		}
		b.WriteString("</tbody>\n</table></div>\n</details>\n</div>\n</article>\n")
	}
	return b.String()
}

func stripTitle(s string) string {
	for strings.HasPrefix(s, "<!--") || strings.HasPrefix(s, "\n") {
		_, s, _ = strings.Cut(s, "\n")
	}
	if !strings.HasPrefix(s, "# ") {
		return s
	}
	_, rest, _ := strings.Cut(s, "\n")
	return rest
}

func filled(path string, parts ...string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := string(b)
	if len(parts)%2 != 0 {
		return nil, fmt.Errorf("fill %s: odd parts", path)
	}
	for i := 0; i < len(parts); i += 2 {
		begin := "<!-- BEGIN generated " + parts[i] + " -->\n"
		end := "<!-- END generated " + parts[i] + " -->"
		head, rest, ok := strings.Cut(s, begin)
		if !ok {
			return nil, fmt.Errorf("%s has no %q marker", path, strings.TrimSpace(begin))
		}
		_, tail, ok := strings.Cut(rest, end)
		if !ok {
			return nil, fmt.Errorf("%s has no %q marker", path, end)
		}
		s = head + begin + parts[i+1] + end + tail
	}
	return []byte(s), nil
}

func eventsTable(msgs []events.Message, dir string) string {
	var b strings.Builder
	b.WriteString("| Name | When |\n| --- | --- |\n")
	for _, m := range msgs {
		if m.Direction != dir {
			continue
		}
		fmt.Fprintf(&b, "| `%s` | %s |\n", m.Name, oneLine(m.When))
	}
	b.WriteString("\n")
	for _, m := range msgs {
		if m.Direction != dir {
			continue
		}
		fmt.Fprintf(&b, "### `%s`\n\n%s\n\n```json\n%s\n```\n\n| Field | Type | What |\n| --- | --- | --- |\n", m.Name, m.When, m.Example)
		for _, f := range m.Fields {
			fmt.Fprintf(&b, "| `%s` | %s | %s |\n", f.Name, f.Type, f.Description)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func toolsTable(tools []mcpserver.Tool) string {
	var b strings.Builder
	b.WriteString("| Tool | Arguments | Does |\n| --- | --- | --- |\n")
	for _, t := range tools {
		args := "none"
		if len(t.Args) > 0 {
			names := make([]string, len(t.Args))
			for i, a := range t.Args {
				names[i] = a.Name
			}
			args = "`" + strings.Join(names, "`, `") + "`"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", t.Name, args, oneLine(t.Description))
	}
	b.WriteString("\n")
	for _, t := range tools {
		fmt.Fprintf(&b, "### `%s`\n\n", t.Name)
		if oneLine(t.Description) != t.Description {
			fmt.Fprintf(&b, "%s\n\n", t.Description)
		}
		if len(t.Args) > 0 {
			b.WriteString("| Argument | Required | Type | What |\n| --- | --- | --- | --- |\n")
			for _, a := range t.Args {
				req := "no"
				if a.Required {
					req = "yes"
				}
				fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", a.Name, req, a.Type, a.What)
			}
			b.WriteString("\n")
		}
		if t.Example != "" {
			fmt.Fprintf(&b, "```json\n%s\n```\n\n", t.Example)
		}
	}
	return b.String()
}

func statesTable(states []mcpserver.State) string {
	var b strings.Builder
	b.WriteString("| State | Meaning |\n| --- | --- |\n")
	for _, s := range states {
		fmt.Fprintf(&b, "| `%s` | %s |\n", s.Name, s.Meaning)
	}
	b.WriteString("\n")
	return b.String()
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if i := strings.Index(s, ". "); i > 0 && i < 180 {
		return s[:i+1]
	}
	return s
}

func put(path string, data []byte) error {
	old, err := os.ReadFile(path)
	if err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err := os.MkdirAll(dirOf(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	fmt.Println("wrote", path)
	return nil
}

func dirOf(path string) string {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return "."
	}
	return path[:i]
}
