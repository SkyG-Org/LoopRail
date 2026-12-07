package ui

import (
	"io"
	"strconv"
	"strings"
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
// width so it takes one row. The frame must fit the screen.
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

// Screen hides the cursor, clears the screen and draws lines at its top.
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

func (r *Region) frame(b *strings.Builder, lines []string) {
	for _, l := range lines {
		b.WriteString(esc + "2K" + r.o.Cut(l, r.o.Width) + "\n")
	}
	b.WriteString(esc + "J")
	r.drawn = len(lines)
}
