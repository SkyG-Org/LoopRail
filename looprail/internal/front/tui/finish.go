package tui

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// robot is what the banner draws, and message what the box beside it says, a
// letter apart so it reads large.
var (
	robot = []string{
		"    _[_]_    ",
		"   |     |   ",
		"   | o o |   ",
		"  =|  _  |=  ",
		"   |_____|   ",
		"    |###|    ",
		"    |___|    ",
		"    /   \\    ",
	}
	message = []string{"S U C C E S S F U L L Y", "F I N I S H E D"}
)

// banner is the robot with the message boxed beside it, the message in bold
// and all of it green.
func banner(paint func(code, text string) string) []string {
	wide := 0
	for _, m := range message {
		wide = max(wide, len([]rune(m)))
	}
	bar := paint(green, "+"+strings.Repeat("-", wide+4)+"+")
	box := []string{bar}
	for _, m := range message {
		box = append(box, paint(green, "|  ")+paint(green+bold, m)+paint(green, strings.Repeat(" ", wide-len([]rune(m)))+"  |"))
	}
	box = append(box, bar)
	out := make([]string, 0, len(robot))
	for i, l := range robot {
		if i >= len(box) {
			out = append(out, paint(green, strings.TrimRight(l, " ")))
			continue
		}
		out = append(out, paint(green, l)+" "+box[i])
	}
	return out
}

// finish is what the screen ends with after a run where every step passed or
// was skipped: the outputs the steps produced, then the banner.
func finish(steps []engine.StepState, color bool) string {
	paint := term.Painter(color)
	var b strings.Builder
	if rows := outputRows(steps); len(rows) > 0 {
		lines, _ := term.Grid(rows, color)
		b.WriteString("\n" + paint(bold, "  Outputs") + "\n" + strings.Join(lines, "\n") + "\n")
	}
	b.WriteString("\n" + strings.Join(banner(paint), "\n") + "\n")
	return b.String()
}

// outputRows is the outputs table: a row per output, and per item of a
// for_each step, with the step's own rows first.
func outputRows(steps []engine.StepState) [][]term.Cell {
	var rows [][]term.Cell
	for _, s := range steps {
		for _, name := range slices.Sorted(maps.Keys(s.Outputs)) {
			rows = append(rows, outputRow(s.Name, name, s.Outputs[name]))
		}
		for i, e := range s.Entries {
			fields, ok := e.(map[string]any)
			if !ok {
				rows = append(rows, outputRow(fmt.Sprintf("%s[%d]", s.Name, i), "item", e))
				continue
			}
			for _, name := range slices.Sorted(maps.Keys(fields)) {
				rows = append(rows, outputRow(fmt.Sprintf("%s[%d]", s.Name, i), name, fields[name]))
			}
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return append([][]term.Cell{{{Text: "STEP", Code: bold}, {Text: "OUTPUT", Code: bold}, {Text: "VALUE", Code: bold}}}, rows...)
}

func outputRow(step, name string, value any) []term.Cell {
	return []term.Cell{{Text: step}, {Text: name, Code: cyan}, {Text: valueText(value), Code: green}}
}

// valueText writes an output on one line: a string as it is, anything else
// as the JSON it came from.
func valueText(v any) string {
	if s, ok := v.(string); ok {
		return term.Cut(s)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return term.Cut(fmt.Sprint(v))
	}
	return term.Cut(string(data))
}
