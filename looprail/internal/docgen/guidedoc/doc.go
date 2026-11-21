// Package guidedoc writes the human-readable protocol and MCP pages, the
// tables of the telemetry page, and the interactive looprail guide, from the
// code that speaks them.
package guidedoc

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/SkyG-Org/LoopRail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/LoopRail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/front/std"
	"github.com/SkyG-Org/LoopRail/looprail/lrinfo"
)

const (
	protocolFile = "PROTOCOL.md"
	mcpFile      = "MCP.md"
	telemetryMD  = "../docs/telemetry.md"
	pageFile     = "../docs/looprail.html"
	installFile  = "../docs/looprail-install.md"
	iconFile     = "../assets/looprails.jpg"
	assetsDir    = "../assets"
)

// Write regenerates the protocol, MCP and telemetry tables and the
// interactive guide.
// Run it from the module root, looprail/.
func Write() error {
	files, err := Files()
	if err != nil {
		return err
	}
	for path, data := range files {
		if err := put(path, data); err != nil {
			return err
		}
	}
	return nil
}

// Files is what Write would write, keyed by the path relative to the module root, looprail/:
// the protocol, MCP and telemetry pages, and the interactive page.
func Files() (map[string][]byte, error) {
	g, err := build()
	if err != nil {
		return nil, err
	}
	return map[string][]byte{protocolFile: g.protocol, mcpFile: g.mcp, telemetryMD: g.telemetry, pageFile: g.page}, nil
}

// WritePage regenerates only the interactive looprail guide, docs/looprail.html.
// Run it from the module root, looprail/.
func WritePage() error {
	g, err := build()
	if err != nil {
		return err
	}
	return put(pageFile, g.page)
}

// generated is what build makes: the filled Markdown files and the page.
type generated struct {
	protocol, mcp, telemetry, page []byte
}

func build() (generated, error) {
	var g generated
	proto, err := std.Protocol()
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
	g.page, err = pageBytes(proto, tools, g)
	return g, err
}

// files is where each Markdown file sits on the page, so a link between them
// becomes an anchor. Each page of the spec is a section of the format.
var files = func() map[string]lrinfo.File {
	out := map[string]lrinfo.File{
		"README.md":           {Home: "summary"},
		"quickstart.md":       {Home: "your-first-looprail"},
		"glossary.md":         {Home: "glossary"},
		"examples.md":         {Home: "the-tidy-example"},
		"running.md":          {Home: "ways-to-run-one"},
		"cli.md":              {Home: "commands"},
		"run-folder.md":       {Home: "the-runs-folder"},
		"looprail-install.md": {Home: "install", Prefix: "install-"},
		"telemetry.md":        {Home: "usage-telemetry", Prefix: "telemetry-"},
		"MCP.md":              {Home: "mcp", Prefix: "mcp-"},
		"PROTOCOL.md":         {Home: "protocol", Prefix: "protocol-"},
	}
	for _, p := range specdoc.List() {
		home := "format-" + lrinfo.Slug(p.Title)
		if p.Name == specdoc.IndexName {
			home = "format"
		}
		out["spec/"+p.Path] = lrinfo.File{Home: home, Prefix: "format-"}
	}
	return out
}()

// usageFiles are the hand-written guides whose sections the page shows.
var usageFiles = []string{
	"../README.md", "../docs/quickstart.md", "../docs/glossary.md", "../docs/examples.md",
	"../docs/running.md", "../docs/run-folder.md", "../docs/cli.md",
}

// usageGroups places the sections of usageFiles in the page's contents, under
// "User guide". A section that is neither here nor in usageLeftOut fails the
// build of the page.
var usageGroups = []lrinfo.Nav{
	{Label: "Overview", Sub: []lrinfo.Nav{
		{ID: "summary"}, {ID: "install"}, {ID: "your-first-looprail"}, {ID: "the-same-run-from-a-program"},
		{ID: "how-a-looprail-runs"}, {ID: "glossary"},
	}},
	{Label: "Examples", Sub: []lrinfo.Nav{{ID: "the-tidy-example"}, {ID: "the-implement-and-review-example"}}},
	{Label: "Running a looprail", Sub: []lrinfo.Nav{
		{ID: "ways-to-run-one"}, {ID: "in-a-terminal"}, {ID: "in-a-browser"}, {ID: "from-an-agent"},
		{ID: "limits-across-runs"}, {ID: "agent-steps-during-a-run"},
	}},
	{Label: "Common patterns and failures", Sub: []lrinfo.Nav{{ID: "answering-a-failure"}, {ID: "changing-a-step-for-one-run"}}},
	{Label: "The run folder", Sub: []lrinfo.Nav{
		{ID: "the-runs-folder"}, {ID: "what-a-run-folder-holds"}, {ID: "the-logs"}, {ID: "checkpoints"},
		{ID: "listing-and-resuming-runs"}, {ID: "watching-a-run"}, {ID: "runs-whose-process-died"},
	}},
	{Label: "Command line", Sub: []lrinfo.Nav{
		{ID: "commands"}, {ID: "arguments-of-run"}, {ID: "exit-codes"}, {ID: "validate"}, {ID: "list"},
		{ID: "doctor"}, {ID: "render"}, {ID: "spec"}, {ID: "version"},
	}},
}

