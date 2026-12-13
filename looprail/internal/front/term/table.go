// Package term holds the terminal text helpers: the step table, the compact
// line, the operator's response as lines, a declaration in words, and the
// painting and layout they share with the terminal front end. The painting
// is the output package's, ui: its palette and its escapes. It is the text
// of looprail watch and the TUI's shared helpers, draws front/model steps,
// and imports nothing under internal/run/ but run/logs.
package term

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// magenta is the one colour the helpers paint with that the output
// package's palette does not have: the model of a step, in the table.
const magenta ui.Color = 5

// The ANSI codes the helpers paint with, each the one the output package
// opens its drawing with, so codes join as before: Yellow + Bold.
var (
	Bold    = opening((*ui.Out).Bold)
	Dim     = opening((*ui.Out).Faint)
	Red     = paintCode(ui.Red)
	Green   = paintCode(ui.Green)
	Yellow  = paintCode(ui.Yellow)
	Blue    = paintCode(ui.Blue)
	Magenta = paintCode(magenta)
	Cyan    = paintCode(ui.Cyan)
	reset   = closing((*ui.Out).Bold)
)

// mark stands for the text the output package draws, to split its drawing
// at.
const mark = "\x00"

// opening is the code the output package opens a drawing in colour with,
// when it draws with draw.
func opening(draw func(*ui.Out, string) string) string {
	open, _, _ := strings.Cut(draw(&ui.Out{Color: true}, mark), mark)
	return open
}

// closing is the code the output package ends a drawing in colour with,
// when it draws with draw.
func closing(draw func(*ui.Out, string) string) string {
	_, end, _ := strings.Cut(draw(&ui.Out{Color: true}, mark), mark)
	return end
}

// paintCode is the code the output package opens a drawing in c with.
func paintCode(c ui.Color) string {
	return opening(func(o *ui.Out, s string) string { return o.Paint(c, s) })
}

// Painter returns a function that wraps s in the ANSI code, or returns s as
// it is when color is off.
func Painter(color bool) func(code, s string) string {
	return func(code, s string) string {
		if !color || code == "" || s == "" {
			return s
		}
		return code + s + reset
	}
}

// fit cuts a line to width columns, when width is above 0.
func fit(s string, width int) string {
	if r := []rune(s); width > 0 && len(r) > width {
		return string(r[:max(width-3, 0)]) + "..."
	}
	return s
}

// Wrap breaks text into lines of at most width columns at spaces, when
// width is above 0.
func Wrap(s string, width int) []string {
	if width <= 0 || len([]rune(s)) <= width {
		return []string{s}
	}
	var lines []string
	line := ""
	for _, w := range strings.Fields(s) {
		switch {
		case line == "":
			line = w
		case len([]rune(line))+1+len([]rune(w)) > width:
			lines, line = append(lines, line), w
		default:
			line += " " + w
		}
		for len([]rune(line)) > width {
			r := []rune(line)
			lines, line = append(lines, string(r[:width])), string(r[width:])
		}
	}
	return append(lines, line)
}

var columns = []string{"STATUS", "STEP", "ELAPSED", "MODEL", "TOKENS", "BRIEF", "INPUT", "OUTPUT"}

// TableOpts shapes the table RenderTable draws.
type TableOpts struct {
	Color bool
	// width fits the table to a window of that many columns, by shortening
	// the input and output summaries and showing a brief by its file name,
	// as a link on a terminal that follows them.
	Width int
	// notes are the operator's latest note on each step, by its name, each
	// shown on a line under the step's row.
	Notes map[string]string
	// Status is the operator's latest status update, shown on a line under
	// the table, or nil for none.
	Status *events.Operator
	// Ended says the run ended, so the status update shows no estimate.
	Ended bool
	// Waits are the open waits of the wait steps waiting on their
	// condition, by the step's name: each shows as waiting for its
	// description, not as running.
	Waits map[string]*model.Wait
}

