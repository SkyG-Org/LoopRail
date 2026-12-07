package ui

import (
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/SkyG-Org/Looprail/looprail/internal/feature"
)

// Out is a writer and how to draw on it.
type Out struct {
	W     io.Writer
	Color bool
	// Live says the Out may move the cursor and redraw lines.
	Live  bool
	Width int
	// Rows is the terminal's height, 0 when the writer is none.
	Rows int
}

// Decision is whether to colour a writer, and whether to redraw on it.
type Decision struct {
	Color, Live bool
}

// New is the Out for w, with getenv the caller's environment lookup.
func New(w io.Writer, getenv func(string) string) *Out {
	terminal := feature.Terminal(w)
	d := Decide(terminal, getenv)
	o := &Out{W: w, Color: d.Color, Live: d.Live, Width: 80}
	if n, err := strconv.Atoi(strings.TrimSpace(getenv("COLUMNS"))); err == nil && n >= 20 {
		o.Width = n
	}
	if f, ok := w.(*os.File); ok && terminal {
		if cols, rows, err := term.GetSize(int(f.Fd())); err == nil {
			if cols >= 20 {
				o.Width = cols
			}
			o.Rows = rows
		}
	}
	return o
}

// Decide says whether to colour a writer, terminal or not, and redraw on it,
// under the environment getenv reads.
func Decide(terminal bool, getenv func(string) string) Decision {
	color := colorFor(terminal, getenv)
	return Decision{Color: color, Live: color && terminal && getenv("TERM") != "dumb"}
}

func colorFor(terminal bool, getenv func(string) string) bool {
	if getenv("NO_COLOR") != "" {
		return false
	}
	if force := strings.ToLower(strings.TrimSpace(getenv("FORCE_COLOR"))); force != "" {
		return force != "0" && force != "false"
	}
	return terminal && getenv("TERM") != "dumb" && strings.TrimSpace(getenv("CLICOLOR")) != "0"
}

// Color is an ANSI-16 foreground colour.
type Color uint8

const (
	Red    Color = 1
	Green  Color = 2
	Yellow Color = 3
	Blue   Color = 4
	Cyan   Color = 6
)

// The colours by what they mark.
const (
	Command = Cyan
	Good    = Green
	Bad     = Red
	Warn    = Yellow
	News    = Blue
)

const (
	esc   = "\x1b["
	reset = esc + "0m"
	bold  = esc + "1m"
	faint = esc + "2m"
)

func (c Color) sgr() string { return esc + strconv.Itoa(30+int(c)) + "m" }

// Lipgloss is c for a lipgloss style.
func (c Color) Lipgloss() lipgloss.ANSIColor { return lipgloss.ANSIColor(c) }

func (o *Out) style(code, s string) string {
	if !o.Color || s == "" {
		return s
	}
	return code + s + reset
}

// Paint draws s in c.
func (o *Out) Paint(c Color, s string) string { return o.style(c.sgr(), s) }

// Bold draws s bold.
func (o *Out) Bold(s string) string { return o.style(bold, s) }

// Faint draws s faint.
func (o *Out) Faint(s string) string { return o.style(faint, s) }

// Command draws s as something a person can type.
func (o *Out) Command(s string) string { return o.Paint(Command, s) }

// Symbol is a glyph and the ASCII it reads as when plain.
type Symbol struct {
	Glyph, Plain string
}

var (
	Pass  = Symbol{"✓", "ok"}
	Fail  = Symbol{"✗", "FAIL"}
	Skip  = Symbol{"○", "-"}
	Newer = Symbol{"↑", "new"}
	Arrow = Symbol{"→", "->"}
	Dot   = Symbol{"·", "-"}
)

// Sym is s as the Out draws it.
func (o *Out) Sym(s Symbol) string {
	if o.Color {
		return s.Glyph
	}
	return s.Plain
}

func (o *Out) write(lines []string) {
	if len(lines) == 0 {
		return
	}
	io.WriteString(o.W, strings.Join(lines, "\n")+"\n")
}

// Line writes s as it is, and a newline.
func (o *Out) Line(s string) { o.write([]string{s}) }

// Error writes "looprail: msg", msg wrapped beside the prefix.
func (o *Out) Error(msg string) {
	o.message(o.Paint(Bad, "looprail:")+" ", strings.TrimRight(msg, "\n"), Wrap)
}

// Warning writes "looprail: warning: msg", msg wrapped beside the prefix.
func (o *Out) Warning(msg string) {
	o.message("looprail: "+o.Paint(Warn, "warning:")+" ", strings.TrimRight(msg, "\n"), Wrap)
}

// Usage writes "looprail: usage: line", the line never broken.
func (o *Out) Usage(line string) {
	o.message("looprail: usage: ", strings.TrimRight(line, "\n"), func(s string, _ int) []string {
		return []string{o.Command(s)}
	})
}

func (o *Out) message(prefix, msg string, lay func(string, int) []string) {
	o.write(o.hang(prefix, Width(prefix), 0, msg, lay))
}
