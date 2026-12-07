package ui

import (
	"io"
	"strconv"
	"strings"

	"github.com/rivo/uniseg"
)

// Region is a block of lines a live Out redraws in place, such as doctor's
// checklist or status --watch.
type Region struct {
	o      *Out
	drawn  int
	hidden bool
}

// Region starts a live block at the cursor.
func (o *Out) Region() *Region { return &Region{o: o} }

// Draw hides the cursor and draws lines over the last frame, each cut to the
// width so it takes one row. A frame as tall as the screen's Rows or taller
// keeps its first lines and ends with a note of how many it leaves out.
func (r *Region) Draw(lines []string) {
	if !r.o.Live {
		return
	}
	var b strings.Builder
	r.hide(&b)
	r.up(&b)
	r.frame(&b, lines)
	io.WriteString(r.o.W, b.String())
}

// Screen hides the cursor, clears the screen and draws lines at its top,
// fitted to the screen as Draw fits them.
func (r *Region) Screen(lines []string) {
	if !r.o.Live {
		return
	}
	var b strings.Builder
	r.hide(&b)
	b.WriteString(esc + "H" + esc + "J")
	r.frame(&b, lines)
	io.WriteString(r.o.W, b.String())
}

// ScreenKeep draws a screen as Screen does, with keep under head and tail
// under keep, and gives keep the screen first. head's and tail's lines are
// cut to the width in columns, a wide rune two, so each takes one row.
// keep's lines are never cut to the width: each is drawn whole, on as many
// rows as the terminal wraps it to. When the three are taller than the screen, tail goes first, whole,
// then head keeps its first lines and ends with a note of how many it
// leaves out. When keep alone is too tall, the screen holds keep's first
// lines that fit and a note of how many it leaves out, and a first line
// taller than the screen keeps the start that fits, so the terminal never
// scrolls it away.
func (r *Region) ScreenKeep(head, keep, tail []string) {
	if !r.o.Live {
		return
	}
	head, keep, tail = splitLines(head), splitLines(keep), splitLines(tail)
	most := max(r.o.Rows-1, 1)
	switch {
	case r.o.Rows <= 0 || len(head)+r.o.Height(keep)+len(tail) <= most:
	case r.o.Height(keep) <= most:
		head, tail = r.cut(head, most-r.o.Height(keep)), nil
	default:
		head = nil
		n := 0
		for n < len(keep) && r.o.Height(keep[:n+1]) <= most-1 {
			n++
		}
		if n == 0 {
			keep, tail = []string{r.o.clip(keep[0], most*r.o.Width)}, nil
		} else {
			keep, tail = keep[:n], []string{r.more(len(keep) - n)}
		}
	}
	var b strings.Builder
	r.hide(&b)
	b.WriteString(esc + "H" + esc + "J")
	r.drawn = 0
	r.cutLines(&b, head, r.o.clip)
	for _, l := range keep {
		b.WriteString(esc + "2K" + l + "\n")
	}
	r.drawn += r.o.Height(keep)
	r.cutLines(&b, tail, r.o.clip)
	b.WriteString(esc + "J")
	io.WriteString(r.o.W, b.String())
}

// Fits says whether lines, drawn whole as ScreenKeep draws its keep, fit on
// the screen. Any lines fit a screen whose Rows are unknown.
func (r *Region) Fits(lines []string) bool {
	return r.o.Rows <= 0 || r.o.Height(lines) <= max(r.o.Rows-1, 1)
}

// Height is how many rows lines take drawn whole, as the terminal breaks
// them at each newline and wraps each row at the Width.
func (o *Out) Height(lines []string) int {
	rows := 0
	for _, l := range splitLines(lines) {
		rows++
		if n := columns(l); o.Width > 0 && n > o.Width {
			rows += (n - 1) / o.Width
		}
	}
	return rows
}

