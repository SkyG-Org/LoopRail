package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
)

// The trail pane is the page's trail: every record of the run, as the
// content reader reads them from logs/, in episodes, each step run's
// records under a header that folds, or flat, one record a line with its
// time, step, source and kind. Opening a step in the steps pane scopes it
// to the step, and w widens it to the run again. It sticks to the newest
// record until the reader moves off it, and holds a bounded window of
// records: moving past either end of the window reads the next page from
// the folder. / searches the records of the scope through the reader's
// search, and n and N walk the hits, older and newer.
var trailKeys = struct {
	Down, Up, PageDown, PageUp, Top, Bottom, Fold, Open, Search, Next, Prev, View, Widen, Pane, Back key.Binding
}{
	Down:     key.NewBinding(key.WithKeys("j", "down"), key.WithHelp("j/k", "move")),
	Up:       key.NewBinding(key.WithKeys("k", "up")),
	PageDown: key.NewBinding(key.WithKeys("ctrl+d", "pgdown")),
	PageUp:   key.NewBinding(key.WithKeys("ctrl+u", "pgup")),
	Top:      key.NewBinding(key.WithKeys("home"), key.WithHelp("gg/G", "ends")),
	Bottom:   key.NewBinding(key.WithKeys("G", "end")),
	Fold:     key.NewBinding(key.WithKeys("z"), key.WithHelp("za", "fold")),
	Open:     key.NewBinding(key.WithKeys("o", "enter"), key.WithHelp("o", "open")),
	Search:   key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
	Next:     key.NewBinding(key.WithKeys("n"), key.WithHelp("n/N", "hits")),
	Prev:     key.NewBinding(key.WithKeys("N")),
	View:     key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "flat/episodes")),
	Widen:    key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "whole run")),
	Pane:     key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "fold the trail")),
	Back:     key.NewBinding(key.WithKeys("esc")),
}

// trailWindow is the most records the pane holds, and trailPage the most
// a page back or forward, or of the search's hits, reads at a time.
const (
	trailWindow = 400
	trailPage   = 100
)

func init() {
	panes.Register(PaneDef{Name: "trail", Place: PlaceSide, Order: 10,
		Keys: []key.Binding{trailKeys.Down, trailKeys.Up, trailKeys.Top, trailKeys.Fold, trailKeys.Open,
			trailKeys.Search, trailKeys.Next, trailKeys.View, trailKeys.Widen, trailKeys.Pane},
		New: func() Pane { return newTrailPane(trailWindow, trailPage) }})
}

// trailRec is a record the pane holds, with its ID.
type trailRec struct {
	rec content.Record
	id  string
}

func trailRecs(recs []content.Record) []trailRec {
	out := make([]trailRec, len(recs))
	for i, r := range recs {
		out[i] = trailRec{rec: r, id: content.RecordID(r)}
	}
	return out
}

// fromNewest holds recs, newest first as a trail page gives them, oldest
// first.
func fromNewest(recs []content.Record) []trailRec {
	out := trailRecs(recs)
	slices.Reverse(out)
	return out
}

type trailPane struct {
	window, page int
	// reader is the reader the records were read with.
	reader *content.Reader
	// scope is the step the trail shows, as the steps pane names it, ""
	// for the whole run, and step the records' step it reads for it.
	scope, step string
	flat        bool
	// shut says t folded the pane to its head.
	shut bool
	// recs are the records held, oldest first. before is the ID of the
	// oldest when older ones are in the folder, after that of the newest
	// when newer ones are, "" otherwise.
	recs          []trailRec
	before, after string
	err           error
	// follow says the selection sticks to the newest record. sel is the
	// selected row, by its rowID, and top the first row drawn.
	follow bool
	sel    string
	top    int
	height int
	// folded are the episodes za folded, by their key.
	folded map[string]bool
	// whole is the record o opened, drawn whole from its line wholeTop.
	whole    *content.Record
	wholeTop int
	// chord is the first key of gg or za.
	chord string
	// gen counts the reads of the window, so a poll that a later read
	// overtook is dropped; polling says one is under way.
	gen     int
	polling bool
	find    trailFind
}

// trailFind is the search: the text, its hits held, newest first, the
// cursor of the older ones in the folder, the count of every hit, and
// the hit selected.
type trailFind struct {
	typing bool
	input  textinput.Model
	q      string
	hits   []trailRec
	before string
	count  int
	capped bool
	at     int
	err    error
}

