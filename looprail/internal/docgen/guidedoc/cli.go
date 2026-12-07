package guidedoc

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/cli"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

// cliFrom is what the command pages are generated from.
const cliFrom = "internal/cli, as looprail help --json prints it"

// commandSlug is the file name of a command's page without .md: its words
// joined by -, as runs-resume.
func commandSlug(name string) string { return strings.ReplaceAll(name, " ", "-") }

// commandPath is where a command's page sits under ReferenceDir.
func commandPath(name string) string { return "cli/" + commandSlug(name) + ".md" }

type link struct{ Label, Href string }

// seeAlso are the pages that cover a command beyond its own page, by
// command, each relative to docs/reference/cli/. A command with none takes
// its parent's, as runs resume would take runs', and one with neither fails
// the generation.
var seeAlso = map[string][]link{
	"run":                {{"Running a looprail", "../../guide/running.md"}, {"Run control", "../../guide/run-control.md"}, {"Running unattended", "../../guide/run-control.md#running-unattended"}, {"The Nix dev shell", "../../guide/nix-shell.md"}},
	"runs":               {{"Listing and resuming runs", "../../guide/run-folder.md#listing-and-resuming-runs"}},
	"runs resume":        {{"Listing and resuming runs", "../../guide/run-folder.md#listing-and-resuming-runs"}, {"Checkpoints", "../../guide/run-folder.md#checkpoints"}},
	"runs status":        {{"Watching a run", "../../guide/run-folder.md#watching-a-run"}},
	"runs answer":        {{"Answering from another terminal", "../../guide/run-control.md#answering-from-another-terminal"}, {"Agent questions", "../../guide/agent-questions.md"}},
	"runs ask":           {{"Asking it a question", "../../guide/operator.md#asking-it-a-question"}},
	"runs reflect":       {{"Self-reflect", "../../guide/operator.md#self-reflect"}},
	"list":               {{"Starting a run from the list", "../../guide/list.md"}, {"Ways to run one", "../../guide/running.md#ways-to-run-one"}},
	"validate":           {{"Changing a step for one run", "../../guide/run-control.md#changing-a-step-for-one-run"}, {"Load rules", "../../LRPS/rules/README.md"}},
	"render":             {{"The looprail page", "../../guide/looprail-page.md"}},
	"doctor":             {{"Checking with doctor", "../../guide/agent-setup.md#checking-with-doctor"}, {"The Nix dev shell", "../../guide/nix-shell.md"}},
	"migrate":            {{"Updating an older file", "../../guide/running.md#updating-an-older-file"}, {"Migrating to 1.0.0", "../../LRPS/migrations/1.0.0.md"}, {"Migrating to 1.1.0", "../../LRPS/migrations/1.1.0.md"}},
	"spec":               {{"The looprail file format", "../../LRPS/README.md"}},
	"install":            {{"Installing looprail", "../../guide/looprail-install.md"}},
	"mcp":                {{"From an agent", "../../guide/running.md#from-an-agent"}, {"The MCP server", "../mcp/README.md"}},
	"statusline":         {{"Claude Code", "../../guide/looprail-install.md#claude-code"}},
	"hook post-tool-use": {{"Claude Code", "../../guide/looprail-install.md#claude-code"}},
	"config":             {{"Configuration", "../../guide/configuration.md"}},
	"completion":         {{"Shell completion", "../../guide/configuration.md#shell-completion"}},
	"telemetry":          {{"Telemetry", "../telemetry.md"}, {"Configuration", "../../guide/configuration.md"}},
	"notify":             {{"Notifications", "../../guide/notifications.md"}, {"Configuration", "../../guide/configuration.md"}},
	"version":            {{"Stable releases", "../../guide/looprail-install.md#stable-releases"}},
	"help":               {{"The MCP server", "../mcp/README.md"}},
}

// seeAlsoOf is the seeAlso of the command name, or of the nearest command
// it is under that has one: runs resume is under runs.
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

// commandPages adds the command index and a page per command to out, by
// their path under ReferenceDir.
func commandPages(cmds []cli.CommandDoc, add func(rel, from, name string, data any)) error {
	var missing []string
	for _, c := range cmds {
		if len(seeAlsoOf(c.Name)) == 0 {
			missing = append(missing, c.Name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("guidedoc: the commands %s have no pages to see also: add them to seeAlso in internal/docgen/guidedoc/cli.go", strings.Join(missing, ", "))
	}
	add("cli/README.md", "internal/docgen/guidedoc/pages/cli.md.tmpl and "+cliFrom, "cli.md.tmpl", map[string]string{"Groups": commandIndex(cmds)})
	for _, c := range cmds {
		add(commandPath(c.Name), cliFrom, "command.md.tmpl", commandPage(c))
	}
	return nil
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

func commandPage(c cli.CommandDoc) commandData {
	d := commandData{CommandDoc: c, SeeAlso: seeAlsoOf(c.Name)}
	d.Summary = helpText(c.Summary)
	for _, s := range c.Details {
		d.Details = append(d.Details, helpText(s))
	}
	d.Arguments, d.Flags, d.Exit = argumentTable(c.Arguments), flagTable(c.Flags), exitTable(c.ExitCodes)
	return d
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

// commandFile is where a command's page sits on the guide page.
func commandFile(name string) lrinfo.File {
	id := "command-" + commandSlug(name)
	return lrinfo.File{Home: id, Prefix: id + "-"}
}

// siblingLink is a link from a page of docs/reference/cli/ to another of
// them, which names no folder.
var siblingLink = regexp.MustCompile(`\]\(([A-Za-z-]+\.md)`)

// commandBlocks are the guide page's sections of the command line: the
// index, then a section per command, each from its reference page.
func commandBlocks(g generated, files map[string]lrinfo.File, pictures map[string]string) []lrinfo.Block {
	page := func(rel string, file lrinfo.File) (string, []lrinfo.Nav) {
		text := siblingLink.ReplaceAllString(string(g.reference[filepath.Join(ReferenceDir, rel)]), "](cli/$1")
		return lrinfo.MD{Files: files, Prefix: file.Prefix, Demote: 1, Pictures: pictures}.HTML(stripTitle(text))
	}
	body, sub := page("cli/README.md", files["cli/README.md"])
	out := []lrinfo.Block{{ID: "cli", Title: "Commands", HTML: body, Sub: sub}}
	for _, c := range g.commands {
		file := commandFile(c.Name)
		body, _ := page(commandPath(c.Name), file)
		out = append(out, lrinfo.Block{ID: file.Home, Title: c.Name, HTML: body})
	}
	return out
}

var flagWord = regexp.MustCompile(`(^|[\s(])(--[a-z][a-z0-9-]*[a-z0-9])`)

// helpText makes a string of the help Markdown: a < is escaped, so a
// placeholder such as <n> is not read as HTML, and a flag such as --web is
// code.
func helpText(s string) string {
	s = strings.ReplaceAll(s, "<", `\<`)
	return flagWord.ReplaceAllString(s, "$1`$2`")
}
