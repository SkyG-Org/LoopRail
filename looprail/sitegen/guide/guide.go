// Package guide builds the body of the site's spec page, guide/index.html,
// which site/templates/guide/body.html shows as {{.Guide}}. It renders the
// page on every build, from the code and from the hand-written guides read
// in place:
//
//   - the file format, its load rules, its kinds, the proposals, the
//     migration guides and the changelog, from specdoc.All;
//   - the command line, from cli.HelpDocument; the MCP server, from
//     mcpserver.Catalog; the stdio protocol, from events.Protocol; and
//     telemetry, from internal/telemetry, each through its template in
//     pages/;
//   - the pages of docs/guide/ that splitGuides and wholeGuides name.
//
// A link between them becomes the anchor of its target on the page. The
// build fails on a link to a Markdown file the page does not hold, on an
// in-page link with no anchor, on a section of a guide that is in no group
// of the contents, on a page of docs/guide/ the page neither shows nor
// leaves to the docs page, and on a command's section that does not match
// its node's flags and exit codes.
package guide

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/cli"
	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
)

// Body is the spec page's body. The site's build colours its
// <pre><code class="language-x"> blocks. It reads the guides of the
// checkout it runs in, the first folder up from the working folder that
// holds docs/guide/ and looprail/go.mod.
func Body() (template.HTML, error) {
	root, err := checkout()
	if err != nil {
		return "", err
	}
	src, err := load(root)
	if err != nil {
		return "", err
	}
	body, err := page(src)
	return template.HTML(body), err
}

func checkout() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		guides, errGuides := os.Stat(filepath.Join(dir, "docs", "guide"))
		_, errMod := os.Stat(filepath.Join(dir, "looprail", "go.mod"))
		if errGuides == nil && guides.IsDir() && errMod == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("guide: no folder above the working folder holds docs/guide and looprail/go.mod: build the site inside a checkout")
		}
		dir = parent
	}
}

// sources are what the page is made of, read once.
type sources struct {
	// guides are the pages of docs/guide/, by file name.
	guides map[string]string
	// pictures are the SVG diagrams of assets/diagrams/ the guides draw, by
	// file name.
	pictures map[string]string
	// format is the spec, as looprail spec --all prints it.
	format string
	tools  []mcpserver.Tool
	states []mcpserver.State
	proto  []events.Message
	cmds   []cli.CommandDoc
}

func load(root string) (sources, error) {
	s := sources{guides: map[string]string{}, pictures: map[string]string{}, states: mcpserver.States()}
	var err error
	if s.guides, err = readAll(filepath.Join(root, "docs", "guide"), ".md"); err != nil {
		return s, err
	}
	if s.pictures, err = readAll(filepath.Join(root, "assets", "diagrams"), ".svg"); err != nil {
		return s, err
	}
	for name, svg := range s.pictures {
		if i := strings.Index(svg, "<svg "); i >= 0 {
			s.pictures[name] = svg[i:]
		}
	}
	format, err := specdoc.All()
	if err != nil {
		return s, err
	}
	s.format = string(format)
	if s.tools, err = mcpserver.Catalog(); err != nil {
		return s, err
	}
	if s.proto, err = events.Protocol(); err != nil {
		return s, err
	}
	help, err := cli.HelpDocument(context.Background())
	if err != nil {
		return s, err
	}
	s.cmds = help.Commands
	return s, nil
}

// readAll reads every file of dir whose name ends in ext, by name.
func readAll(dir, ext string) (map[string]string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*"+ext))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("guide: %s holds no %s file", dir, ext)
	}
	out := map[string]string{}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		out[filepath.Base(path)] = string(b)
	}
	return out, nil
}

// guidesDir is where the guides are, as an error names them.
const guidesDir = "docs/guide/"

// splitGuides are the guides whose "## " sections are sections of the page,
// each with the anchor of its heading. The text above the first, which says
// what the guide's page covers, is left out.
var splitGuides = []string{"running.md", "run-control.md", "web-server.md", "operator.md", "run-folder.md"}

// wholeGuides are the guides the page shows as one section each, their
// headings one level down and their anchors after id and a dash.
var wholeGuides = []struct{ file, id, title string }{
	{"glossary.md", "glossary", "Glossary"},
	{"agent-setup.md", "agent-setup", "Setting up agents"},
	{"configuration.md", "configuration", "Configuration"},
	{"agent-questions.md", "agent-questions", "Agent questions"},
	{"notifications.md", "notifications", "Notifications"},
	{"list.md", "run-from-list", "Starting a run from the list"},
	{"examples.md", "examples", "Worked examples"},
	{"nix-shell.md", "nix-shell", "The Nix dev shell"},
	{"looprail-page.md", "looprail-page", "The looprail page"},
	{"simple-page.md", "simple-page", "The simple page"},
	{"state-view.md", "state-view", "The State view"},
}