// trailPolledMsg is what a poll for the records written after the window
// read.
type trailPolledMsg struct {
	pane *trailPane
	gen  int
	recs []content.Record
	more bool
	err  error
}

func newTrailPane(window, page int) *trailPane {
	return &trailPane{window: max(window, 2), page: max(min(page, window-1), 1), follow: true, folded: map[string]bool{}}
}

func (p *trailPane) filter() content.TrailFilter { return content.TrailFilter{Step: p.step} }

func (p *trailPane) Update(msg tea.Msg, st *State) tea.Cmd {
	if st.Reader != nil && p.reader != st.Reader {
		p.reader = st.Reader
		p.newest()
	}
	switch msg := msg.(type) {
	case OpenMsg:
		p.scopeTo(st, msg.Step)
	case trailPolledMsg:
		p.polled(msg)
	case clockMsg, changedMsg:
		return p.poll()
	case tea.KeyMsg:
		return p.key(msg, st)
	default:
		if p.find.typing {
			var cmd tea.Cmd
			p.find.input, cmd = p.find.input.Update(msg)
			return cmd
		}
	}
	return nil
}

// scopeTo shows the records of the step at path, or of the whole run for
// "", from the newest.
func (p *trailPane) scopeTo(st *State, path string) {
	p.scope, p.step = path, stepFilter(st.Run, path)
	p.find = trailFind{}
	p.whole = nil
	p.newest()
}

// stepFilter is the records' step a path of the steps pane reads: the
// name its events give it, as review[0]/check for review/check when one
// item ran it, else the path, whose records hold every run of it.
func stepFilter(run *runmodel.Run, path string) string {
	var names []string
	for _, s := range run.Executions(path) {
		if !slices.Contains(names, s.Name) {
			names = append(names, s.Name)
		}
	}
	if len(names) == 1 {
		return names[0]
	}
	return path
}

// take holds page, newest first as Trail gives it, as the window.
func (p *trailPane) take(page content.TrailPage, err error) {
	p.gen++
	if err != nil {
		p.recs, p.before, p.after, p.err = nil, "", "", err
		return
	}
	p.recs, p.before, p.after, p.err = fromNewest(page.Records), page.Before, page.After, nil
}

// newest reads the newest window of the scope and follows it.
func (p *trailPane) newest() {
	if p.reader == nil {
		return
	}
	p.take(p.reader.Trail(content.TrailQuery{Filter: p.filter(), Limit: p.window}))
	p.follow, p.sel = true, ""
}

// oldest reads the window the scope begins with.
func (p *trailPane) oldest() {
	recs, after, err := p.reader.TrailOldest(p.filter(), p.window)
	p.gen++
	if err != nil {
		p.recs, p.before, p.after, p.err = nil, "", "", err
		return
	}
	p.recs, p.before, p.after, p.err = trailRecs(recs), "", after, nil
	p.follow = false
}

// older reads the page before the window into it, dropping its newest
// records past the window.
func (p *trailPane) older() {
	page, err := p.reader.Trail(content.TrailQuery{Filter: p.filter(), Before: p.before, Limit: p.page})
	if err != nil {
		p.err = err
		return
	}
	p.gen++
	p.recs, p.before = append(fromNewest(page.Records), p.recs...), page.Before
	if over := len(p.recs) - p.window; over > 0 {
		p.recs = p.recs[:p.window]
		p.after, p.follow = p.recs[len(p.recs)-1].id, false
	}
}

// newer reads the page after the window into it, dropping its oldest
// records past the window.
func (p *trailPane) newer() {
	page, err := p.reader.Trail(content.TrailQuery{Filter: p.filter(), After: p.after, Limit: p.page})
	if err != nil {
		p.err = err
		return
	}
	p.gen++
	p.recs, p.after = append(p.recs, fromNewest(page.Records)...), page.After
	p.trimFront()
}

func (p *trailPane) trimFront() {
	if over := len(p.recs) - p.window; over > 0 {
		p.recs = p.recs[over:]
		p.before = p.recs[0].id
	}
}

