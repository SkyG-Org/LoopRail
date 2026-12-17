package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The offer to update the files comes before the looprail loads, so before
// the run has a design or a step: the requests pane draws it as a screen of
// its own, the box taking every line the view would. It says which spec the
// looprail declares and which this looprail reads, then each file the run
// would load with its counts, the step that runs it, what writing it meets
// and the places it leaves by hand with their step of the guide. An offer
// taller than the box scrolls with the detail view's keys, its choices kept
// on the last line. u updates,
// d shows the diff of each file, one after the other, scrolled with the
// keys the detail view uses, and c cancels. Once the design comes the run
// view takes over, and the confirmation follows.

// migrateState is the offer being answered: the file whose diff shows, -1
// at the offer, and the scroll of the diff and of the offer, which keeps
// its own while a diff shows.
type migrateState struct {
	diff        int
	diffScroll  scroll
	offerScroll scroll
}

// scroll is the first line shown of a text taller than its box, the lines
// the box last had for it, and whether the text was taller.
type scroll struct {
	top, rows int
	over      bool
}

// key moves the scroll with the keys the detail view uses, and says if k
// was one of them.
func (s *scroll) key(k tea.KeyMsg) bool {
	page := max(s.rows-1, 1)
	switch k.String() {
	case "down", "j":
		s.top++
	case "up", "k":
		s.top--
	case "pgdown", "ctrl+d":
		s.top += page
	case "pgup", "ctrl+u":
		s.top -= page
	case "g", "home":
		s.top = 0
	case "G", "end":
		s.top = 1 << 30
	default:
		return false
	}
	s.top = max(s.top, 0)
	return true
}

// window is the lines of text the box shows in rows lines, from top, which
// it keeps in range.
func (s *scroll) window(text []string, rows int) []string {
	s.rows = max(rows, 1)
	s.over = len(text) > s.rows
	s.top = min(s.top, max(len(text)-s.rows, 0))
	return text[s.top:min(s.top+s.rows, len(text))]
}

// offerOf is the state of the offer, made when it is first shown.
func (p *requestsPane) offerOf() *migrateState {
	if p.offer == nil {
		p.offer = &migrateState{diff: -1}
	}
	return p.offer
}

// settleOffer forgets the offer once it closed.
func (p *requestsPane) settleOffer(run *runmodel.Run) {
	if run.Request(runmodel.KindMigrate) == nil {
		p.offer = nil
	}
}

// offerScreen says the box draws the offer as a screen of its own: the box
// has the keys, and no design has come for the run view to show.
func offerScreen(st *State, boxed bool) bool {
	r := current(st)
	return boxed && r != nil && (r.Kind == runmodel.KindMigrate && st.Run.Design == nil || r.Kind == runmodel.KindAuthorize)
}

// migrateKey takes a key of the offer, or of the diff it shows. back says
// Esc left the box, to answer later.
func (p *requestsPane) migrateKey(k tea.KeyMsg, r *runmodel.Request, st *State) (tea.Cmd, bool) {
	s := p.offerOf()
	if s.diff >= 0 {
		s.diffKey(k, len(r.Migrate.Files))
		return nil, false
	}
	if s.offerScroll.key(k) {
		return nil, false
	}
	switch k.String() {
	case "esc":
		return nil, true
	case "u", "c":
		update := k.String() == "u"
		return p.send(st, r, func(m events.ReplyMeta) any {
			return events.MigrateReply{ReplyMeta: m, Migrate: &events.MigrateChoice{Update: update}}
		}), false
	case "d":
		if len(r.Migrate.Files) > 0 {
			s.diff, s.diffScroll = 0, scroll{}
		}
	}
	return nil, false
}