// onDocs are the guides the docs page shows, not this one, by file name, with
// their anchors there. A link to one goes to the docs page.
var onDocs = map[string]file{
	"quickstart.md":       {home: "quickstart", prefix: "quickstart-", page: "../docs/"},
	"looprail-install.md": {home: "install", prefix: "install-", page: "../docs/"},
}

// groups place the sections of the guides in the page's contents. A section
// that is in no group fails the build. The command line's group, built from
// its reference, follows them.
var groups = []nav{
	{label: "Overview", sub: []nav{{id: "glossary"}, {id: "agent-setup"}, {id: "configuration"}}},
	{label: "Running a looprail", sub: []nav{
		{id: "ways-to-run-one"}, {id: "updating-an-older-file"}, {id: "confirming-a-new-run"}, {id: "run-from-list"}, {id: "in-a-terminal"}, {id: "in-a-browser"}, {id: "looprail-page"}, {id: "simple-page"}, {id: "state-view"}, {id: "leaving-a-run"}, {id: "from-an-agent"}, {id: "desktop-notifications"},
		{id: "nix-shell"}, {id: "running-unattended"}, {id: "answering-from-another-terminal"}, {id: "limits-across-runs"}, {id: "agent-steps-during-a-run"}, {id: "agent-questions"}, {id: "notifications"},
	}},
	{label: "The --web server", sub: []nav{{id: "routes"}, {id: "before-the-file-loads"}, {id: "the-operators-replies-and-content"}}},
	{label: "Common patterns and failures", sub: []nav{{id: "examples"}, {id: "answering-a-failure"}, {id: "changing-a-step-for-one-run"}}},
	{label: "The operator", sub: []nav{
		{id: "what-the-operator-is"}, {id: "turning-it-on"}, {id: "what-it-does-on-each-event"}, {id: "the-runs-title"},
		{id: "a-failure-from-question-to-fix-to-retry"}, {id: "asking-you-to-run-a-command"}, {id: "notes-and-stuck-checks"}, {id: "status-updates-and-estimates"}, {id: "asking-it-a-question"},
		{id: "self-reflect"}, {id: "where-each-run-mode-shows-it"}, {id: "its-budget-and-its-slot"}, {id: "its-sessions"},
		{id: "what-it-can-read-and-write"}, {id: "measuring-time-to-resolution"},
	}},
	{label: "The run folder", sub: []nav{
		{id: "the-runs-folder"}, {id: "what-a-run-folder-holds"}, {id: "the-logs"}, {id: "the-runner"}, {id: "the-operator-folder"}, {id: "checkpoints"},
		{id: "listing-and-resuming-runs"}, {id: "watching-a-run"}, {id: "runs-whose-process-died"}, {id: "where-the-temp-folders-go"},
	}},
}

// specGroup is the group of the contents a section of the file format goes
// in: the load rules, and the proposals with the migrations and the
// changelog, fold apart from the format, as most readers want neither.
func specGroup(id string) int {
	switch {
	case id == "format-load-rules" || strings.HasPrefix(id, "format-rules-for-"):
		return 1
	case id == "format-proposals" || strings.HasPrefix(id, "format-lrp-") || strings.HasPrefix(id, "format-migrating-to-") || id == "format-changelog":
		return 2
	}
	return 0
}

// formatSource names the spec in an error.
const formatSource = "the spec, as looprail spec --all prints it"

// pi is the harness the proposals, the migration guides and the changelog
// name as history. The page shows goose in its place.
var pi = regexp.MustCompile(`\bpi(?:-acp)?\b`)