// poll reads, apart from the program, the records written after the
// window holds the newest: as many as the window has room for, or every
// one while it follows, whose oldest it then drops.
func (p *trailPane) poll() tea.Cmd {
	if p.reader == nil || p.polling || p.after != "" {
		return nil
	}
	reader, f, gen, last := p.reader, p.filter(), p.gen, ""
	if len(p.recs) > 0 {
		last = p.recs[len(p.recs)-1].id
	}
	limit := p.window
	if !p.follow {
		limit = max(p.window-len(p.recs), 1)
	}
	p.polling = true
	return func() tea.Msg {
		recs, more, err := reader.TrailNewer(f, last, limit)
		return trailPolledMsg{pane: p, gen: gen, recs: recs, more: more, err: err}
	}
}

func (p *trailPane) polled(m trailPolledMsg) {
	if m.pane != p {
		return
	}
	p.polling = false
	if m.gen != p.gen || m.err != nil || len(m.recs) == 0 {
		return
	}
	if len(p.recs) == 0 || p.follow && m.more {
		p.newest()
		return
	}
	more := m.more
	recs := m.recs
	if room := p.window - len(p.recs); !p.follow && len(recs) > room {
		recs, more = recs[:max(room, 0)], true
	}
	p.recs = append(p.recs, trailRecs(recs)...)
	if p.follow {
		p.trimFront()
	} else if more {
		p.after = p.recs[len(p.recs)-1].id
	}
}

// trailEpisode is one step run of the window: its records' step, loop and
// item, and its records' indexes in the window.
type trailEpisode struct {
	key  string
	step string
	loop int
	item *int
	recs []int
}

func episodeKey(r content.Record) string {
	k := r.Step + "~" + strconv.Itoa(r.Loop)
	if r.Item != nil {
		k += "~" + strconv.Itoa(*r.Item)
	}
	return k
}

// episodes are the step runs of the window, in the order their first
// record was written.
func (p *trailPane) episodes() []*trailEpisode {
	var out []*trailEpisode
	at := map[string]*trailEpisode{}
	for i, r := range p.recs {
		k := episodeKey(r.rec)
		e := at[k]
		if e == nil {
			e = &trailEpisode{key: k, step: r.rec.Step, loop: r.rec.Loop, item: r.rec.Item}
			at[k] = e
			out = append(out, e)
		}
		e.recs = append(e.recs, i)
	}
	return out
}

// trailRow is one row of the pane: a record, or an episode's header,
// whose rec is -1.
type trailRow struct {
	id  string
	rec int
	ep  *trailEpisode
}

func recRow(id string) string      { return "r" + id }
func episodeRow(key string) string { return "e" + key }

// rows are the rows drawn: in flat, a record each; in episodes, each
// episode's header and, unless it is folded, its records.
func (p *trailPane) rows() []trailRow {
	var out []trailRow
	if p.flat {
		for i, r := range p.recs {
			out = append(out, trailRow{id: recRow(r.id), rec: i})
		}
		return out
	}
	for _, e := range p.episodes() {
		out = append(out, trailRow{id: episodeRow(e.key), rec: -1, ep: e})
		if p.folded[e.key] {
			continue
		}
		for _, i := range e.recs {
			out = append(out, trailRow{id: recRow(p.recs[i].id), rec: i, ep: e})
		}
	}
	return out
}

// index is the selected row of rows: the last while following or when the
// selected one is gone.
func (p *trailPane) index(rows []trailRow) int {
	if !p.follow {
		if i := slices.IndexFunc(rows, func(r trailRow) bool { return r.id == p.sel }); i >= 0 {
			return i
		}
	}
	return len(rows) - 1
}

func (p *trailPane) key(k tea.KeyMsg, st *State) tea.Cmd {
	if p.find.typing {
		return p.typed(k)
	}
	if p.whole != nil {
		p.wholeKey(k)
		return nil
	}
	chord := p.chord
	p.chord = ""
	s := k.String()
	switch {
	case key.Matches(k, trailKeys.Pane):
		p.shut = !p.shut
	case p.shut || p.reader == nil:
	case chord == "g" && s == "g", key.Matches(k, trailKeys.Top):
		p.toTop()
	case chord == "z" && s == "a":
		p.fold()
	case s == "g" || s == "z":
		p.chord = s
	case key.Matches(k, trailKeys.Down):
		p.move(1)
	case key.Matches(k, trailKeys.Up):
		p.move(-1)
	case key.Matches(k, trailKeys.PageDown):
		p.move(max(p.height-2, 1))
	case key.Matches(k, trailKeys.PageUp):
		p.move(-max(p.height-2, 1))
	case key.Matches(k, trailKeys.Bottom):
		p.toBottom()
	case key.Matches(k, trailKeys.Open):
		p.open()
	case key.Matches(k, trailKeys.Search):
		p.find.typing = true
		p.find.input = textinput.New()
		p.find.input.Prompt = "/"
		p.find.input.SetValue(p.find.q)
		p.find.input.CursorEnd()
		return p.find.input.Focus()
	case key.Matches(k, trailKeys.Next):
		p.next(1)
	case key.Matches(k, trailKeys.Prev):
		p.next(-1)
	case key.Matches(k, trailKeys.View):
		p.flat = !p.flat
	case key.Matches(k, trailKeys.Widen):
		p.scopeTo(st, "")
	case key.Matches(k, trailKeys.Back):
		p.find = trailFind{}
	}
	return nil
}

