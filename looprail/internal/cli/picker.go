package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
)

// terminals returns stdin and stdout as files when both are terminals.
func terminals(stdin io.Reader, stdout io.Writer) (*os.File, *os.File, bool) {
	in, ok := stdin.(*os.File)
	if !ok || !term.IsTerminal(in) {
		return nil, nil, false
	}
	out, ok := stdout.(*os.File)
	if !ok || !term.IsTerminal(out) {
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
	// texts is what a search looks in, one per row. A row with none is
	// searched in the text it shows.
	texts  []string
	color  bool
	sel    int
	top    int
	height int
	done   bool
	picked bool
	find   finder
}

// finder is the picker's vim-like search: the prompt being typed, and the
// last search, which n and N repeat.
type finder struct {
	typing bool
	back   bool
	input  string
	from   int
	query  string
	qback  bool
	note   string
}

func newPicker(runs []runInfo, project string, color bool) picker {
	header, blocks := runsTable(runs, project, color)
	texts := make([]string, len(runs))
	for i, r := range runs {
		texts[i] = runText(r)
	}
	return picker{title: "Continue which run?", help: "↑/↓ move · / search · n/N next · enter continue · q quit",
		header: header, blocks: blocks, texts: texts, color: color}
}

func (p picker) Init() tea.Cmd { return nil }

func (p picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.height = msg.Height
	case tea.KeyMsg:
		p.find.note = ""
		if msg.String() == "ctrl+c" {
			p.done = true
			return p, tea.Quit
		}
		if p.find.typing {
			p.promptKey(msg)
			break
		}
		switch msg.String() {
		case "up", "k", "shift+tab":
			p.sel = max(p.sel-1, 0)
		case "down", "j", "tab":
			p.sel = max(min(p.sel+1, len(p.blocks)-1), 0)
		case "home", "g":
			p.sel = 0
		case "end", "G":
			p.sel = max(len(p.blocks)-1, 0)
		case "/", "?":
			p.find.typing, p.find.back, p.find.input, p.find.from = true, msg.String() == "?", "", p.sel
		case "n":
			p.again(p.find.qback)
		case "N":
			p.again(!p.find.qback)
		case "enter":
			if len(p.blocks) == 0 {
				break
			}
			p.done, p.picked = true, true
			return p, tea.Quit
		case "q", "esc":
			p.done = true
			return p, tea.Quit
		}
	}
	p.scroll()
	return p, nil
}

// promptKey types into the search prompt: every printable key is part of the
// query, and the selection follows the first match as it is typed.
func (p *picker) promptKey(msg tea.KeyMsg) {
	f := &p.find
	switch msg.Type {
	case tea.KeyEsc:
		f.typing, p.sel = false, f.from
		return
	case tea.KeyEnter:
		f.typing = false
		if f.input == "" {
			p.sel = f.from
			return
		}
		f.query, f.qback = f.input, f.back
		i, wrapped := p.next(f.from, f.query, f.back)
		if i < 0 {
			p.sel, f.note = f.from, "Pattern not found: "+f.query
			return
		}
		p.sel, f.note = i, wrapNote(wrapped, f.back)
		return
	case tea.KeyBackspace:
		if f.input == "" {
			f.typing, p.sel = false, f.from
			return
		}
		r := []rune(f.input)
		f.input = string(r[:len(r)-1])
	case tea.KeySpace:
		f.input += " "
	case tea.KeyRunes:
		f.input += string(msg.Runes)
	default:
		return
	}
	p.sel = f.from
	if i, _ := p.next(f.from, f.input, f.back); i >= 0 {
		p.sel = i
	}
}

// again repeats the last search, back or forward, from the selected row.
func (p *picker) again(back bool) {
	q := p.find.query
	if q == "" {
		return
	}
	i, wrapped := p.next(p.sel, q, back)
	if i < 0 {
		p.find.note = "Pattern not found: " + q
		return
	}
	p.sel, p.find.note = i, wrapNote(wrapped, back)
}

func wrapNote(wrapped, back bool) string {
	switch {
	case !wrapped:
		return ""
	case back:
		return "search hit TOP, continuing at BOTTOM"
	}
	return "search hit BOTTOM, continuing at TOP"
}

// next finds the first row after from, or before it going back, that matches
// the query, wrapping around the list. It says whether it wrapped, and gives
// -1 when no row matches.
func (p picker) next(from int, query string, back bool) (int, bool) {
	n := len(p.blocks)
	if query == "" || n == 0 {
		return -1, false
	}
	step := 1
	if back {
		step = n - 1
	}
	for k := 1; k <= n; k++ {
		i := (from + step*k) % n
		if p.matches(i, query) {
			return i, (!back && i <= from) || (back && i >= from)
		}
	}
	return -1, false
}