// diffKey scrolls the diff, moves to the next or previous of files, and
// goes back to the offer with Esc. An offer with no files, as one that
// replaced the offer the diff was of, has no diff to show: the offer comes
// back.
func (s *migrateState) diffKey(k tea.KeyMsg, files int) {
	if files <= 0 {
		s.diff = -1
		return
	}
	if s.diffScroll.key(k) {
		return
	}
	switch k.String() {
	case "esc":
		s.diff = -1
	case ">", "tab", "right":
		s.diff, s.diffScroll = (s.diff+1)%files, scroll{}
	case "<", "shift+tab", "left":
		s.diff, s.diffScroll = (s.diff+files-1)%files, scroll{}
	}
}

// migrateBody is the offer, or the diff it shows, in at most height lines.
func (p *requestsPane) migrateBody(r *runmodel.Request, width, height int) []string {
	s := p.offerOf()
	if s.diff >= 0 && s.diff < len(r.Migrate.Files) {
		return s.diffBody(r.Migrate, height)
	}
	return s.offerScroll.offer(offerBody(r.Migrate, width), height)
}

// offer is the lines of the offer in at most height lines. When they do not
// fit, the choices stay on the last line, and the line above them says
// which lines show and that the arrows scroll the rest.
func (s *scroll) offer(lines []string, height int) []string {
	if len(lines) <= height {
		s.over, s.top = false, 0
		return lines
	}
	choices := lines[len(lines)-1]
	text := lines[:len(lines)-1]
	if height < 3 {
		return append(s.window(text, height-1), choices)[max(2-height, 0):]
	}
	shown := s.window(text, height-2)
	where := fmt.Sprintf("lines %d–%d of %d · ↑/↓ scroll", s.top+1, s.top+len(shown), len(text))
	return append(append(shown, faint.Render(where)), choices)
}

// offerBody is the whole offer, the files that will not load once updated
// after the files to update, the choices on its last line, each line
// wrapped to width so a long path shows whole.
func offerBody(m *events.Migrate, width int) []string {
	lines := wrapIndented(fmt.Sprintf("%s loads files as old as spec %s; this looprail reads %s.", m.File, m.From, majorOf(m.To)), "", width)
	lines = append(lines, wrapIndented(faint.Render("Nothing runs until you answer. Updating writes spec "+m.To+" to each file the run loads:"), "", width)...)
	lines = append(lines, "")
	w := 0
	for _, f := range m.Files {
		w = max(w, len([]rune(f.Path)))
	}
	for _, f := range m.Files {
		lines = append(lines, wrapIndented(labelStyle.Render(padTo(f.Path, w))+"  "+f.Counts()+"  "+faint.Render(runBy(f)), "  ", width)...)
		if notes := fileNotes(f); len(notes) > 0 {
			lines = append(lines, wrapIndented(faint.Render(strings.Join(notes, " · ")), "    ", width)...)
		}
		if f.Unwritable() {
			lines = append(lines, wrapIndented(errStyle.Render("! "+f.Path+" cannot be written"), "    ", width)...)
		}
		if len(f.Places) > 0 {
			lines = append(lines, "    "+askStyle.Render("left by hand:"))
			for _, pl := range f.Places {
				lines = append(lines, wrapIndented(placeText(pl), "      ", width)...)
			}
		}
	}
	if len(m.Warnings) > 0 {
		lines = append(lines, "", askStyle.Render("Still does not load once updated:"))
		for _, wn := range m.Warnings {
			lines = append(lines, wrapIndented(errStyle.Render("! "+wn.Line()), "  ", width)...)
			for _, l := range wn.Listed() {
				lines = append(lines, wrapIndented(errStyle.Render(l), "    ", width)...)
			}
		}
	}
	var keys []string
	for _, a := range m.Actions() {
		keys = append(keys, choiceMark.Render("["+a.Key+"]")+" "+labelStyle.Render(a.Label))
	}
	return append(lines, "", strings.Join(keys, "   "))
}

// wrapIndented is text wrapped to what width leaves after indent, but to
// no fewer than 20 columns, each line after indent.
func wrapIndented(text, indent string, width int) []string {
	lines := strings.Split(wrap(text, max(width-len(indent), 20)), "\n")
	for i, l := range lines {
		lines[i] = indent + strings.TrimRight(l, " ")
	}
	return lines
}