// move moves the selection by rows, reading the page before or after the
// window when it moves past an end of it. The selection follows once it
// is on the newest record.
func (p *trailPane) move(by int) {
	rows := p.rows()
	if len(rows) == 0 {
		return
	}
	i := p.index(rows)
	p.sel = rows[i].id
	p.follow = false
	switch to := i + by; {
	case to < 0 && p.before != "":
		p.older()
	case to >= len(rows) && p.after != "":
		p.newer()
	}
	rows = p.rows()
	i = p.index(rows)
	to := min(max(i+by, 0), len(rows)-1)
	p.sel = rows[to].id
	p.follow = to == len(rows)-1 && p.after == ""
}

// toTop selects the scope's first record, reading the window it begins
// with when the window holds a later one.
func (p *trailPane) toTop() {
	if p.before != "" {
		p.oldest()
	}
	p.follow = false
	if rows := p.rows(); len(rows) > 0 {
		p.sel = rows[0].id
	}
}

// toBottom selects the newest record and follows it.
func (p *trailPane) toBottom() {
	if p.after != "" {
		p.newest()
	}
	p.follow, p.sel = true, ""
}

// fold folds the selected row's episode, or opens it again.
func (p *trailPane) fold() {
	rows := p.rows()
	if len(rows) == 0 || p.flat {
		return
	}
	e := rows[p.index(rows)].ep
	if p.folded[e.key] {
		delete(p.folded, e.key)
	} else {
		p.folded[e.key] = true
	}
	p.sel, p.follow = episodeRow(e.key), false
}

// open opens the selected record whole, or folds the selected episode.
func (p *trailPane) open() {
	rows := p.rows()
	if len(rows) == 0 {
		return
	}
	r := rows[p.index(rows)]
	if r.rec < 0 {
		p.fold()
		return
	}
	rec := p.recs[r.rec].rec
	p.whole, p.wholeTop = &rec, 0
}

func (p *trailPane) wholeKey(k tea.KeyMsg) {
	switch {
	case key.Matches(k, trailKeys.Down):
		p.wholeTop++
	case key.Matches(k, trailKeys.Up):
		p.wholeTop = max(p.wholeTop-1, 0)
	case key.Matches(k, trailKeys.Back), key.Matches(k, trailKeys.Open):
		p.whole = nil
	case key.Matches(k, trailKeys.Pane):
		p.whole, p.shut = nil, true
	}
}

// typed takes a key while the search's text is typed: Enter searches,
// Esc leaves the text.
func (p *trailPane) typed(k tea.KeyMsg) tea.Cmd {
	switch k.Type {
	case tea.KeyEnter:
		p.find.typing = false
		if q := strings.TrimSpace(p.find.input.Value()); q != "" {
			p.search(q)
		} else {
			p.find = trailFind{}
		}
		return nil
	case tea.KeyEsc:
		p.find.typing = false
		return nil
	}
	var cmd tea.Cmd
	p.find.input, cmd = p.find.input.Update(k)
	return cmd
}

func (p *trailPane) findFilter() content.TrailFilter {
	f := p.filter()
	f.Text = p.find.q
	return f
}

// search finds q in the records of the scope, and selects the newest hit.
func (p *trailPane) search(q string) {
	p.find = trailFind{q: q, at: -1}
	page, err := p.reader.Trail(content.TrailQuery{Filter: p.findFilter(), Limit: p.page, Count: true})
	if err != nil {
		p.find.err = err
		return
	}
	p.find.hits, p.find.before = trailRecs(page.Records), page.Before
	p.find.count, p.find.capped = page.Count, page.Capped
	if len(p.find.hits) > 0 {
		p.goHit(0)
	}
}

