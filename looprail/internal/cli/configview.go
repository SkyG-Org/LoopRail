package cli

import (
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// configView is looprail config edit: the settings, one a row, which a
// person moves through, changes in place, unsets and filters.
type configView struct {
	settings []userconfig.Setting
	// shown are the indexes of the settings the filter keeps.
	shown []int
	sel   int
	// filter is the text / typed, and typing that it is being typed.
	filter string
	typing bool
	// editing is the value field open, holding input.
	editing bool
	input   string
	note    string
	out     *ui.Out
	width   int
	// readOnly is a managed file, which is never written.
	readOnly bool
	title    string
	done     bool
	// openEditor quits to open the file in $EDITOR.
	openEditor bool

	// load reads the settings again, and write changes the file.
	load  func() ([]userconfig.Setting, error)
	write func(func(*userconfig.Editor) error) error
}

func newConfigView(c *configRun, at string, color bool) configView {
	v := configView{out: &ui.Out{Color: color}, readOnly: c.cfg.Managed, title: c.cfg.Shown}
	if v.title == "" {
		v.title = userconfig.ShownPath
	}
	v.load = func() ([]userconfig.Setting, error) {
		f, err := userconfig.Load(c.home)
		if err != nil {
			return nil, err
		}
		c.cfg = f
		return c.settings(), nil
	}
	v.write = func(change func(*userconfig.Editor) error) error {
		f, err := userconfig.Update(c.home, change)
		if err == nil {
			c.cfg = f
		}
		return err
	}
	v.settings = c.settings()
	v.refilter()
	for i, idx := range v.shown {
		if v.settings[idx].Key.Name == at {
			v.sel = i
		}
	}
	return v
}

// browseConfig runs the view until a person quits, opening the file in
// $EDITOR and coming back when they press e.
func browseConfig(c *configRun, at string, in, out *os.File) int {
	v := newConfigView(c, at, ui.New(out, c.env.get).Color)
	for {
		final, err := tea.NewProgram(v, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen()).Run()
		if err != nil {
			c.errOut.Error(err.Error())
			return 2
		}
		v = final.(configView)
		if !v.openEditor {
			return 0
		}
		v.done, v.openEditor = false, false
		v.note = ""
		if f, err := userconfig.Create(c.home); err != nil {
			v.note = "looprail: " + err.Error()
		} else if err := editFile(f.Resolved, in, out, c.stderr); err != nil {
			v.note = "looprail: " + err.Error()
		}
		v.reload()
	}
}

func (v *configView) reload() {
	settings, err := v.load()
	if err != nil {
		v.note = err.Error()
		return
	}
	v.settings = settings
	v.refilter()
}

func (v *configView) refilter() {
	v.shown = v.shown[:0]
	for i, s := range v.settings {
		if v.filter == "" || strings.Contains(s.Key.Name, strings.ToLower(v.filter)) {
			v.shown = append(v.shown, i)
		}
	}
	v.sel = max(min(v.sel, len(v.shown)-1), 0)
}

func (v *configView) current() (userconfig.Setting, bool) {
	if v.sel < 0 || v.sel >= len(v.shown) {
		return userconfig.Setting{}, false
	}
	return v.settings[v.shown[v.sel]], true
}

func (v configView) Init() tea.Cmd { return nil }

func (v configView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		v.width = msg.Width
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			v.done = true
			return v, tea.Quit
		}
		switch {
		case v.editing:
			v.valueKey(msg)
		case v.typing:
			v.filterKey(msg)
		default:
			v.tableKey(msg)
		}
		if v.done {
			return v, tea.Quit
		}
	}
	return v, nil
}

func (v *configView) tableKey(k tea.KeyMsg) {
	v.note = ""
	switch k.String() {
	case "up", "k":
		v.sel = max(v.sel-1, 0)
	case "down", "j":
		v.sel = max(min(v.sel+1, len(v.shown)-1), 0)
	case "home", "g":
		v.sel = 0
	case "end", "G":
		v.sel = max(len(v.shown)-1, 0)
	case "enter":
		s, ok := v.current()
		if !ok {
			return
		}
		if v.readOnly {
			v.note = "The file is managed and read-only: change it where it is managed."
			return
		}
		v.editing, v.input = true, ""
		if s.Source.Kind == userconfig.SourceFile {
			v.input = userconfig.Format(s.Value)
		}
	case "u":
		s, ok := v.current()
		if !ok {
			return
		}
		if v.readOnly {
			v.note = "The file is managed and read-only: change it where it is managed."
			return
		}
		if err := v.write(func(e *userconfig.Editor) error { return e.Unset(s.Key.Name) }); err != nil {
			v.note = err.Error()
			return
		}
		v.reload()
		v.note = fmt.Sprintf("Unset %s: the default, %s, is in force unless something outranks it.", s.Key.Name, s.Key.Default)
	case "/":
		v.typing = true
	case "e":
		if v.readOnly {
			v.note = "The file is managed and read-only: change it where it is managed."
			return
		}
		v.done, v.openEditor = true, true
	case "esc":
		if v.filter != "" {
			v.filter = ""
			v.refilter()
			return
		}
		v.done = true
	case "q":
		v.done = true
	}
}

