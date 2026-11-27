package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// exitTableDoc is the doc whose exit tables must say what help --json says.
var exitTableDoc = filepath.Join("..", "..", "..", "docs", "cli.md")

// exitTableProse holds the commands whose exit codes exitTableDoc gives in
// prose, not in a table, each with the heading of the section that does.
var exitTableProse = map[string]string{
	"runs":               "Exit codes",
	"list":               "Exit codes",
	"statusline":         "Exit codes",
	"hook post-tool-use": "Exit codes",
	"version":            "Exit codes",
}

var (
	exitTableLink    = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	exitTableCommand = regexp.MustCompile("^`([^`]+)`$")
	exitTableNumber  = regexp.MustCompile(`\b\d+\b`)
	exitTableStop    = regexp.MustCompile(`\.(\s+|$)`)
)

// exitTableColumn is one command's column of an exit table: each code with
// the cell's text, for the cells that are not empty.
type exitTableColumn struct {
	line  int
	codes map[int]string
}

// exitTableText is a cell as help --json words it: links reduced to their
// text, backticks dropped and spaces collapsed.
func exitTableText(cell string) string {
	cell = exitTableLink.ReplaceAllString(cell, "$1")
	return strings.Join(strings.Fields(strings.ReplaceAll(cell, "`", "")), " ")
}

func exitTableCells(line string) []string {
	line = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(line), "|"), "|")
	cells := strings.Split(line, "|")
	for i, c := range cells {
		cells[i] = strings.TrimSpace(c)
	}
	return cells
}

// exitTableParse reads doc's exit tables, the Markdown tables whose first
// header cell is Exit, by command of details, and the lines outside any table by
// the heading of their section.
func exitTableParse(doc string, details map[string]commandDetail) (map[string]exitTableColumn, map[string][]string, []string) {
	var problems []string
	columns := map[string]exitTableColumn{}
	sections := map[string][]string{}
	lines := strings.Split(doc, "\n")
	heading := ""
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if h, ok := strings.CutPrefix(line, "## "); ok {
			heading = strings.TrimSpace(h)
		}
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			sections[heading] = append(sections[heading], line)
			continue
		}
		start := i
		for i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), "|") {
			i++
		}
		header := exitTableCells(lines[start])
		if header[0] != "Exit" {
			continue
		}
		var names []string
		for _, cell := range header[1:] {
			m := exitTableCommand.FindStringSubmatch(cell)
			if m == nil {
				problems = append(problems, fmt.Sprintf("line %d: the exit table's column %q names no command in backticks", start+1, cell))
				names = append(names, "")
				continue
			}
			if _, ok := details[m[1]]; !ok {
				problems = append(problems, fmt.Sprintf("line %d: the exit table's column %q names no command", start+1, cell))
				names = append(names, "")
				continue
			}
			if c, ok := columns[m[1]]; ok {
				problems = append(problems, fmt.Sprintf("line %d: %s has an exit table already, at line %d", start+1, m[1], c.line))
				names = append(names, "")
				continue
			}
			columns[m[1]] = exitTableColumn{line: start + 1, codes: map[int]string{}}
			names = append(names, m[1])
		}
		for n := start + 2; n <= i; n++ {
			cells := exitTableCells(lines[n])
			if len(cells) != len(header) {
				problems = append(problems, fmt.Sprintf("line %d: %d cells, and the header has %d", n+1, len(cells), len(header)))
				continue
			}
			code, err := strconv.Atoi(cells[0])
			if err != nil {
				problems = append(problems, fmt.Sprintf("line %d: %q is no exit code", n+1, cells[0]))
				continue
			}
			for k, name := range names {
				text := exitTableText(cells[k+1])
				if name == "" || text == "" {
					continue
				}
				if _, ok := columns[name].codes[code]; ok {
					problems = append(problems, fmt.Sprintf("line %d: %s exit %d is in its table twice", n+1, name, code))
				}
				columns[name].codes[code] = text
			}
		}
	}
	return columns, sections, problems
}

// exitTableProblems lists each way doc's exit codes differ from details',
// for the commands names, prose naming those doc gives in prose.
func exitTableProblems(doc string, details map[string]commandDetail, names []string, prose map[string]string) []string {
	columns, sections, problems := exitTableParse(doc, details)
	for _, name := range names {
		column, inTable := columns[name]
		heading, inProse := prose[name]
		switch {
		case inTable && inProse:
			problems = append(problems, fmt.Sprintf("%s has an exit table at line %d and is in the list of commands given in prose", name, column.line))
		case inTable:
			problems = append(problems, exitTableCompare(name, column, details[name].exits)...)
		case inProse:
			problems = append(problems, exitTableProseCheck(name, heading, sections[heading], details[name].exits)...)
		default:
			problems = append(problems, fmt.Sprintf("%s has no exit table and is not in the list of commands given in prose", name))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(prose)) {
		if !slices.Contains(names, name) {
			problems = append(problems, fmt.Sprintf("%s is in the list of commands given in prose, and is no command", name))
		}
	}
	return problems
}

func exitTableCompare(name string, column exitTableColumn, exits []exitCode) []string {
	var problems []string
	want := map[int]string{}
	for _, e := range exits {
		want[e.code] = e.meaning
	}
	for _, code := range slices.Sorted(maps.Keys(want)) {
		got, ok := column.codes[code]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("%s exit %d: the table at line %d leaves it out, and help --json says %q", name, code, column.line, want[code]))
		case got != want[code]:
			problems = append(problems, fmt.Sprintf("%s exit %d: the table at line %d says %q, and help --json says %q", name, code, column.line, got, want[code]))
		}
	}
	for _, code := range slices.Sorted(maps.Keys(column.codes)) {
		if _, ok := want[code]; !ok {
			problems = append(problems, fmt.Sprintf("%s exit %d: the table at line %d says %q, and help --json has no such code", name, code, column.line, column.codes[code]))
		}
	}
	return problems
}

