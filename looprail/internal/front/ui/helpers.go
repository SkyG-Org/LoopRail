package ui

import (
	"slices"
	"strings"
)

// Title writes "looprail <command> · context", cut to the width.
func (o *Out) Title(command, context string) {
	line := o.Bold(strings.TrimSpace("looprail " + command))
	if context != "" {
		line += o.Faint(" " + o.Sym(Dot) + " " + context)
	}
	o.Line(o.Cut(line, o.Width))
}

// Heading writes a section's heading.
func (o *Out) Heading(title string) { o.Line(o.Bold(title)) }

// Text writes text wrapped to the width, indented indent spaces. A span in
// backticks is a command, drawn as one and never broken.
func (o *Out) Text(indent int, text string) {
	pad := strings.Repeat(" ", indent)
	lines := o.prose(text, o.Width-indent, plain)
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	o.write(lines)
}

// KV is a label and its value.
type KV struct {
	Key, Value string
}

// KeyValues writes the labels in one faint column, each value beside its
// label.
func (o *Out) KeyValues(kvs ...KV) {
	width := 0
	for _, kv := range kvs {
		width = max(width, Width(kv.Key))
	}
	col := 2 + width + 2
	var lines []string
	for _, kv := range kvs {
		label := "  " + padTo(o.Faint(kv.Key), width) + "  "
		lines = append(lines, o.hang(label, col, 2, kv.Value, Wrap)...)
	}
	o.write(lines)
}

// Terms writes "  term  text" for each KV, the terms drawn as given in one
// aligned column and each text wrapped beside its term, kept literal: a
// command's flags and their descriptions, or the commands of a group.
func (o *Out) Terms(terms ...KV) {
	width := 0
	for _, t := range terms {
		width = max(width, Width(t.Key))
	}
	col := 2 + width + 2
	var lines []string
	for _, t := range terms {
		lines = append(lines, o.hang("  "+padTo(t.Key, width)+"  ", col, 2, t.Value, Wrap)...)
	}
	o.write(lines)
}

// State is how a check ended.
type State int

const (
	OK State = iota
	Failed
	Skipped
	Outdated
)

// Check is one line of a checklist: its state, what it checked, and a
// detail in the markup of Text.
type Check struct {
	State        State
	Name, Detail string
}

// Checks writes the checks with their names aligned.
func (o *Out) Checks(checks ...Check) {
	width := 0
	for _, c := range checks {
		width = max(width, Width(c.Name))
	}
	var lines []string
	for _, c := range checks {
		lines = append(lines, o.CheckLines(c, width)...)
	}
	o.write(lines)
}

// CheckLines is c's lines, its name padded to nameWidth.
func (o *Out) CheckLines(c Check, nameWidth int) []string {
	label := "  " + o.marker(c.State) + " " + padTo(c.Name, nameWidth) + "  "
	return o.hang(label, Width(label), 2, c.Detail, o.faintProse)
}

func (o *Out) marker(s State) string {
	if !o.Color {
		return padTo([...]string{Pass.Plain, Fail.Plain, Skip.Plain, "old"}[s], 4)
	}
	switch s {
	case Failed:
		return o.Paint(Bad, Fail.Glyph)
	case Skipped:
		return o.Faint(Skip.Glyph)
	case Outdated:
		return o.Paint(News, Newer.Glyph)
	}
	return o.Paint(Good, Pass.Glyph)
}

// Hint is a command to run next and why, in the markup of Text.
type Hint struct {
	Command, Reason string
}

// Hints writes "→ command  reason" for each hint, the commands aligned.
func (o *Out) Hints(hints ...Hint) {
	width := 0
	for _, h := range hints {
		width = max(width, Width(h.Command))
	}
	var lines []string
	for _, h := range hints {
		label := o.Faint(o.Sym(Arrow)) + " " + padTo(o.Command(h.Command), width) + "  "
		lines = append(lines, o.hang(label, Width(label), 0, h.Reason, o.plainProse)...)
	}
	o.write(lines)
}

// Column is a table's column. Drop above 0 lets a narrow width hide it,
// the highest first.
type Column struct {
	Name  string
	Drop  int
	Right bool
}

// Table is columns and rows of cells, drawn as given.
type Table struct {
	Columns []Column
	Rows    [][]string
}

// Table writes t with bold upper-case headers, indented two spaces.
func (o *Out) Table(t Table) {
	widths := make([]int, len(t.Columns))
	for i, c := range t.Columns {
		widths[i] = Width(strings.ToUpper(c.Name))
		for _, row := range t.Rows {
			if i < len(row) {
				widths[i] = max(widths[i], Width(row[i]))
			}
		}
	}
	shown := make([]int, len(t.Columns))
	for i := range shown {
		shown[i] = i
	}
	total := func() int {
		n := 2 + 2*(len(shown)-1)
		for _, i := range shown {
			n += widths[i]
		}
		return n
	}
	var hidden []string
	for total() > o.Width {
		drop := -1
		for k, i := range shown {
			if c := t.Columns[i]; c.Drop > 0 && (drop < 0 || c.Drop >= t.Columns[shown[drop]].Drop) {
				drop = k
			}
		}
		if drop < 0 {
			break
		}
		hidden = append(hidden, strings.ToUpper(t.Columns[shown[drop]].Name))
		shown = slices.Delete(shown, drop, drop+1)
	}
	if over := total() - o.Width; over > 0 {
		widest := shown[0]
		for _, i := range shown {
			if widths[i] > widths[widest] {
				widest = i
			}
		}
		widths[widest] = max(widths[widest]-over, 3)
	}
	row := func(cells []string, draw func(string) string) string {
		parts := make([]string, len(shown))
		for k, i := range shown {
			cell := ""
			if i < len(cells) {
				cell = draw(o.Cut(cells[i], widths[i]))
			}
			gap := strings.Repeat(" ", widths[i]-Width(cell))
			parts[k] = cell + gap
			if t.Columns[i].Right {
				parts[k] = gap + cell
			}
		}
		return strings.TrimRight("  "+strings.Join(parts, "  "), " ")
	}
	headers := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		headers[i] = strings.ToUpper(c.Name)
	}
	lines := []string{row(headers, o.Bold)}
	for _, cells := range t.Rows {
		lines = append(lines, row(cells, plain))
	}
	if len(hidden) > 0 {
		note := "hidden at this width: " + strings.Join(hidden, ", ")
		for _, l := range Wrap(note, o.Width-2) {
			lines = append(lines, "  "+o.Faint(l))
		}
	}
	o.write(lines)
}

func plain(s string) string { return s }

func (o *Out) plainProse(text string, width int) []string { return o.prose(text, width, plain) }

func (o *Out) faintProse(text string, width int) []string { return o.prose(text, width, o.Faint) }