// specGroup is the group of the contents a section of the format goes in,
// under "Specification". The load rules and the proposals start folded.
func specGroup(id string) lrinfo.Nav {
	switch {
	case id == "format-load-rules" || strings.HasPrefix(id, "format-rules-for-"):
		return lrinfo.Nav{Label: "Load rules", Closed: true}
	case id == "format-proposals" || strings.HasPrefix(id, "format-lrp-"):
		return lrinfo.Nav{Label: "Proposals", Closed: true}
	case id == "format-changelog":
		return lrinfo.Nav{Label: "Changelog"}
	}
	return lrinfo.Nav{Label: "Looprail file format"}
}

// starts are the banner's links, the first one the main one.
var starts = []lrinfo.Link{
	{Label: "Quickstart", Href: "#your-first-looprail"},
	{Label: "Install", Href: "#install"},
	{Label: "Glossary", Href: "#glossary"},
	{Label: "Examples", Href: "#the-tidy-example"},
	{Label: "MCP tools", Href: "#mcp-tools"},
	{Label: "Stdio protocol", Href: "#protocol"},
}

// shortcuts are the top bar's links, one click from anywhere on the page.
var shortcuts = []lrinfo.Link{
	{Label: "Quickstart", Href: "#your-first-looprail"},
	{Label: "Glossary", Href: "#glossary"},
}

// usageLeftOut are the README sections that list files a reader of the page
// does not have.
var usageLeftOut = map[string]bool{"getting-started": true, "docs": true, "working-on-this-repo": true}