// exitTableProseCheck checks that the sentences of section that name the
// command state exactly its codes.
func exitTableProseCheck(name, heading string, section []string, exits []exitCode) []string {
	if section == nil {
		return []string{fmt.Sprintf("%s: there is no section %q to give its exit codes", name, heading)}
	}
	got := map[int]bool{}
	named := false
	for _, sentence := range exitTableStop.Split(strings.Join(section, " "), -1) {
		if !strings.Contains(sentence, "`"+name+"`") {
			continue
		}
		named = true
		for _, n := range exitTableNumber.FindAllString(sentence, -1) {
			code, _ := strconv.Atoi(n)
			got[code] = true
		}
	}
	if !named {
		return []string{fmt.Sprintf("%s: no sentence of %q names it", name, heading)}
	}
	want := map[int]bool{}
	for _, e := range exits {
		want[e.code] = true
	}
	if !maps.Equal(got, want) {
		return []string{fmt.Sprintf("%s: %q gives the exit codes %v, and help --json %v", name, heading, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))}
	}
	return nil
}

func TestExitTablesMatchHelpJSON(t *testing.T) {
	data, err := os.ReadFile(exitTableDoc)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range exitTableProblems(string(data), commandDetails, commandNames(), exitTableProse) {
		t.Errorf("%s: %s", exitTableDoc, p)
	}
}

func TestExitTablesCatchEachDifference(t *testing.T) {
	const doc = "## Exit codes\n\n" +
		"| Exit | `validate` | `spec` |\n" +
		"| ---- | ---------- | ------ |\n" +
		"| 0 | Valid, see [the rules](rules.md). | Printed. |\n" +
		"| 2 | Not `valid`. | No page. |\n\n" +
		"`version` exits 0.\n"
	details := map[string]commandDetail{
		"validate": {exits: []exitCode{{0, "Valid, see the rules."}, {2, "Not valid."}}},
		"spec":     {exits: []exitCode{{0, "Printed."}, {2, "No page."}}},
		"version":  {exits: []exitCode{{0, "Printed."}}},
	}
	names := []string{"validate", "spec", "version"}
	prose := map[string]string{"version": "Exit codes"}
	if p := exitTableProblems(doc, details, names, prose); len(p) != 0 {
		t.Fatalf("the doc agrees, and problems were found: %q", p)
	}
	cases := []struct {
		name    string
		doc     string
		details func(map[string]commandDetail)
		names   []string
		want    string
	}{
		{"a meaning in the code", doc, func(d map[string]commandDetail) {
			d["spec"] = commandDetail{exits: []exitCode{{0, "Printed it."}, {2, "No page."}}}
		}, names, `spec exit 0: the table at line 3 says "Printed.", and help --json says "Printed it."`},
		{"a code in the code", doc, func(d map[string]commandDetail) {
			d["spec"] = commandDetail{exits: []exitCode{{0, "Printed."}, {1, "Failed."}, {2, "No page."}}}
		}, names, "spec exit 1: the table at line 3 leaves it out"},
		{"a meaning in the doc", strings.Replace(doc, "No page.", "No such page.", 1), nil, names, `spec exit 2: the table at line 3 says "No such page."`},
		{"a code in the doc", strings.Replace(doc, "| 2 |", "| 3 |", 1), nil, names, "validate exit 3: the table at line 3 says"},
		{"a code in the prose", strings.Replace(doc, "exits 0", "exits 0 or 2", 1), nil, names, `version: "Exit codes" gives the exit codes [0 2]`},
		{"a command in neither", doc, nil, append(slices.Clone(names), "render"), "render has no exit table"},
		{"a column of no command", strings.Replace(doc, "`spec`", "`nope`", 1), nil, names, "column \"`nope`\" names no command"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := maps.Clone(details)
			if c.details != nil {
				c.details(d)
			}
			problems := exitTableProblems(c.doc, d, c.names, prose)
			if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, c.want) }) {
				t.Errorf("no problem has %q: %q", c.want, problems)
			}
		})
	}
}
