package tui

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

const (
	bold    = "\x1b[1m"
	dim     = "\x1b[2m"
	red     = "\x1b[31m"
	green   = "\x1b[32m"
	yellow  = "\x1b[33m"
	blue    = "\x1b[34m"
	magenta = "\x1b[35m"
	cyan    = "\x1b[36m"
	reset   = "\x1b[0m"
)

func painter(color bool) func(code, s string) string {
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

// wrap breaks text into lines of at most width columns at spaces, when
// width is above 0.
func wrap(text string, width int) []string {
	if width <= 0 || len([]rune(text)) <= width {
		return []string{text}
	}
	var lines []string
	line := ""
	for _, w := range strings.Fields(text) {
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

type tableOpts struct {
	color bool
	// width fits the table to a window of that many columns, by shortening
	// the input and output summaries and showing a brief by its file name,
	// as a link on a terminal that follows them.
	width int
	// notes are the operator's latest note on each step, by its name, each
	// shown on a line under the step's row.
	notes map[string]string
}

// Table lists the steps with their elapsed time, the model that runs them,
// the tokens it spent, the brief, and a summary of each step's input and output.
func Table(steps []engine.StepState, now time.Time) string {
	return TableNotes(steps, nil, now)
}

// TableNotes is Table with the operator's latest note on each step, by its
// name, on a line under the step's row.
func TableNotes(steps []engine.StepState, notes map[string]string, now time.Time) string {
	return strings.Join(append(renderTable(steps, now, tableOpts{notes: notes}), ""), "\n")
}

var statusColor = map[string]string{
	engine.Pending: dim, engine.Running: yellow + bold, engine.Passed: green,
	engine.Failed: red + bold, engine.Skipped: dim,
}

type cell struct{ text, code, link string }

func renderTable(steps []engine.StepState, now time.Time, o tableOpts) []string {
	for clipTo := 50; ; clipTo -= 5 {
		lines, wide := buildTable(steps, now, o, clipTo)
		if o.width == 0 || wide <= o.width || clipTo <= 10 {
			return lines
		}
	}
}

func buildTable(steps []engine.StepState, now time.Time, o tableOpts, clipTo int) ([]string, int) {
	rows := [][]cell{}
	head := make([]cell, len(columns))
	for i, c := range columns {
		head[i] = cell{text: c, code: bold}
	}
	rows = append(rows, head)
	for _, s := range steps {
		brief := cell{text: "-", code: dim}
		if s.Brief != "" {
			brief = cell{text: "file://" + s.Brief, code: blue}
			if o.width > 0 {
				brief = cell{text: filepath.Base(s.Brief), code: blue, link: "file://" + s.Brief}
			}
		}
		elapsed := cell{engine.Elapsed(s.Started, s.Finished, now), dim, ""}
		if s.Status == engine.Running {
			elapsed.code = yellow
		}
		output := cell{dash(clip(s.Output, clipTo)), dim, ""}
		if s.Output != "" {
			output.code = green
		}
		if s.Status == engine.Running && s.Waiting != "" {
			output = cell{clip("waiting for "+s.Waiting, clipTo), yellow, ""}
		}
		tokens := cell{s.Tokens.String(), dim, ""}
		if s.Tokens != nil && s.Tokens.Context > 0 {
			tokens.code = yellow
		} else if s.Tokens != nil {
			tokens.code = cyan
		}
		name := cell{text: stepLabel(s)}
		switch s.Status {
		case engine.Running:
			name.code = bold
		case engine.Failed:
			name.code = red
		case engine.Pending, engine.Skipped:
			name.code = dim
		}
		rows = append(rows, []cell{
			{marks[s.Status] + " " + s.Status, statusColor[s.Status], ""}, name, elapsed,
			{dash(s.Model), magenta, ""}, tokens, brief, {dash(clip(s.Input, clipTo)), "", ""}, output,
		})
	}
	lines, wide := grid(rows, o.color)
	if len(o.notes) == 0 {
		return lines, wide
	}
	// The first line is the head, and each next one a step's row.
	out := lines[:1:1]
	for i, s := range steps {
		out = append(out, lines[i+1])
		if note := o.notes[s.Name]; note != "" {
			out = append(out, noteLine(note, o.width, painter(o.color)))
		}
	}
	return out, wide
}

// noteLimit is how many characters of a note show, as state.json keeps it.
const noteLimit = 300

// noteText is an operator's note on one line, cut to noteLimit characters.
func noteText(text string) string {
	r := []rune(strings.Join(strings.Fields(clean(text)), " "))
	if len(r) <= noteLimit {
		return string(r)
	}
	return string(r[:noteLimit-1]) + "…"
}

// noteLine is the operator's note on a step, as it shows under the step's
// row: marked as the operator's, and cut to width when width is above 0.
func noteLine(note string, width int, paint func(code, s string) string) string {
	return paint(cyan, fit("       operator: "+noteText(note), width))
}

// grid lays rows out in columns two spaces apart, each line indented by two,
// and returns the lines and how many columns the widest takes.
func grid(rows [][]cell, color bool) ([]string, int) {
	paint := painter(color)
	var width []int
	for _, r := range rows {
		for i, c := range r {
			for i >= len(width) {
				width = append(width, 0)
			}
			width[i] = max(width[i], len([]rune(c.text)))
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
			text := paint(c.code, c.text)
			if c.link != "" && color {
				text = "\x1b]8;;" + c.link + "\x1b\\" + text + "\x1b]8;;\x1b\\"
			}
			b.WriteString(text)
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", width[i]-len([]rune(c.text))+2))
			}
		}
		lines = append(lines, b.String())
	}
	return lines, max(total-2, 0)
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Compact lists the steps one short line each: status, name, elapsed time
// and model, in plain text.
func Compact(steps []engine.StepState, now time.Time) string {
	var rows [][]cell
	for _, s := range steps {
		row := []cell{{text: marks[s.Status] + " " + s.Status}, {text: stepLabel(s)}, {text: engine.Elapsed(s.Started, s.Finished, now)}}
		if s.Model != "" {
			row = append(row, cell{text: s.Model})
		}
		if s.Status == engine.Running && s.Waiting != "" {
			row = append(row, cell{text: "waiting for " + s.Waiting})
		}
		rows = append(rows, row)
	}
	lines, _ := grid(rows, false)
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}