func (v *configView) filterKey(k tea.KeyMsg) {
	switch k.Type {
	case tea.KeyEsc:
		v.typing, v.filter = false, ""
	case tea.KeyEnter:
		v.typing = false
	case tea.KeyTab:
		v.filter = completeWord(v.filter, userconfig.Names())
	case tea.KeyBackspace:
		if v.filter == "" {
			v.typing = false
			return
		}
		r := []rune(v.filter)
		v.filter = string(r[:len(r)-1])
	case tea.KeyRunes:
		v.filter += string(k.Runes)
	case tea.KeyUp, tea.KeyDown:
		v.tableKey(k)
		return
	default:
		return
	}
	v.sel = 0
	v.refilter()
}

func (v *configView) valueKey(k tea.KeyMsg) {
	s, _ := v.current()
	switch k.Type {
	case tea.KeyEsc:
		v.editing = false
	case tea.KeyEnter:
		value, err := s.Key.Parse(v.input)
		if err != nil {
			v.note = err.Error()
			return
		}
		if err := v.write(func(e *userconfig.Editor) error { return e.Set(s.Key.Name, value) }); err != nil {
			v.note = err.Error()
			return
		}
		v.editing = false
		v.reload()
		v.note = fmt.Sprintf("Set %s to %s.", s.Key.Name, userconfig.Format(value))
		if now, ok := v.current(); ok && now.Source.Kind != userconfig.SourceFile {
			v.note += fmt.Sprintf(" %s outranks it: %s is in force.", now.Source, now.Text())
		}
	case tea.KeyTab:
		v.input = completeValue(s.Key, v.input)
	case tea.KeyBackspace:
		if r := []rune(v.input); len(r) > 0 {
			v.input = string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		v.input = ""
	case tea.KeySpace:
		v.input += " "
	case tea.KeyRunes:
		v.input += string(k.Runes)
	}
}

// completeValue completes the value being typed for k: true or false for a
// boolean, and the last event of notify.events.
func completeValue(k userconfig.Key, input string) string {
	switch {
	case k.Type == userconfig.Bool:
		return completeWord(input, []string{"true", "false"})
	case k.Name == "notify.events":
		i := strings.LastIndex(input, ",")
		head, last := input[:i+1], input[i+1:]
		minus := strings.HasPrefix(last, "-")
		word := completeWord(strings.TrimPrefix(last, "-"), notifyWords())
		if minus {
			word = "-" + word
		}
		return head + word
	}
	return input
}

// notifyWords are the words notify.events takes.
func notifyWords() []string {
	return append([]string{"default", "all", notify.GroupNeedsInput, notify.GroupError, notify.GroupDone}, notify.Keys()...)
}

// completeWord is prefix completed to the longest start every word that
// begins with it shares.
func completeWord(prefix string, words []string) string {
	var match []string
	for _, w := range words {
		if strings.HasPrefix(w, prefix) {
			match = append(match, w)
		}
	}
	if len(match) == 0 {
		return prefix
	}
	common := match[0]
	for _, m := range match[1:] {
		for !strings.HasPrefix(m, common) {
			common = common[:len(common)-1]
		}
	}
	return common
}

// settingMark is a setting's mark and a space: ✓ set in the file, ○ the
// default, and ↑ something that outranks the file. Plain, it is none: ↑'s
// plain form, new, would misread, and the source column says the same.
func settingMark(o *ui.Out, s userconfig.Setting) string {
	if !o.Color {
		return ""
	}
	switch s.Source.Kind {
	case userconfig.SourceFile, userconfig.SourceLegacy:
		return o.Paint(ui.Good, ui.Pass.Glyph) + " "
	case userconfig.SourceDefault:
		return o.Faint(ui.Skip.Glyph) + " "
	}
	return o.Paint(ui.News, ui.Newer.Glyph) + " "
}

func (v configView) View() string {
	o := v.out
	dot := " " + o.Sym(ui.Dot) + " "
	var b strings.Builder
	title := v.title
	if v.readOnly {
		title += dot + "managed, read-only"
	}
	b.WriteString(o.Bold("looprail config") + o.Faint(dot+title) + "\n")
	if v.typing || v.filter != "" {
		b.WriteString("/" + v.filter)
		if v.typing {
			b.WriteString("█")
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	pad := 0
	for _, s := range v.settings {
		pad = max(pad, len(s.Key.Name))
	}
	for i, idx := range v.shown {
		s := v.settings[idx]
		cursor := "  "
		if i == v.sel {
			cursor = o.Bold(">") + " "
		}
		value := s.Text()
		if v.editing && i == v.sel {
			value = v.input + "█"
		} else if s.Value == nil {
			value = o.Faint(value)
		}
		fmt.Fprintf(&b, "%s%s%-*s  %s  %s\n", cursor, settingMark(o, s), pad, s.Key.Name, value, o.Faint(s.Source.String()))
	}
	if s, ok := v.current(); ok {
		b.WriteString("\n" + s.Key.Doc + "\n")
		b.WriteString(o.Faint("default "+s.Key.Default+dot+s.Key.Order()) + "\n")
		if s.FileSource != nil {
			b.WriteString(o.Faint("the file has "+userconfig.Format(s.File)+", which "+s.Source.String()+" outranks") + "\n")
		}
	}
	if v.note != "" {
		b.WriteString("\n" + v.note + "\n")
	}
	keys := []string{"↑/↓ move", "enter change", "u unset", "/ filter", "e $EDITOR", "q quit"}
	switch {
	case v.editing:
		keys = []string{"enter save", "tab complete", "esc cancel"}
	case v.typing:
		keys = []string{"tab complete", "enter keep", "esc clear"}
	case v.readOnly:
		keys = []string{"↑/↓ move", "/ filter", "q quit"}
	}
	b.WriteString("\n" + o.Faint(strings.Join(keys, dot)))
	return b.String()
}