// files is where each Markdown file sits on the page, by the end of its
// path, so a link between them becomes an anchor. A guide split in sections
// has its first section as its home; a whole guide, a reference page and a
// spec page their own section; a tool, an event or a reply its card.
func files(s sources) map[string]file {
	out := map[string]file{
		"running.md":         {home: "ways-to-run-one"},
		"run-control.md":     {home: "answering-a-failure"},
		"web-server.md":      {home: "routes"},
		"operator.md":        {home: "what-the-operator-is"},
		"run-folder.md":      {home: "the-runs-folder"},
		"cli/README.md":      {home: "cli", prefix: "cli-"},
		"mcp/README.md":      {home: "mcp", prefix: "mcp-"},
		"protocol/README.md": {home: "protocol", prefix: "protocol-"},
		"telemetry.md":       {home: "telemetry", prefix: "telemetry-"},
	}
	for name, f := range onDocs {
		out[name] = f
	}
	for _, w := range wholeGuides {
		out[w.file] = file{home: w.id, prefix: w.id + "-"}
	}
	// A tool's page is keyed under mcp/, and a line's under events/ or
	// replies/, which both a link from docs/guide/ and one from the
	// protocol's index end with.
	for _, t := range s.tools {
		out["mcp/"+t.Name+".md"] = file{home: "tool-" + t.Name, prefix: "tool-" + t.Name + "-"}
	}
	for _, m := range s.proto {
		id := m.Direction + "-" + m.Name
		out[strings.TrimPrefix(messagePath(m), "protocol/")] = file{home: id, prefix: id + "-"}
	}
	for _, c := range s.cmds {
		out[commandPath(c.Name)] = file{home: commandID(c.Name), prefix: commandID(c.Name) + "-"}
	}
	// A spec page is keyed under the last folder of its path, LRPS/, which
	// both docs/LRPS/ from README.md and ../LRPS/ from docs/guide/ end with.
	specKey := filepath.Base(specdoc.DirFromRoot) + "/"
	for _, p := range specdoc.List() {
		home := "format-" + slug(p.Title)
		if p.Name == specdoc.IndexName {
			home = "format"
		}
		out[specKey+p.Path] = file{home: home, prefix: "format-"}
	}
	return out
}

// page is the body: the contents with the search, then every section.
func page(s sources) (string, error) {
	links := &links{}
	fs := files(s)
	mdOf := func(source, dir, prefix string, demote int) md {
		return md{source: source, dir: dir, prefix: prefix, demote: demote, files: fs, pictures: s.pictures, links: links}
	}
	var errs []error

	if err := checkGuides(s.guides); err != nil {
		return "", err
	}
	byID := map[string]block{}
	var split []block
	for _, name := range splitGuides {
		_, sections := mdOf(guidesDir+name, guidesDir, "", 0).sections(s.guides[name])
		for _, b := range sections {
			if _, shared := byID[b.id]; shared {
				errs = append(errs, fmt.Errorf("%s%s: the section %q shares its anchor with a section of another guide", guidesDir, name, b.title))
			}
			byID[b.id] = b
		}
		split = append(split, sections...)
	}
	var whole []block
	for _, w := range wholeGuides {
		body, sub := mdOf(guidesDir+w.file, guidesDir, w.id+"-", 1).html(stripTitle(s.guides[w.file]))
		b := block{id: w.id, title: w.title, html: body, sub: sub}
		if _, shared := byID[b.id]; shared {
			errs = append(errs, fmt.Errorf("%s%s: its anchor %s is a section's of another guide", guidesDir, w.file, b.id))
		}
		byID[w.id] = b
		whole = append(whole, b)
	}

	toc := []nav{{part: "Guide"}}
	var blocks []block
	placed := map[string]bool{}
	add := func(label string, group []block) {
		g := nav{label: label, closed: true}
		for _, b := range group {
			g.sub = append(g.sub, nav{id: b.id, label: b.title})
		}
		toc = append(toc, g)
		blocks = append(blocks, group...)
	}
	for _, g := range groups {
		var group []block
		for _, e := range g.sub {
			b, ok := byID[e.id]
			if !ok {
				errs = append(errs, fmt.Errorf("the contents name %q, and no guide has a section with that anchor (groups in sitegen/guide/guide.go)", e.id))
				continue
			}
			placed[e.id] = true
			group = append(group, b)
		}
		add(g.label, group)
	}
	for _, b := range append(split, whole...) {
		if !placed[b.id] {
			errs = append(errs, fmt.Errorf("the guides' section %q, #%s, is in no group of the contents (groups in sitegen/guide/guide.go)", b.title, b.id))
		}
	}

	toc = append(toc, nav{part: "Specification"})
	format := pi.ReplaceAllString(stripTitle(s.format), "goose")
	intro, sections := mdOf(formatSource, "docs/LRPS", "format-", 0).sections(format)
	parts := [3][]block{{{id: "format", title: "The format", html: intro}}}
	for _, b := range sections {
		parts[specGroup(b.id)] = append(parts[specGroup(b.id)], b)
	}
	add("Looprail file format", parts[0])
	add("Load rules", parts[1])
	add("Proposals, migrations and changelog", parts[2])

	toc = append(toc, nav{part: "Reference"})
	cmds, err := commandBlocks(s.cmds, mdOf)
	if err != nil {
		errs = append(errs, err)
	}
	add("Command line", cmds)

	mcpText, err := mcpMarkdown()
	if err != nil {
		return "", err
	}
	mcp := mdOf("sitegen/guide/pages/mcp.md.tmpl", "docs/reference/mcp", "mcp-", 0)
	mcp.slots = map[string]string{"tools": toolCards(s.tools), "states": stateRows(s.states)}
	mcpIntro, mcpBlocks := mcp.sections(stripTitle(mcpText))
	for i := range mcpBlocks {
		if mcpBlocks[i].id == "mcp-tools" {
			for _, t := range s.tools {
				mcpBlocks[i].sub = append(mcpBlocks[i].sub, nav{id: "tool-" + t.Name, label: t.Name})
			}
		}
	}
	add("MCP server", append([]block{{id: "mcp", title: "The MCP server", html: mcpIntro}}, mcpBlocks...))

	protoText, err := protocolMarkdown()
	if err != nil {
		return "", err
	}
	proto := mdOf("sitegen/guide/pages/protocol.md.tmpl", "docs/reference/protocol", "protocol-", 0)
	proto.slots = map[string]string{"events": messageCards(s.proto, events.DirEvent), "replies": messageCards(s.proto, events.DirReply)}
	protoIntro, protoBlocks := proto.sections(stripTitle(protoText))
	for i := range protoBlocks {
		dir := map[string]string{"protocol-events": events.DirEvent, "protocol-replies": events.DirReply}[protoBlocks[i].id]
		for _, m := range s.proto {
			if dir != "" && m.Direction == dir {
				protoBlocks[i].sub = append(protoBlocks[i].sub, nav{id: dir + "-" + m.Name, label: m.Name})
			}
		}
	}
	add("Stdio protocol", append([]block{{id: "protocol", title: "The stdio protocol", html: protoIntro}}, protoBlocks...))

	telemetryText, err := telemetryMarkdown()
	if err != nil {
		return "", err
	}
	body, sub := mdOf("sitegen/guide/pages/telemetry.md.tmpl", "docs/reference", "telemetry-", 1).html(stripTitle(telemetryText))
	add("Telemetry", []block{{id: "telemetry", title: "Telemetry", html: body, sub: sub}})

	if err := errors.Join(errs...); err != nil {
		return "", err
	}
	out := shell(toc, blocks)
	ids := map[string]bool{}
	for _, m := range idRE.FindAllStringSubmatch(out, -1) {
		if ids[m[1]] {
			errs = append(errs, fmt.Errorf("the page has two elements with the id %q", m[1]))
		}
		ids[m[1]] = true
	}
	if err := links.check(ids); err != nil {
		errs = append(errs, err)
	}
	for _, m := range hrefRE.FindAllStringSubmatch(out, -1) {
		if !ids[m[1]] {
			errs = append(errs, fmt.Errorf("the page links to #%s, and it has no such anchor", m[1]))
		}
	}
	return out, errors.Join(errs...)
}