// Table lists the steps with their elapsed time, the model that runs them,
// the tokens it spent, the brief, and a summary of each step's input and output.
func Table(steps []*model.Step, now time.Time) string {
	return TableWith(steps, now, TableOpts{})
}

// TableNotes is Table with the operator's latest note on each step, by its
// name, on a line under the step's row.
func TableNotes(steps []*model.Step, notes map[string]string, now time.Time) string {
	return TableWith(steps, now, TableOpts{Notes: notes})
}

// TableWith is the table RenderTable draws as text, each line ended.
func TableWith(steps []*model.Step, now time.Time, o TableOpts) string {
	return strings.Join(append(RenderTable(steps, now, o), ""), "\n")
}

var statusColor = map[string]string{
	model.Pending: Dim, model.Running: Yellow + Bold, model.Passed: Green,
	model.Failed: Red + Bold, model.Skipped: Dim,
}

// Cell is one cell of a grid: its text, the ANSI code it is painted with,
// and a link it points to on a terminal that follows them.
type Cell struct{ Text, Code, Link string }

// RenderTable is the table as lines, fitted to a window when o.Width is above
// 0, with the operator's latest status update on a line under it.
func RenderTable(steps []*model.Step, now time.Time, o TableOpts) []string {
	for clipTo := 50; ; clipTo -= 5 {
		lines, wide := buildTable(steps, now, o, clipTo)
		if o.Width == 0 || wide <= o.Width || clipTo <= 10 {
			if o.Status != nil {
				lines = append(lines, "  "+StatusLine(*o.Status, o.Ended, now, max(o.Width-2, 0), Painter(o.Color)))
			}
			return lines
		}
	}
}

func buildTable(steps []*model.Step, now time.Time, o TableOpts, clipTo int) ([]string, int) {
	rows := [][]Cell{}
	head := make([]Cell, len(columns))
	for i, c := range columns {
		head[i] = Cell{Text: c, Code: Bold}
	}
	rows = append(rows, head)
	for _, s := range steps {
		brief := Cell{Text: "-", Code: Dim}
		if s.Brief != "" {
			brief = Cell{Text: "file://" + s.Brief, Code: Blue}
			if o.Width > 0 {
				brief = Cell{Text: filepath.Base(s.Brief), Code: Blue, Link: "file://" + s.Brief}
			}
		}
		elapsed := Cell{text.Elapsed(s.Started, s.Finished, now), Dim, ""}
		if s.Status == model.Running {
			elapsed.Code = Yellow
		}
		output := Cell{dash(text.ClipHard(s.Output, clipTo+1)), Dim, ""}
		if s.Output != "" {
			output.Code = Green
		}
		if s.Status == model.Running && s.Waiting != "" {
			output = Cell{text.ClipHard("waiting for "+s.Waiting, clipTo+1), Yellow, ""}
		}
		tokens := Cell{tokensText(s.Tokens), Dim, ""}
		if s.Tokens != nil && s.Tokens.Context > 0 {
			tokens.Code = Yellow
		} else if s.Tokens != nil {
			tokens.Code = Cyan
		}
		status := Cell{Marks[s.Status] + " " + s.Status, statusColor[s.Status], ""}
		if w := o.Waits[s.Name]; w != nil && s.Status == model.Running {
			status, elapsed.Code = Cell{Marks[model.Waiting] + " " + model.Waiting, Cyan, ""}, Dim
			output = Cell{text.ClipHard("waiting for: "+w.Description, clipTo+1), Cyan, ""}
		}
		name := Cell{Text: stepLabel(s)}
		switch s.Status {
		case model.Running:
			name.Code = Bold
		case model.Failed:
			name.Code = Red
		case model.Pending, model.Skipped:
			name.Code = Dim
		}
		rows = append(rows, []Cell{
			status, name, elapsed,
			{dash(s.Model), Magenta, ""}, tokens, brief, {dash(text.ClipHard(s.Input, clipTo+1)), "", ""}, output,
		})
	}
	lines, wide := Grid(rows, o.Color)
	if len(o.Notes) == 0 {
		return lines, wide
	}
	// The first line is the head, and each next one a step's row.
	out := lines[:1:1]
	for i, s := range steps {
		out = append(out, lines[i+1])
		if note := o.Notes[s.Name]; note != "" {
			out = append(out, noteLine(note, o.Width, Painter(o.Color)))
		}
	}
	return out, wide
}

