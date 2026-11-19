package cli

import (
	"errors"
	"io"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/tui"
)

// terminals returns stdin and stdout as files when both are terminals.
func terminals(stdin io.Reader, stdout io.Writer) (*os.File, *os.File, bool) {
	in, ok := stdin.(*os.File)
	if !ok || !tui.IsTerminal(in) {
		return nil, nil, false
	}
	out, ok := stdout.(*os.File)
	if !ok || !tui.IsTerminal(out) {
		return nil, nil, false
	}
	return in, out, true
}

var errNoPick = errors.New("no run picked")

// pickRunOnScreen shows the runs table and lets the person move through it
// with the arrow keys and pick a run with enter.
func pickRunOnScreen(runs []runInfo, project string, in, out *os.File) (runInfo, error) {
	m := newPicker(runs, project, os.Getenv("NO_COLOR") == "")
	final, err := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out)).Run()
	if err != nil {
		return runInfo{}, err
	}
	p := final.(picker)
	if !p.picked {
		return runInfo{}, errNoPick
	}
	return runs[p.sel], nil
}

type picker struct {
	title  string
	help   string
	header string
	blocks [][]string
	color  bool
	sel    int
	top    int
	height int
	done   bool
	picked bool
}

func newPicker(runs []runInfo, project string, color bool) picker {
	header, blocks := runsTable(runs, project, color)
	return picker{title: "Continue which run?", help: "↑/↓ move · enter continue · q quit", header: header, blocks: blocks, color: color}
}

func (p picker) Init() tea.Cmd { return nil }

func (p picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.height = msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k", "shift+tab":
			p.sel = max(p.sel-1, 0)
		case "down", "j", "tab":
			p.sel = min(p.sel+1, len(p.blocks)-1)
		case "home", "g":
			p.sel = 0
		case "end", "G":
			p.sel = len(p.blocks) - 1
		case "enter":
			p.done, p.picked = true, true
			return p, tea.Quit
		case "q", "esc", "ctrl+c":
			p.done = true
			return p, tea.Quit
		}
	}
	p.scroll()
	return p, nil
}

// pickerChrome is the lines around the runs: the question, the header and
// the key help.
const pickerChrome = 3

// scroll moves the first run shown so the selected one is on screen.
func (p *picker) scroll() {
	room := p.height - pickerChrome
	if p.height == 0 {
		return
	}
	if p.sel < p.top {
		p.top = p.sel
	}
	for p.top < p.sel && p.lines(p.top, p.sel) > room {
		p.top++
	}
}

func (p picker) lines(from, to int) int {
	n := 0
	for _, b := range p.blocks[from : to+1] {
		n += len(b)
	}
	return n
}

func (p picker) paint(code, s string) string {
	if !p.color {
		return s
	}
	return code + s + reset
}

func (p picker) View() string {
	if p.done {
		return ""
	}
	var b strings.Builder
	b.WriteString(p.paint(bold, p.title) + "\n")
	b.WriteString("  " + p.header + "\n")
	room := p.height - pickerChrome
	used := 0
	for i := p.top; i < len(p.blocks); i++ {
		if p.height > 0 && used+len(p.blocks[i]) > room && i > p.sel {
			break
		}
		for _, l := range p.blocks[i] {
			mark := "  "
			if i == p.sel {
				mark = p.paint(cyan+bold, "▌ ")
				if !p.color {
					mark = "> "
				}
			}
			b.WriteString(mark + l + "\n")
		}
		used += len(p.blocks[i])
	}
	b.WriteString(p.paint(dim, p.help))
	return b.String()
}