var (
	hrefRE = regexp.MustCompile(`href="#([^"]+)"`)
	idRE   = regexp.MustCompile(`\sid="([^"]+)"`)
)

// checkGuides fails on a page of docs/guide/ that the page neither shows nor
// leaves to the docs page, and on one the page names that is not there.
func checkGuides(guides map[string]string) error {
	shown := map[string]bool{}
	for _, name := range splitGuides {
		shown[name] = true
	}
	for _, w := range wholeGuides {
		shown[w.file] = true
	}
	var errs []error
	for name := range shown {
		if _, ok := guides[name]; !ok {
			errs = append(errs, fmt.Errorf("the page shows %s%s, which is not there", guidesDir, name))
		}
	}
	for name := range guides {
		if _, docs := onDocs[name]; !shown[name] && !docs {
			errs = append(errs, fmt.Errorf("%s%s is on neither the spec page nor the docs page: add it to splitGuides or wholeGuides in sitegen/guide/guide.go", guidesDir, name))
		}
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(errs...)
}

// commandBlocks are the sections of the command line: the index, then a
// section per command, each checked against its node.
func commandBlocks(cmds []cli.CommandDoc, mdOf func(source, dir, prefix string, demote int) md) ([]block, error) {
	index, err := fill("cli.md.tmpl", map[string]string{"Groups": commandIndex(cmds)})
	if err != nil {
		return nil, err
	}
	body, sub := mdOf("sitegen/guide/pages/cli.md.tmpl", "docs/reference/cli", "cli-", 1).html(stripTitle(inCLI(index)))
	out := []block{{id: "cli", title: "Commands", html: body, sub: sub}}
	var errs []error
	for _, c := range cmds {
		text, err := commandMarkdown(c)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		id := commandID(c.Name)
		body, _ := mdOf("looprail help --json "+c.Name, "docs/reference/cli", id+"-", 1).html(stripTitle(inCLI(text)))
		if err := checkCommand(c, body); err != nil {
			errs = append(errs, err)
		}
		out = append(out, block{id: id, title: c.Name, html: body})
	}
	return out, errors.Join(errs...)
}

// stripTitle leaves out a Markdown file's leading comments and blank lines,
// and its "# " title.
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