// majorOf is a spec version's major, as 1.x.
func majorOf(version string) string {
	major, _, _ := strings.Cut(version, ".")
	return major + ".x"
}

// runBy names what runs a file: the looprail the run was started on, or
// the step that runs it.
func runBy(f events.MigrateFile) string {
	if f.Step == "" {
		return "the looprail"
	}
	return "run by step " + f.Step
}

// fileNotes are what writing a file meets: changes git has not committed,
// and the copy it gets first.
func fileNotes(f events.MigrateFile) []string {
	var notes []string
	if f.Uncommitted() {
		notes = append(notes, "tracked by git, with uncommitted changes")
	}
	if f.Backup != "" {
		notes = append(notes, "backed up to "+f.Backup+" first")
	}
	return notes
}

// placeText is a place left by hand, where it is and its step of the guide.
func placeText(pl events.MigratePlace) string {
	var at []string
	if pl.Line > 0 {
		at = append(at, fmt.Sprintf("line %d", pl.Line))
	}
	if pl.Field != "" {
		at = append(at, pl.Field)
	}
	text := pl.Text + " (guide step " + pl.Fix + ")"
	if len(at) == 0 {
		return text
	}
	return strings.Join(at, ", ") + ": " + text
}

var (
	diffAdd  = lipgloss.NewStyle().Foreground(goodColor)
	diffHunk = lipgloss.NewStyle().Foreground(commandColor)
)

// diffBody is the diff of the file shown, from its line top, in at most
// height lines under its title.
func (s *migrateState) diffBody(m *events.Migrate, height int) []string {
	f := m.Files[s.diff]
	title := labelStyle.Render(fmt.Sprintf("Diff %d of %d · %s", s.diff+1, len(m.Files), f.Path)) + " " + faint.Render("· esc goes back to the offer")
	diff := strings.Split(strings.TrimRight(f.Diff, "\n"), "\n")
	if f.Diff == "" {
		diff = []string{faint.Render("No automatic step changes this file.")}
	}
	lines := []string{title}
	for _, l := range s.diffScroll.window(diff, height-1) {
		switch {
		case f.Diff == "", strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"):
			lines = append(lines, labelStyle.Render(l))
		case strings.HasPrefix(l, "+"):
			lines = append(lines, diffAdd.Render(l))
		case strings.HasPrefix(l, "-"):
			lines = append(lines, errStyle.Render(l))
		case strings.HasPrefix(l, "@@"):
			lines = append(lines, diffHunk.Render(l))
		default:
			lines = append(lines, l)
		}
	}
	return lines
}

// migrateHints are the keys the footer names while the box shows the offer,
// or the diff it shows.
func (p *requestsPane) migrateHints(r *runmodel.Request) []string {
	s := p.offerOf()
	if s.diff >= 0 {
		hints := []string{"esc back to the offer", "↑/↓ scroll", "pgup/pgdn page"}
		if len(r.Migrate.Files) > 1 {
			hints = append(hints, "</> file")
		}
		return hints
	}
	var hints []string
	for _, a := range r.Migrate.Actions() {
		hints = append(hints, a.Key+" "+a.Label)
	}
	if s.offerScroll.over {
		hints = append(hints, "↑/↓ scroll")
	}
	return append(hints, "esc answer later")
}

// offerFiles names what the offer updates, as looprail.toml and 1 more file
// from spec 0.9.0 to 1.0.0.
func offerFiles(m *events.Migrate) string {
	files := m.File
	if n := len(m.Files) - 1; n > 0 {
		files += fmt.Sprintf(" and %d more file", n)
		if n > 1 {
			files += "s"
		}
	}
	return files + " from spec " + m.From + " to " + m.To
}

// offerCounts are the counts of every file together.
func offerCounts(m *events.Migrate) string {
	var all events.MigrateFile
	for _, f := range m.Files {
		all.Automatic += f.Automatic
		all.ByHand += f.ByHand
	}
	return all.Counts()
}