// noteLimit is how many characters of a note show, as state.json keeps it.
const noteLimit = 300

// noteText is an operator's note on one line, cut to noteLimit characters.
func noteText(s string) string {
	r := []rune(strings.Join(strings.Fields(Clean(s)), " "))
	if len(r) <= noteLimit {
		return string(r)
	}
	return string(r[:noteLimit-1]) + "…"
}

// noteLine is the operator's note on a step, as it shows under the step's
// row: marked as the operator's, and cut to width when width is above 0.
func noteLine(note string, width int, paint func(code, s string) string) string {
	return paint(Cyan, fit("       operator: "+noteText(note), width))
}

// Estimate is a status update's estimate in words with its confidence and
// who made it: "about 12 to 20 min more (medium confidence, operator's
// own)", "finished" once the run ended, as ended says, or "unknown" with no
// estimate or one that ran out, as model.LiveETA says.
func Estimate(status events.Operator, ended bool, now time.Time) string {
	words := model.ETAWords(status, ended, now)
	if model.LiveETA(status.ETA, ended, now) == nil || status.Confidence == "" {
		return words
	}
	if by := model.ETASource(status.ETA); by != "" {
		return words + " (" + status.Confidence + " confidence, " + by + ")"
	}
	return words + " (" + status.Confidence + " confidence)"
}

// StatusText is a status update on one line: its headline and its
// estimate, which is none once the run ended, as ended says.
func StatusText(status events.Operator, ended bool, now time.Time) string {
	if status.Headline == "" {
		return Estimate(status, ended, now)
	}
	return noteText(status.Headline) + " · " + Estimate(status, ended, now)
}

// StatusLine is the operator's status update as a line: marked as the
// operator's, and cut to width when width is above 0.
func StatusLine(status events.Operator, ended bool, now time.Time, width int, paint func(code, s string) string) string {
	return paint(Cyan, fit("operator: "+StatusText(status, ended, now), width))
}

// Grid lays rows out in columns two spaces apart, each line indented by two,
// and returns the lines and how many columns the widest takes.
func Grid(rows [][]Cell, color bool) ([]string, int) {
	paint := Painter(color)
	var width []int
	for _, r := range rows {
		for i, c := range r {
			for i >= len(width) {
				width = append(width, 0)
			}
			width[i] = max(width[i], len([]rune(c.Text)))
		}
	}
	total := 0
	for _, w := range width {
		total += w + 2
	}
	var lines []string
	for _, r := range rows {
		var b strings.Builder
		b.WriteString("  ")
		for i, c := range r {
			cell := paint(c.Code, c.Text)
			if c.Link != "" && color {
				cell = "\x1b]8;;" + c.Link + "\x1b\\" + cell + "\x1b]8;;\x1b\\"
			}
			b.WriteString(cell)
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", width[i]-len([]rune(c.Text))+2))
			}
		}
		lines = append(lines, b.String())
	}
	return lines, max(total-2, 0)
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Compact lists the steps one short line each: status, name, elapsed time
// and model, in plain text.
func Compact(steps []*model.Step, now time.Time) string {
	var rows [][]Cell
	for _, s := range steps {
		row := []Cell{{Text: Marks[s.Status] + " " + s.Status}, {Text: stepLabel(s)}, {Text: text.Elapsed(s.Started, s.Finished, now)}}
		if s.Model != "" {
			row = append(row, Cell{Text: s.Model})
		}
		if s.Status == model.Running && s.Waiting != "" {
			row = append(row, Cell{Text: "waiting for " + s.Waiting})
		}
		rows = append(rows, row)
	}
	lines, _ := Grid(rows, false)
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}
