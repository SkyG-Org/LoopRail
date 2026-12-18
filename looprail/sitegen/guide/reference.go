package guide

import (
	"bytes"
	"embed"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"text/template"

	"github.com/SkyG-Org/Looprail/looprail/internal/cli"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

// The reference sections are Markdown first, from the templates of pages/
// and the code that speaks each interface, then HTML. Their links are
// written as from docs/reference/, where the pages once were, so files
// resolves them as it resolves the guides'.

//go:embed pages
var pagesFS embed.FS

var templates = template.Must(template.New("").Funcs(template.FuncMap{"cell": cell}).ParseFS(pagesFS, "pages/*.md.tmpl"))

func fill(name string, data any) (string, error) {
	var b bytes.Buffer
	if err := templates.ExecuteTemplate(&b, name, data); err != nil {
		return "", fmt.Errorf("guide: %s: %w", name, err)
	}
	return tidy(b.String()), nil
}

var blankLines = regexp.MustCompile(`\n{3,}`)

// tidy leaves one blank line between blocks and one newline at the end, so
// a template need not mind its whitespace.
func tidy(s string) string {
	return strings.TrimSpace(blankLines.ReplaceAllString(s, "\n\n")) + "\n"
}

// cell makes a text fit in one table cell.
func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\n", " "), "|", `\|`)
}

// messagePath is where a line's page sits under docs/reference/, which a
// link to it names.
func messagePath(m events.Message) string {
	if m.Direction == events.DirReply {
		return "protocol/replies/" + m.Name + ".md"
	}
	return "protocol/events/" + m.Name + ".md"
}

// commandSlug is the file name of a command's page without .md: its words
// joined by -, as runs-resume.
func commandSlug(name string) string { return strings.ReplaceAll(name, " ", "-") }

// commandPath is where a command's page sits under docs/reference/.
func commandPath(name string) string { return "cli/" + commandSlug(name) + ".md" }

// commandID is the anchor of a command's section.
func commandID(name string) string { return "command-" + commandSlug(name) }

type link struct{ Label, Href string }

// seeAlso are the pages that cover a command beyond its own section, by
// command, each relative to docs/reference/cli/. A command with none takes
// its parent's, as runs resume would take runs', and one with neither fails
// the build.
var seeAlso = map[string][]link{
	"run":                {{"Running a looprail", "../../../site/mds/running.md"}, {"Run control", "../../../site/mds/run-control.md"}, {"Running unattended", "../../../site/mds/run-control.md#running-unattended"}, {"The Nix dev shell", "../../../site/mds/nix-shell.md"}},
	"runs":               {{"Listing and resuming runs", "../../../site/mds/run-folder.md#listing-and-resuming-runs"}},
	"runs resume":        {{"Listing and resuming runs", "../../../site/mds/run-folder.md#listing-and-resuming-runs"}, {"Checkpoints", "../../../site/mds/run-folder.md#checkpoints"}},
	"runs status":        {{"Watching a run", "../../../site/mds/run-folder.md#watching-a-run"}},
	"runs answer":        {{"Answering from another terminal", "../../../site/mds/run-control.md#answering-from-another-terminal"}, {"Agent questions", "../../../site/mds/agent-questions.md"}},
	"runs signal":        {{"Signalling a wait step", "../../../site/mds/run-control.md#signalling-a-wait-step"}, {"Waiting for a signal", "../../LRPS/kinds/wait.md#waiting-for-a-signal"}},
	"runs ask":           {{"Asking it a question", "../../../site/mds/operator.md#asking-it-a-question"}},
	"runs reflect":       {{"Self-reflect", "../../../site/mds/operator.md#self-reflect"}},
	"list":               {{"Starting a run from the list", "../../../site/mds/list.md"}, {"Ways to run one", "../../../site/mds/running.md#ways-to-run-one"}},
	"validate":           {{"Changing a step for one run", "../../../site/mds/run-control.md#changing-a-step-for-one-run"}, {"Load rules", "../../LRPS/rules/README.md"}},
	"render":             {{"The looprail page", "../../../site/mds/looprail-page.md"}},
	"login":              {{"Signing in to agent harnesses", "../../../site/mds/harness-sign-in.md"}, {"Checking with doctor", "../../../site/mds/agent-setup.md#checking-with-doctor"}},
	"doctor":             {{"Checking with doctor", "../../../site/mds/agent-setup.md#checking-with-doctor"}, {"The Nix dev shell", "../../../site/mds/nix-shell.md"}},
	"migrate":            {{"Updating an older file", "../../../site/mds/running.md#updating-an-older-file"}, {"Migrating to 1.0.0", "../../LRPS/migrations/1.0.0.md"}, {"Migrating to 1.1.0", "../../LRPS/migrations/1.1.0.md"}},
	"spec":               {{"The looprail file format", "../../LRPS/README.md"}},
	"install":            {{"Installing looprail", "../../../site/mds/install.md"}},
	"mcp":                {{"From an agent", "../../../site/mds/running.md#from-an-agent"}, {"The MCP server", "../mcp/README.md"}},
	"statusline":         {{"Claude Code", "../../../site/mds/install.md#claude-code"}},
	"hook post-tool-use": {{"Claude Code", "../../../site/mds/install.md#claude-code"}},
	"config":             {{"Configuration", "../../../site/mds/configuration.md"}},
	"completion":         {{"Shell completion", "../../../site/mds/configuration.md#shell-completion"}},
	"telemetry":          {{"Telemetry", "../telemetry.md"}, {"Configuration", "../../../site/mds/configuration.md"}},
	"notify":             {{"Notifications", "../../../site/mds/notifications.md"}, {"Configuration", "../../../site/mds/configuration.md"}},
	"version":            {{"Stable releases", "../../../site/mds/install.md#get-the-binary"}},
	"help":               {{"The MCP server", "../mcp/README.md"}},
}

