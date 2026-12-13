package term

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// ValueText is an output's value whole: a string as it is, anything else as
// the JSON it came from.
func ValueText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(data)
}

// Outputs is what a run that ended shows of its outputs, as lines: a table
// of each name and its value on one line, and under it each value the table
// had to shorten, whole. The table says which: its value ends in "…" and
// the line under it names the output. Nil when there are none.
func Outputs(outputs map[string]any, color bool) []string {
	if len(outputs) == 0 {
		return nil
	}
	paint := Painter(color)
	rows := [][]Cell{{{Text: "OUTPUT", Code: Bold}, {Text: "VALUE", Code: Bold}}}
	var whole []string
	names := slices.Sorted(maps.Keys(outputs))
	for _, name := range names {
		value := ValueText(outputs[name])
		short := Cut(value)
		if short != value {
			whole = append(whole, name)
			if !strings.HasSuffix(short, text.Ellipsis) {
				short += text.Ellipsis
			}
		}
		rows = append(rows, []Cell{{Text: name, Code: Cyan}, {Text: short, Code: Green}})
	}
	grid, _ := Grid(rows, color)
	lines := append([]string{paint(Bold, "  Outputs")}, grid...)
	for _, name := range whole {
		lines = append(lines, "", "  "+paint(Cyan, name)+", whole:")
		for _, l := range strings.Split(strings.TrimRight(ValueText(outputs[name]), "\n"), "\n") {
			lines = append(lines, "    "+l)
		}
	}
	return lines
}