// columns counts the columns a terminal gives s, unlike Width two for a
// wide rune such as a CJK one or an emoji.
func columns(s string) int {
	return uniseg.StringWidth(strip(s))
}

// clip cuts s to cols columns, counted as columns counts them, and ends it
// with an ellipsis. A cols of 0 or less leaves s whole.
func (o *Out) clip(s string, cols int) string {
	if cols <= 0 || columns(s) <= cols {
		return s
	}
	ellipsis := "..."
	if o.Color {
		ellipsis = "…"
	}
	room := max(cols-Width(ellipsis), 0)
	var b strings.Builder
	styled := false
	state := -1
	for n := 0; s != ""; {
		if j := escapeEnd(s, 0); j > 0 {
			b.WriteString(s[:j])
			styled, s = true, s[j:]
			continue
		}
		var cluster string
		var w int
		cluster, s, w, state = uniseg.FirstGraphemeClusterInString(s, state)
		if n+w > room {
			break
		}
		b.WriteString(cluster)
		n += w
	}
	if styled {
		b.WriteString(reset)
	}
	return b.String() + ellipsis
}

// splitLines breaks lines at their newlines, so each is one line.
func splitLines(lines []string) []string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.Split(l, "\n")...)
	}
	return out
}

// Done replaces the frame with lines, which stay, and shows the cursor. On
// an Out that is not live it writes lines.
func (r *Region) Done(lines []string) {
	if !r.o.Live {
		r.o.write(lines)
		return
	}
	var b strings.Builder
	r.up(&b)
	b.WriteString(esc + "J")
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	r.drawn = 0
	r.show(&b)
	io.WriteString(r.o.W, b.String())
}

// Close shows the cursor if the region hid it, leaving the frame as it is.
func (r *Region) Close() {
	var b strings.Builder
	r.show(&b)
	io.WriteString(r.o.W, b.String())
}

func (r *Region) hide(b *strings.Builder) {
	if !r.hidden {
		b.WriteString(esc + "?25l")
		r.hidden = true
	}
}

func (r *Region) show(b *strings.Builder) {
	if r.hidden {
		b.WriteString(esc + "?25h")
		r.hidden = false
	}
}

func (r *Region) up(b *strings.Builder) {
	if r.drawn > 0 {
		b.WriteString(esc + strconv.Itoa(r.drawn) + "F")
	}
}

// fit keeps a frame below the screen's Rows, so the cursor can climb back
// over all of it: a taller frame keeps its first lines and ends with a faint
// note of how many it leaves out.
func (r *Region) fit(lines []string) []string {
	if r.o.Rows <= 0 {
		return lines
	}
	return r.cut(lines, max(r.o.Rows-1, 1))
}

// cut keeps lines to most rows: more lines keep their first ones and end
// with a faint note of how many they leave out, and a single row keeps the
// first line.
func (r *Region) cut(lines []string, most int) []string {
	switch {
	case len(lines) <= most:
		return lines
	case most <= 0:
		return nil
	case most == 1:
		return lines[:1]
	}
	kept := lines[: most-1 : most-1]
	return append(kept, r.more(len(lines)-len(kept)))
}

// more is the faint note of n lines left out.
func (r *Region) more(n int) string {
	more := "..."
	if r.o.Color {
		more = "…"
	}
	return r.o.Faint(more + " " + strconv.Itoa(n) + " more lines")
}

func (r *Region) frame(b *strings.Builder, lines []string) {
	r.drawn = 0
	r.cutLines(b, r.fit(lines), r.o.Cut)
	b.WriteString(esc + "J")
}

// cutLines writes lines, each cut to the width with cut so it takes one
// row, and counts them as drawn.
func (r *Region) cutLines(b *strings.Builder, lines []string, cut func(string, int) string) {
	for _, l := range lines {
		b.WriteString(esc + "2K" + cut(l, r.o.Width) + "\n")
	}
	r.drawn += len(lines)
}