// seeAlsoOf is the seeAlso of the command name, or of the nearest command it
// is under that has one: runs resume is under runs.
func seeAlsoOf(name string) []link {
	for {
		if links := seeAlso[name]; len(links) > 0 {
			return links
		}
		i := strings.LastIndex(name, " ")
		if i < 0 {
			return nil
		}
		name = name[:i]
	}
}

// commandIndex is a table of the commands per group, in help's order.
func commandIndex(cmds []cli.CommandDoc) string {
	var b strings.Builder
	group := ""
	for _, c := range cmds {
		if c.Group != group {
			group = c.Group
			fmt.Fprintf(&b, "\n## %s\n\n| Command | Does |\n| --- | --- |\n", group)
		}
		fmt.Fprintf(&b, "| [`%s`](%s.md) | %s. |\n", c.Name, commandSlug(c.Name), cell(helpText(c.Summary)))
	}
	return b.String()
}

type commandData struct {
	cli.CommandDoc
	Details                []string
	Arguments, Flags, Exit string
	SeeAlso                []link
}

// commandMarkdown is a command's page, written as from
// docs/reference/cli/, or an error when the command has no page to see also.
func commandMarkdown(c cli.CommandDoc) (string, error) {
	d := commandData{CommandDoc: c, SeeAlso: seeAlsoOf(c.Name)}
	if len(d.SeeAlso) == 0 {
		return "", fmt.Errorf("the command %s has no pages to see also: add it to seeAlso in sitegen/guide/reference.go", c.Name)
	}
	d.Summary = helpText(c.Summary)
	for _, s := range c.Details {
		d.Details = append(d.Details, helpText(s))
	}
	d.Arguments, d.Flags, d.Exit = argumentTable(c.Arguments), flagTable(c.Flags), exitTable(c.ExitCodes)
	return fill("command.md.tmpl", d)
}