func pageBytes(proto []std.Message, tools []mcpserver.Tool, g generated) ([]byte, error) {
	install, err := os.ReadFile(installFile)
	if err != nil {
		return nil, err
	}
	format, err := specdoc.All()
	if err != nil {
		return nil, err
	}
	pictures, err := drawings()
	if err != nil {
		return nil, err
	}

	var usageBlocks []lrinfo.Block
	byID := map[string]lrinfo.Block{}
	for _, path := range usageFiles {
		usage, err := os.ReadFile(path)
		if err != nil {
			return nil, err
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
	installHTML, installNav := lrinfo.MD{Files: files, Prefix: "install-", Demote: 1, Pictures: pictures}.HTML(stripTitle(string(install)))
	byID["install"] = lrinfo.Block{ID: "install", Title: "Install", HTML: installHTML, Sub: installNav}

	guide := lrinfo.Nav{Label: "User guide"}
	var blocks []lrinfo.Block
	placed := map[string]bool{}
	for _, g := range usageGroups {
		group := lrinfo.Nav{Label: g.Label, Closed: g.Closed}
		for _, e := range g.Sub {
			b, ok := byID[e.ID]
			if !ok {
				return nil, fmt.Errorf("the page's contents name %q, and no guide has a section with that anchor", e.ID)
			}
			placed[e.ID] = true
			blocks = append(blocks, b)
			group.Sub = append(group.Sub, lrinfo.Nav{ID: b.ID, Label: b.Title})
		}
		guide.Sub = append(guide.Sub, group)
	}
	for _, b := range usageBlocks {
		if !placed[b.ID] && !usageLeftOut[b.ID] {
			return nil, fmt.Errorf("the guides' section %q is not in the page's contents (usageGroups in internal/docgen/guidedoc)", b.Title)
		}
	}
	reference := lrinfo.Nav{Label: "Specification"}
	add := func(group lrinfo.Nav, sections []lrinfo.Block) {
		for _, b := range sections {
			group.Sub = append(group.Sub, lrinfo.Nav{ID: b.ID, Label: b.Title})
		}
		reference.Sub = append(reference.Sub, group)
		blocks = append(blocks, sections...)
	}

	telemetryIntro, telemetryBlocks := lrinfo.MD{Files: files, Prefix: "telemetry-", Pictures: pictures}.Sections(stripTitle(string(g.telemetry)))
	add(lrinfo.Nav{Label: "Telemetry"}, append([]lrinfo.Block{{ID: "usage-telemetry", Title: "Usage telemetry", HTML: telemetryIntro}}, telemetryBlocks...))

	formatMD := lrinfo.MD{Files: files, Prefix: "format-", Pictures: pictures}
	formatIntro, formatBlocks := formatMD.Sections(stripTitle(string(format)))
	formatBlocks = append([]lrinfo.Block{{ID: "format", Title: "The format", HTML: formatIntro}}, formatBlocks...)
	seen := map[string]bool{}
	for start := 0; start < len(formatBlocks); {
		group := specGroup(formatBlocks[start].ID)
		if seen[group.Label] {
			return nil, fmt.Errorf("the format's section %q is in the group %q, apart from the rest of it (specGroup in internal/docgen/guidedoc)", formatBlocks[start].Title, group.Label)
		}
		seen[group.Label] = true
		end := start + 1
		for end < len(formatBlocks) && specGroup(formatBlocks[end].ID).Label == group.Label {
			end++
		}
		add(group, formatBlocks[start:end])
		start = end
	}

	mcpMD := lrinfo.MD{Files: files, Prefix: "mcp-", Pictures: pictures, Slots: map[string]string{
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
	add(lrinfo.Nav{Label: "MCP server"}, append([]lrinfo.Block{{ID: "mcp", Title: "The MCP server", HTML: mcpIntro}}, mcpBlocks...))

	protoMD := lrinfo.MD{Files: files, Prefix: "protocol-", Pictures: pictures, Slots: map[string]string{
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
	add(lrinfo.Nav{Label: "Stdio protocol"}, append([]lrinfo.Block{{ID: "protocol", Title: "The stdio protocol", HTML: protoIntro}}, protoBlocks...))

	picture, err := os.ReadFile(iconFile)
	if err != nil {
		return nil, err
	}
	icon, err := lrinfo.Icon(picture)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", iconFile, err)
	}
	large, err := lrinfo.Picture(picture, 480)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", iconFile, err)
	}
	ids := map[string]bool{}
	for _, b := range blocks {
		ids[b.ID] = true
	}
	for _, l := range append(slices.Clone(starts), shortcuts...) {
		if !ids[strings.TrimPrefix(l.Href, "#")] {
			return nil, fmt.Errorf("the page's banner links to %q, and the page has no section with that anchor", l.Href)
		}
	}
	page := lrinfo.Page(lrinfo.Doc{
		Title:   "LoopRail guide",
		Brand:   "LoopRail",
		Lead:    lead,
		Icon:    icon,
		Favicon: render.Favicon,
		Picture: large,
		Starts:  starts,
		Links:   shortcuts,
		Nav:     []lrinfo.Nav{guide, reference},
		Blocks:  blocks,
	})
	if err := checkAnchors(page); err != nil {
		return nil, err
	}
	return []byte(page), nil
}

// lead is the banner's first words, the opening of README.md's Summary.
const lead = "Tired of agents skipping steps, babysitting CI, or ignoring failed checks? LoopRail is for you: a file of steps that a runner executes in order, enforcing every check and resuming where it stopped."

// drawings are the SVG files in assets/, by their path from the repo's root,
// as assets/needs-graph.svg, for the page to show inline.
func drawings() (map[string]string, error) {
	paths, err := filepath.Glob(filepath.Join(assetsDir, "*.svg"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(strings.TrimSpace(string(data)), "<svg ") {
			return nil, fmt.Errorf("%s does not start with <svg, so the page cannot show it inline", p)
		}
		out["assets/"+filepath.Base(p)] = string(data)
	}
	return out, nil
}

var (
	hrefRE = regexp.MustCompile(`href="#([^"]+)"`)
	idRE   = regexp.MustCompile(`id="([^"]+)"`)
)

// checkAnchors fails on a link of the page to an anchor it does not have,
// and on two elements that share an id, as two headings of one name would.
func checkAnchors(page string) error {
	ids := map[string]bool{}
	for _, m := range idRE.FindAllStringSubmatch(page, -1) {
		if ids[m[1]] {
			return fmt.Errorf("the page has two elements with the id %q; rename a heading", m[1])
		}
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
			b.WriteString(lrinfo.TableWrap + "<table>\n<thead><tr><th>Argument</th><th>Type</th><th>What</th></tr></thead>\n<tbody>\n")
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
			fmt.Fprintf(&b, "<pre><code class=\"language-json\">%s</code></pre>\n", lrinfo.Esc(t.Example))
		}
		b.WriteString("</div>\n</article>\n")
	}
	return b.String()
}

func stateRows(states []mcpserver.State) string {
	var b strings.Builder
	b.WriteString(lrinfo.TableWrap + "<table>\n<thead><tr><th>State</th><th>Meaning</th></tr></thead>\n<tbody>\n")
	for _, s := range states {
		fmt.Fprintf(&b, "<tr id=\"state-%s\" data-kind=\"State\" data-name=\"%s\"><td><code>%s</code></td><td>%s</td></tr>\n",
			lrinfo.Esc(s.Name), lrinfo.Esc(s.Name), lrinfo.Esc(s.Name), text.Inline(s.Meaning))
	}
	b.WriteString("</tbody>\n</table></div>\n")
	return b.String()
}

func messageCards(msgs []std.Message, dir string) string {
	kind, flow := "Event", "LoopRail writes it to stdout"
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
		fmt.Fprintf(&b, "<pre><code class=\"language-json\">%s</code></pre>\n", lrinfo.Esc(m.Example))
		b.WriteString("<details class=\"fields\"><summary>Fields</summary>\n" + lrinfo.TableWrap + "<table>\n<thead><tr><th>Field</th><th>Type</th><th>What</th></tr></thead>\n<tbody>\n")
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

func eventsTable(msgs []std.Message, dir string) string {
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
		fmt.Fprintf(&b, "### `%s`\n\n%s\n\n", t.Name, t.Description)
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
