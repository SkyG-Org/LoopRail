package ui

import (
	"strings"

	"github.com/rivo/uniseg"
)

// minColumn is the narrowest column text wraps beside a label in. Narrower,
// the text goes on the lines under the label.
const minColumn = 20

// Width is how many columns a terminal gives s, without its escape
// sequences: two for a wide rune, such as a CJK one or an emoji, and none for
// a combining mark.
func Width(s string) int {
	return uniseg.StringWidth(strip(s))
}

// escapeEnd is the end of the CSI sequence at i, or i when none starts
// there.
func escapeEnd(s string, i int) int {
	if !strings.HasPrefix(s[i:], esc) {
		return i
	}
	for j := i + len(esc); j < len(s); j++ {
		if s[j] >= 0x40 && s[j] <= 0x7e {
			return j + 1
		}
	}
	return len(s)
}

func strip(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if j := escapeEnd(s, i); j > i {
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// Cut shortens s to width columns, counted as Width counts them, ending it
// with an ellipsis. It never splits a grapheme cluster, and closes the
// escape sequences it keeps with a reset.
func (o *Out) Cut(s string, width int) string {
	if Width(s) <= width {
		return s
	}
	ellipsis := "..."
	if o.Color {
		ellipsis = "…"
	}
	keep := max(width-Width(ellipsis), 0)
	var b strings.Builder
	styled := false
	state := -1
	for n := 0; s != ""; {
		if j := escapeEnd(s, 0); j > 0 {
			b.WriteString(s[:j])
			// The state read ahead into the escape, so the text after it
			// starts afresh.
			styled, s, state = true, s[j:], -1
			continue
		}
		var cluster string
		var w int
		cluster, s, w, state = uniseg.FirstGraphemeClusterInString(s, state)
		if n+w > keep {
			break
		}
		b.WriteString(cluster)
		n += w
	}
	if styled {
		b.WriteString(reset)
	}
	if width < Width(ellipsis) {
		return b.String()
	}
	return b.String() + ellipsis
}

// Wrap breaks text into lines of at most width columns, only at spaces, so
// no word is split. A word wider than width gets a line of its own. A
// newline in text starts a new line.
func Wrap(text string, width int) []string {
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		if Width(para) <= width {
			lines = append(lines, para)
			continue
		}
		var ws []word
		for _, f := range strings.Fields(para) {
			ws = append(ws, word{segs: []seg{{text: f}}, width: Width(f)})
		}
		for _, l := range fill(ws, width) {
			lines = append(lines, render(l, plain, plain))
		}
	}
	return lines
}

// seg is a piece of a word, a command or not.
type seg struct {
	text string
	cmd  bool
}

type word struct {
	segs  []seg
	width int
}

func fill(ws []word, width int) [][]word {
	var lines [][]word
	var line []word
	n := 0
	for _, w := range ws {
		if n > 0 && n+1+w.width > width {
			lines = append(lines, line)
			line, n = nil, 0
		}
		if n > 0 {
			n++
		}
		line, n = append(line, w), n+w.width
	}
	return append(lines, line)
}

// render joins a line's words with spaces, drawing each run of plain
// pieces with base and each run of commands with cmd.
func render(line []word, base, cmd func(string) string) string {
	var b strings.Builder
	run, inCmd := "", false
	flush := func() {
		if inCmd {
			b.WriteString(cmd(run))
		} else {
			b.WriteString(base(run))
		}
		run = ""
	}
	for i, w := range line {
		for j, s := range w.segs {
			if i > 0 && j == 0 {
				if run != "" && s.cmd == inCmd {
					run += " "
				} else {
					flush()
					b.WriteString(" ")
				}
			}
			if s.cmd != inCmd {
				flush()
				inCmd = s.cmd
			}
			run += s.text
		}
	}
	flush()
	return b.String()
}

// prose breaks text into lines of at most width columns, drawing its plain
// words with base and each span in backticks as one Command word.
func (o *Out) prose(text string, width int, base func(string) string) []string {
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		for _, l := range fill(words(para), width) {
			lines = append(lines, render(l, base, o.Command))
		}
	}
	return lines
}

// words splits text at spaces, keeping each span in backticks whole as a
// command. An unmatched backtick is text.
func words(text string) []word {
	parts := strings.Split(text, "`")
	if len(parts)%2 == 0 {
		last := len(parts) - 1
		parts = append(parts[:last-1], parts[last-1]+"`"+parts[last])
	}
	var ws []word
	open := false
	add := func(s string, cmd bool) {
		if s == "" {
			return
		}
		if !open {
			ws = append(ws, word{})
			open = true
		}
		w := &ws[len(ws)-1]
		w.segs = append(w.segs, seg{s, cmd})
		w.width += Width(s)
	}
	for i, p := range parts {
		if i%2 == 1 {
			add(p, true)
			continue
		}
		for j, f := range strings.Split(p, " ") {
			if j > 0 {
				open = false
			}
			add(f, false)
		}
	}
	return ws
}

// hang lays out label, col columns wide, and the lines lay breaks text into
// beside it, those after the first indented to col. Beside a column
// narrower than minColumn, they go under the label, indented four spaces
// past indent, as they do when a word is too wide to go beside it.
func (o *Out) hang(label string, col, indent int, text string, lay func(string, int) []string) []string {
	if text == "" {
		return []string{strings.TrimRight(label, " ")}
	}
	lines := lay(text, o.Width-col)
	if o.Width-col < minColumn || widest(lines) > o.Width-col {
		under := []string{strings.TrimRight(label, " ")}
		pad := strings.Repeat(" ", indent+4)
		for _, l := range lay(text, o.Width-indent-4) {
			under = append(under, pad+l)
		}
		return under
	}
	lines[0] = label + lines[0]
	pad := strings.Repeat(" ", col)
	for i := 1; i < len(lines); i++ {
		lines[i] = pad + lines[i]
	}
	return lines
}

func widest(lines []string) int {
	n := 0
	for _, l := range lines {
		n = max(n, Width(l))
	}
	return n
}

// padTo pads s with spaces to width columns.
func padTo(s string, width int) string {
	return s + strings.Repeat(" ", max(width-Width(s), 0))
}