// next walks the hits: n to an older one, read before the oldest held, N
// to a newer one, read after the newest held, and round at either end.
func (p *trailPane) next(dir int) {
	f := &p.find
	if f.q == "" || len(f.hits) == 0 {
		return
	}
	if dir > 0 {
		if f.at+1 >= len(f.hits) && f.before != "" {
			page, err := p.reader.Trail(content.TrailQuery{Filter: p.findFilter(), Before: f.before, Limit: p.page})
			if err != nil {
				f.err = err
				return
			}
			f.hits, f.before = append(f.hits, trailRecs(page.Records)...), page.Before
		}
		if f.at+1 < len(f.hits) {
			p.goHit(f.at + 1)
		} else {
			p.goHit(0)
		}
		return
	}
	if f.at > 0 {
		p.goHit(f.at - 1)
		return
	}
	page, err := p.reader.Trail(content.TrailQuery{Filter: p.findFilter(), After: f.hits[0].id, Limit: p.page, Count: true})
	if err != nil {
		f.err = err
		return
	}
	f.count, f.capped = page.Count, page.Capped
	switch {
	case len(page.Records) > 0:
		f.hits = append(trailRecs(page.Records), f.hits...)
		p.goHit(len(page.Records) - 1)
	case f.before == "":
		p.goHit(len(f.hits) - 1)
	}
}

// goHit selects the hit at i, reading the window around it when the
// window does not hold it, and opens its episode.
func (p *trailPane) goHit(i int) {
	p.find.at = i
	hit := p.find.hits[i]
	if !slices.ContainsFunc(p.recs, func(r trailRec) bool { return r.id == hit.id }) {
		p.take(p.reader.Trail(content.TrailQuery{Filter: p.filter(), Around: hit.id, Limit: p.window}))
	}
	delete(p.folded, episodeKey(hit.rec))
	p.sel, p.follow = recRow(hit.id), false
}

func (p *trailPane) View(st *State, width, height int) string {
	p.height = height
	head := p.head()
	if p.shut {
		return head + faint.Render("  folded, t opens it")
	}
	if p.whole != nil {
		return p.wholeView(head, width, height)
	}
	var foot []string
	if p.find.typing {
		foot = append(foot, p.find.input.View())
	}
	body := p.body(st, width, height-1-len(foot))
	return strings.Join(slices.Concat([]string{head}, body, foot), "\n")
}

// head is the pane's title, its scope and view, whether it follows, and
// the search's hits.
func (p *trailPane) head() string {
	scope := "the run"
	if p.scope != "" {
		scope = p.scope
	}
	view := "episodes"
	if p.flat {
		view = "flat"
	}
	parts := []string{titleStyle.Render("Trail"), scope, view}
	if p.follow && p.after == "" {
		parts = append(parts, "following")
	}
	if f := p.find; f.q != "" && !f.typing {
		switch {
		case f.err != nil:
			parts = append(parts, "/"+f.q+": "+f.err.Error())
		case f.count == 0:
			parts = append(parts, "/"+f.q+": no match")
		default:
			n := strconv.Itoa(f.count)
			if f.capped {
				n = "at least " + n
			}
			parts = append(parts, fmt.Sprintf("/%s: %d of %s", f.q, f.at+1, n))
		}
	}
	return strings.Join(parts, " · ")
}

// body is the rows in width, room lines high, with the selected row in
// sight, and a line at either end that says the folder holds more.
func (p *trailPane) body(st *State, width, room int) []string {
	if p.err != nil {
		return []string{faint.Render(p.err.Error())}
	}
	rows := p.rows()
	if len(rows) == 0 {
		if p.reader == nil {
			return []string{faint.Render("The run's records are not read yet.")}
		}
		return []string{faint.Render("No record yet.")}
	}
	var above, below []string
	if p.before != "" {
		above = []string{faint.Render("  older records are in the logs: move up to read them")}
	}
	if p.after != "" {
		below = []string{faint.Render("  newer records are in the logs: move down to read them, G for the newest")}
	}
	room = max(room-len(above)-len(below), 1)
	i := p.index(rows)
	p.top = min(max(p.top, i-room+1), i)
	if p.follow {
		p.top = max(len(rows)-room, 0)
	}
	hits := map[string]bool{}
	for _, h := range p.find.hits {
		hits[h.id] = true
	}
	cut := lipgloss.NewStyle().MaxWidth(width)
	lines := above
	for n, r := range rows[p.top:min(len(rows), p.top+room)] {
		line := cut.Render(p.rowLine(st, r))
		switch {
		case p.top+n == i && st.Focus == "trail":
			line = cursorStyle.Render(line)
		case r.rec >= 0 && hits[p.recs[r.rec].id]:
			line = hitStyle.Render(line)
		}
		lines = append(lines, line)
	}
	return append(lines, below...)
}

var hitStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))

// rowLine is a row as a line: an episode's header, a record under it, or
// in flat a record with its step, source and kind.
func (p *trailPane) rowLine(st *State, r trailRow) string {
	if r.rec < 0 {
		return episodeLine(st, r.ep, p.folded[r.ep.key])
	}
	rec := p.recs[r.rec].rec
	if p.flat {
		return fmt.Sprintf("%s  %-14s %-8s %-8s %s", clockOf(rec), stepLabel(rec), rec.Source, rec.Kind, oneLine(rec.Text))
	}
	return fmt.Sprintf("    %s  %-6s %s", clockOf(rec), recordTag(rec), oneLine(rec.Text))
}

// episodeLine is an episode's header: whether it is folded, its step and
// run, its state while the model's step is on that run, and its count.
func episodeLine(st *State, e *trailEpisode, folded bool) string {
	mark := "▾"
	if folded {
		mark = "▸"
	}
	name := e.step
	if name == "" {
		name = "the run"
	} else if e.item != nil {
		name += "[" + strconv.Itoa(*e.item) + "]"
	}
	parts := []string{mark + " " + titleStyle.Render(name)}
	if e.step != "" {
		parts = append(parts, "run "+strconv.Itoa(e.loop))
	}
	if s := st.Run.Step(e.step); s != nil && e.step != "" && s.Loops == e.loop && e.item == nil {
		word := stepWords[s.Status]
		if style, ok := pillStyles[s.Status]; ok {
			word = style.Render(word)
		}
		parts = append(parts, word)
	}
	n := len(e.recs)
	parts = append(parts, faint.Render(fmt.Sprintf("%d %s", n, map[bool]string{true: "record", false: "records"}[n == 1])))
	return strings.Join(parts, "  ")
}

// stepLabel is a record's step as flat names it: the run's own records as
// run, a for_each item's with its index, a later run with its loop.
func stepLabel(r content.Record) string {
	s := r.Step
	if s == "" {
		s = "run"
	}
	if r.Item != nil {
		s += "[" + strconv.Itoa(*r.Item) + "]"
	}
	if r.Loop > 1 {
		s += "~" + strconv.Itoa(r.Loop)
	}
	return s
}

// recordTags are the short words of a record's kind, as the page tags
// them.
var recordTags = map[string]string{
	"thought": "think", "message": "msg", "output": "out", "stderr": "err", "question": "ask",
}

// recordTag is the tag of a record under its episode: a call by who made
// it, $ for a shell's.
func recordTag(r content.Record) string {
	if r.Kind == "call" {
		switch r.Source {
		case "shell":
			return "$"
		case "agent":
			return "tool"
		}
		return r.Source
	}
	if t, ok := recordTags[r.Kind]; ok {
		return t
	}
	return r.Kind
}

func clockOf(r content.Record) string { return r.At.Local().Format("15:04:05") }

// oneLine is text on one line, its line ends marked.
func oneLine(text string) string {
	return strings.ReplaceAll(strings.TrimSpace(text), "\n", " ⏎ ")
}

// wholeView is the record o opened, whole: its time, step, source and
// kind, its text wrapped to width, and its data, from line wholeTop.
func (p *trailPane) wholeView(head string, width, height int) string {
	r := *p.whole
	lines := []string{head, fmt.Sprintf("%s  %s  %s  %s  %s", clockOf(r), stepLabel(r), r.Source, r.Kind, faint.Render("Esc goes back"))}
	var text []string
	for l := range strings.SplitSeq(strings.TrimRight(r.Text, "\n"), "\n") {
		text = append(text, term.Wrap(l, width)...)
	}
	if d := strings.TrimSpace(string(r.Data)); d != "" && d != "null" {
		text = append(text, "")
		text = append(text, term.Wrap("data: "+d, width)...)
	}
	room := max(height-len(lines), 1)
	p.wholeTop = min(p.wholeTop, max(len(text)-room, 0))
	return strings.Join(append(lines, text[p.wholeTop:min(len(text), p.wholeTop+room)]...), "\n")
}