func argumentTable(args []cli.ArgumentDoc) string {
	if len(args) == 0 {
		return "It takes no arguments.\n"
	}
	var b strings.Builder
	b.WriteString("| Argument | Required | What |\n| --- | --- | --- |\n")
	for _, a := range args {
		name, need, what := a.Name, "no", helpText(a.Description)
		if a.Variadic {
			name += "..."
		}
		if a.Required {
			need = "yes"
		}
		if len(a.Choices) > 0 {
			what += " One of " + codeList(a.Choices, "or") + "."
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", name, need, cell(what))
	}
	return b.String()
}

func flagTable(flags []cli.FlagDoc) string {
	if len(flags) == 0 {
		return "It takes no flags.\n"
	}
	var b strings.Builder
	b.WriteString("| Flag | Value | What | Rules |\n| --- | --- | --- | --- |\n")
	for _, f := range flags {
		what, repeatable := strings.CutSuffix(f.Description, " (repeatable)")
		value := "none"
		switch {
		case f.ValueOptional:
			value = "none, or `=" + f.ValueName + "` in the flag"
		case f.ValueCount > 0:
			value = "`" + strings.Join(f.ValueNames, " ") + "`"
			if def := fmt.Sprint(f.Default); f.Default != nil && def != "" && def != "0" {
				value += ", default `" + def + "`"
			}
		}
		var rules []string
		if repeatable || f.Repeatable {
			rules = append(rules, "Repeatable.")
		}
		if len(f.ConflictsWith) > 0 {
			rules = append(rules, "Not with "+codeList(f.ConflictsWith, "or")+".")
		}
		if len(f.Requires) > 0 {
			rules = append(rules, "Needs "+codeList(f.Requires, "or")+".")
		}
		if f.Deprecated {
			rules = append(rules, "Deprecated.")
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", f.Name, cell(value), cell(sentence(helpText(what))), strings.Join(rules, " "))
	}
	return b.String()
}

func exitTable(exits []cli.ExitDoc) string {
	var b strings.Builder
	b.WriteString("| Exit | Meaning |\n| --- | --- |\n")
	for _, e := range exits {
		fmt.Fprintf(&b, "| %d | %s |\n", e.Code, cell(helpText(e.Meaning)))
	}
	return b.String()
}

// checkCommand fails unless a command's section has a row for each of its
// node's flags and exit codes, and no other.
func checkCommand(c cli.CommandDoc, section string) error {
	flags := map[string]bool{}
	for _, m := range flagRow.FindAllStringSubmatch(section, -1) {
		flags[m[1]] = true
	}
	exits := map[string]bool{}
	for _, m := range exitRow.FindAllStringSubmatch(section, -1) {
		exits[m[1]] = true
	}
	var problems []string
	for _, f := range c.Flags {
		if !flags[f.Name] {
			problems = append(problems, "no row for the flag "+f.Name)
		}
		delete(flags, f.Name)
	}
	for _, e := range c.ExitCodes {
		code := fmt.Sprint(e.Code)
		if !exits[code] {
			problems = append(problems, "no row for the exit code "+code)
		}
		delete(exits, code)
	}
	for f := range flags {
		problems = append(problems, "a row for the flag "+f+", which the command does not take")
	}
	for e := range exits {
		problems = append(problems, "a row for the exit code "+e+", which the command does not exit with")
	}
	if len(problems) > 0 {
		return fmt.Errorf("the section of the command %s does not match its node: %s", c.Name, strings.Join(problems, "; "))
	}
	return nil
}

var (
	flagRow = regexp.MustCompile(`<tr>\s*<td><code>(--[^<]+)</code></td>`)
	exitRow = regexp.MustCompile(`<tr>\s*<td>(\d+)</td>`)
)

// codeList joins names in backticks: a, b or c.
func codeList(names []string, and string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = "`" + n + "`"
	}
	if len(quoted) < 2 {
		return strings.Join(quoted, "")
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " " + and + " " + quoted[len(quoted)-1]
}

// sentence starts s with a capital and ends it with a full stop, as a flag's
// usage, which help prints in lower case, reads in a table.
func sentence(s string) string {
	if s == "" {
		return s
	}
	if s[0] >= 'a' && s[0] <= 'z' {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

var flagWord = regexp.MustCompile(`(^|[\s(])(--[a-z][a-z0-9-]*[a-z0-9])`)

// helpText makes a string of the help Markdown: a < is escaped, so a
// placeholder such as <n> is not read as HTML, and a flag such as --web is
// code.
func helpText(s string) string {
	s = strings.ReplaceAll(s, "<", `\<`)
	return flagWord.ReplaceAllString(s, "$1`$2`")
}

// siblingLink is a link from a page of docs/reference/cli/ to another of
// them, which names no folder.
var siblingLink = regexp.MustCompile(`\]\(([A-Za-z-]+\.md)`)

// inCLI makes the links of a page of docs/reference/cli/ to its siblings
// name the folder, so files tells cli/README.md from the others.
func inCLI(page string) string { return siblingLink.ReplaceAllString(page, "](cli/$1") }

// telemetryMarkdown is the telemetry page: its events with their fields, and
// its error classes, from the structs that encode them.
func telemetryMarkdown() (string, error) {
	events, err := telemetryEventsTable()
	if err != nil {
		return "", err
	}
	return fill("telemetry.md.tmpl", map[string]string{"Events": events, "Errors": telemetryErrorsTable()})
}

// telemetryEventsTable lists the fields every event carries, then each event
// and its own fields.
func telemetryEventsTable() (string, error) {
	var b strings.Builder
	b.WriteString("| Event | Sent when |\n| --- | --- |\n")
	for _, e := range telemetry.Events() {
		fmt.Fprintf(&b, "| `%s` | %s |\n", e.Name, cell(e.When))
	}
	b.WriteString("\nEvery event carries these fields, then its own.\n\n")
	if err := fieldsTable(&b, reflect.TypeFor[telemetry.Envelope]()); err != nil {
		return "", err
	}
	for _, e := range telemetry.Events() {
		fmt.Fprintf(&b, "### `%s`\n\n%s\n\n", e.Name, e.When)
		if err := fieldsTable(&b, e.Type); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func fieldsTable(b *strings.Builder, t reflect.Type) error {
	b.WriteString("| Field | Type | What |\n| --- | --- | --- |\n")
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		desc := f.Tag.Get("desc")
		if name == "" || desc == "" {
			return fmt.Errorf("telemetry field %s.%s needs a json and a desc tag", t.Name(), f.Name)
		}
		fmt.Fprintf(b, "| `%s` | %s | %s |\n", name, fieldType(f.Type), cell(desc))
	}
	b.WriteString("\n")
	return nil
}

func fieldType(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		if t.PkgPath() != "" && t.Name() != "string" {
			return "enum"
		}
		return "string"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "integer"
	case reflect.Bool:
		return "boolean"
	case reflect.Map:
		return "counts by name"
	case reflect.Slice:
		return "list of names"
	}
	return t.Kind().String()
}

func telemetryErrorsTable() string {
	var b strings.Builder
	b.WriteString("| Class | When |\n| --- | --- |\n")
	for _, c := range telemetry.ErrorClasses() {
		fmt.Fprintf(&b, "| `%s` | %s |\n", c.Class, cell(c.When))
	}
	return b.String()
}

// mcpMarkdown is the MCP server's page, its tools and states in slots the
// cards fill.
func mcpMarkdown() (string, error) {
	return fill("mcp.md.tmpl", map[string]string{"Tools": lrinfo.Slot("tools"), "States": lrinfo.Slot("states")})
}

// protocolMarkdown is the stdio protocol's page, its events and replies in
// slots the cards fill.
func protocolMarkdown() (string, error) {
	return fill("protocol.md.tmpl", map[string]string{"Events": lrinfo.Slot("events"), "Replies": lrinfo.Slot("replies")})
}

var plain = md{}

func index(prefix string, names, summaries []string) string {
	var b strings.Builder
	b.WriteString("<div class=\"index\">\n")
	for i, name := range names {
		fmt.Fprintf(&b, "<a href=\"#%s%s\"><code>%s</code><span>%s</span></a>\n", prefix, esc(name), esc(name), esc(summaries[i]))
	}
	b.WriteString("</div>\n")
	return b.String()
}

// prose is a card's summary and its details, as a paragraph and a list.
func prose(summary string, details []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<p>%s</p>\n", plain.inline(summary))
	if len(details) > 0 {
		b.WriteString("<ul>\n")
		for _, d := range details {
			fmt.Fprintf(&b, "<li>%s</li>\n", plain.inline(d))
		}
		b.WriteString("</ul>\n")
	}
	return b.String()
}

func toolCards(tools []mcpserver.Tool) string {
	var b strings.Builder
	names, summaries := make([]string, len(tools)), make([]string, len(tools))
	for i, t := range tools {
		names[i], summaries[i] = t.Name, t.Summary
	}
	b.WriteString(index("tool-", names, summaries))
	for _, t := range tools {
		fmt.Fprintf(&b, "<article class=\"card\" id=\"tool-%s\" data-kind=\"MCP tool\" data-name=\"%s\">\n<header><h3>%s</h3><span class=\"badge mcp\">MCP tool</span></header>\n<div class=\"body\">\n%s",
			esc(t.Name), esc(t.Name), esc(t.Name), prose(t.Summary, t.Details))
		if len(t.Args) == 0 {
			b.WriteString("<p class=\"note\">Takes no arguments.</p>\n")
		} else {
			b.WriteString("<div class=\"tablewrap\"><table>\n<thead><tr><th>Argument</th><th>Type</th><th>What</th></tr></thead>\n<tbody>\n")
			for _, a := range t.Args {
				need := ""
				if a.Required {
					need = " <span class=\"badge required\">required</span>"
				}
				fmt.Fprintf(&b, "<tr><td><code>%s</code>%s</td><td>%s</td><td>%s</td></tr>\n", esc(a.Name), need, esc(a.Type), plain.inline(a.What))
			}
			b.WriteString("</tbody>\n</table></div>\n")
		}
		if t.Example != "" {
			fmt.Fprintf(&b, "%s%s%s\n", lrinfo.CodeOpen("json"), esc(t.Example), lrinfo.CodeClose("json"))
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
			esc(s.Name), esc(s.Name), esc(s.Name), plain.inline(s.Meaning))
	}
	b.WriteString("</tbody>\n</table></div>\n")
	return b.String()
}

func messageCards(msgs []events.Message, dir string) string {
	kind, flow := "Event", "Looprail writes it to stdout"
	if dir == events.DirReply {
		kind, flow = "Reply", "you write it to stdin"
	}
	var b strings.Builder
	var names, summaries []string
	for _, m := range msgs {
		if m.Direction == dir {
			names, summaries = append(names, m.Name), append(summaries, m.Summary)
		}
	}
	b.WriteString(index(dir+"-", names, summaries))
	for _, m := range msgs {
		if m.Direction != dir {
			continue
		}
		fmt.Fprintf(&b, "<article class=\"card\" id=\"%s-%s\" data-kind=\"%s\" data-name=\"%s\">\n<header><h3>%s</h3><span class=\"also\">%s</span><span class=\"badge %s\">%s</span></header>\n<div class=\"body\">\n%s",
			dir, esc(m.Name), kind, esc(m.Name), esc(m.Name), flow, dir, kind, prose(m.Summary, m.Details))
		fmt.Fprintf(&b, "%s%s%s\n", lrinfo.CodeOpen("json"), esc(m.Example), lrinfo.CodeClose("json"))
		fields := "fields"
		if len(m.Fields) == 1 {
			fields = "field"
		}
		fmt.Fprintf(&b, "<details class=\"fields\"><summary>%d %s</summary>\n", len(m.Fields), fields)
		b.WriteString("<div class=\"tablewrap\"><table>\n<thead><tr><th>Field</th><th>Type</th><th>What</th></tr></thead>\n<tbody>\n")
		for _, f := range m.Fields {
			fmt.Fprintf(&b, "<tr><td><code>%s</code></td><td>%s</td><td>%s</td></tr>\n", esc(f.Name), esc(f.Type), plain.inline(f.Description))
		}
		b.WriteString("</tbody>\n</table></div>\n</details>\n</div>\n</article>\n")
	}
	return b.String()
}