func (p picker) matches(i int, query string) bool {
	return strings.Contains(fold(p.text(i), query), fold(query, query))
}

func (p picker) text(i int) string {
	if i < len(p.texts) && p.texts[i] != "" {
		return p.texts[i]
	}
	return stripANSI(strings.Join(p.blocks[i], "\n"))
}

// fold lowercases s unless the query has an uppercase letter: smartcase.
func fold(s, query string) string {
	if strings.IndexFunc(query, unicode.IsUpper) >= 0 {
		return s
	}
	return strings.Map(unicode.ToLower, s)
}

// pattern is the search shown: the one being typed, or else the last one.
func (p picker) pattern() string {
	if p.find.typing {
		return p.find.input
	}
	return p.find.query
}

// position says where the selected row is among the matches, as [3/5].
func (p picker) position() string {
	q := p.pattern()
	if q == "" {
		return ""
	}
	at, n := 0, 0
	for i := range p.blocks {
		if p.matches(i, q) {
			n++
			if i == p.sel {
				at = n
			}
		}
	}
	if n == 0 {
		return ""
	}
	if at == 0 {
		return fmt.Sprintf("[-/%d]", n)
	}
	return fmt.Sprintf("[%d/%d]", at, n)
}

// pickerChrome is the lines around the runs: the question, the header and
// the bottom line.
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
	q := p.pattern()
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
			if p.color && q != "" {
				l = highlight(l, q)
			}
			b.WriteString(mark + l + "\n")
		}
		used += len(p.blocks[i])
	}
	b.WriteString(p.bottom())
	return b.String()
}

// bottom is the last line: the search prompt while one is typed, a search's
// note, or the key help, with where the selection is among the matches. The
// position goes before the help, which is wider than 80 columns, so a
// narrow terminal cuts the help and not the position.
func (p picker) bottom() string {
	f := p.find
	pos := p.position()
	if pos != "" {
		pos = "  " + pos
	}
	switch {
	case f.typing:
		prompt := "/"
		if f.back {
			prompt = "?"
		}
		line := prompt + f.input
		if f.input != "" && pos == "" {
			return line + "  " + p.paint(red, "Pattern not found: "+f.input)
		}
		return line + pos
	case strings.HasPrefix(f.note, "Pattern not found"):
		return p.paint(red, f.note)
	case f.note != "":
		return p.paint(yellow, f.note) + pos
	}
	if pos != "" {
		return p.position() + "  " + p.paint(dim, p.help)
	}
	return p.paint(dim, p.help)
}

const (
	reverse    = "\x1b[7m"
	reverseOff = "\x1b[27m"
)

// highlight shows each match of the query in the line in reverse video. The
// line may hold color codes: matches are found in the text they color, and a
// reset inside a match turns the reverse video back on.
func highlight(line, query string) string {
	type char struct {
		r   rune
		pos int
	}
	var chars []char
	for i := 0; i < len(line); {
		if line[i] == '\x1b' {
			i += escapeLen(line[i:])
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		chars = append(chars, char{r, i})
		i += size
	}
	text := make([]rune, len(chars))
	for i, c := range chars {
		text[i] = c.r
	}
	hay, needle := []rune(fold(string(text), query)), []rune(fold(query, query))
	if len(hay) != len(text) || len(needle) == 0 {
		return line
	}
	starts, ends := map[int]bool{}, map[int]bool{}
	for i := 0; i+len(needle) <= len(hay); {
		if string(hay[i:i+len(needle)]) != string(needle) {
			i++
			continue
		}
		starts[chars[i].pos] = true
		if end := i + len(needle); end < len(chars) {
			ends[chars[end].pos] = true
		} else {
			ends[len(line)] = true
		}
		i += len(needle)
	}
	var b strings.Builder
	in := false
	for i := 0; i <= len(line); {
		if ends[i] && in {
			b.WriteString(reverseOff)
			in = false
		}
		if starts[i] {
			b.WriteString(reverse)
			in = true
		}
		if i == len(line) {
			break
		}
		if line[i] == '\x1b' {
			n := escapeLen(line[i:])
			b.WriteString(line[i : i+n])
			if in && line[i:i+n] == reset {
				b.WriteString(reverse)
			}
			i += n
			continue
		}
		b.WriteByte(line[i])
		i++
	}
	return b.String()
}

// escapeLen is the length of the escape sequence at the start of s.
func escapeLen(s string) int {
	if len(s) < 2 || s[1] != '[' {
		return 1
	}
	for i := 2; i < len(s); i++ {
		if s[i] >= 0x40 && s[i] <= 0x7e {
			return i + 1
		}
	}
	return len(s)
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\x1b' {
			i += escapeLen(s[i:])
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
