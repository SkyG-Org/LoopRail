package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// action is one thing a person can do outside the box of what the run
// asks: its name, the keys that do it, the first of them the one shown,
// where it applies, and the words the footer says it in. The table of them
// is the only place a key outside the box is bound: the key handling, the
// footer, the key sheet (?) and the action list (ctrl+p) are all drawn from
// it. An action with no key is reached through the action list.
type action struct {
	name  string
	keys  []string
	where string
	// hint is the action in the footer, "" to leave it off.
	hint string
	when func(a *app) bool
	do   func(a *app) tea.Cmd
}

// Where an action applies, as the key sheet groups them.
const (
	whereAnywhere = "Anywhere"
	whereView     = "In a view"
	whereStep     = "In a step opened from the steps"
	whereTrail    = "In the Trail"
	whereOperator = "In the Operator"
	whereWait     = "On a wait step that takes a signal, selected or opened"
)

var whereOrder = []string{whereAnywhere, whereView, whereStep, whereWait, whereTrail, whereOperator}

// boxKeys are the keys of the box, which takes them while it is open: the
// key sheet lists them first.
var boxKeys = [][2]string{
	{"↑/↓ tab", "move between the choices, or the fields"},
	{"enter", "confirm a choice, go to the next field, send"},
	{"1-9", "pick a choice by its number, or tick an agent's option"},
	{"y/n", "answer an agent's yes or no question"},
	{"u/d/c", "update the files before the run, show their diff, or cancel"},
	{keyDecline, "let the agent decide its question"},
	{keyProposal, "answer an agent's question with the operator's proposal"},
	{keyAddFile, "add a file to send with an agent's answer"},
	{"←/→", "pick an input's value, or a failure's evidence"},
	{"alt+enter", "a new line in a text field, as ctrl+j"},
	{"pgup/pgdn", "scroll a failure's evidence"},
	{"x", "stop the operator's investigation of a failure"},
	{"ctrl+n", "show the next request, when several wait"},
	{"esc", "answer later, or leave the line typed"},
}

// actionTable is every action outside the box but the ones that show each
// view, which actions makes from the views the screen has. A key does the
// first action that has it and applies, so Enter brings back the box of
// what the run asks while it waits dimmed, and opens what is selected
// otherwise, as o always does.
var actionTable = []action{
	{name: "Answer what the run asks", keys: []string{"a", "enter"}, where: whereAnywhere, hint: "a answer",
		when: func(a *app) bool { return len(a.st.Run.Requests) > 0 && !a.boxed },
		do:   func(a *app) tea.Cmd { a.boxed, a.pending = true, false; return nil }},
	{name: "Release the wait step", keys: []string{"R"}, where: whereWait, hint: "R release",
		when: func(a *app) bool { return a.signalWait() != nil },
		do:   func(a *app) tea.Cmd { a.dialog = signalDialog(a.signalWait(), false); return nil }},
	{name: "Fail the wait step", keys: []string{"F"}, where: whereWait, hint: "F fail",
		when: func(a *app) bool { return a.signalWait() != nil },
		do:   func(a *app) tea.Cmd { a.dialog = signalDialog(a.signalWait(), true); return nil }},
	{name: "Move down", keys: []string{"down", "j"}, where: whereView, hint: "↑/↓ move",
		when: func(a *app) bool { return a.nav() != nil },
		do:   func(a *app) tea.Cmd { a.nav().move(&a.st, 1); return nil }},
	{name: "Move up", keys: []string{"up", "k"}, where: whereView,
		when: func(a *app) bool { return a.nav() != nil },
		do:   func(a *app) tea.Cmd { a.nav().move(&a.st, -1); return nil }},
	{name: "Page down", keys: []string{"pgdown", "ctrl+d"}, where: whereView,
		when: func(a *app) bool { return a.nav() != nil },
		do:   func(a *app) tea.Cmd { return a.nav().page(&a.st, 1) }},
	{name: "Page up", keys: []string{"pgup", "ctrl+u"}, where: whereView,
		when: func(a *app) bool { return a.nav() != nil },
		do:   func(a *app) tea.Cmd { return a.nav().page(&a.st, -1) }},
	{name: "Open what is selected", keys: []string{"enter", "o"}, where: whereView, hint: "enter open",
		when: func(a *app) bool { n := a.nav(); return n != nil && n.opens(&a.st) },
		do:   func(a *app) tea.Cmd { return a.nav().open(&a.st) }},
	{name: "Go back", keys: []string{"esc"}, where: whereView, hint: "esc back",
		when: func(a *app) bool { n := a.nav(); return n != nil && n.backs(&a.st) },
		do:   func(a *app) tea.Cmd { a.nav().back(&a.st); return nil }},
	{name: "Search or filter this view", keys: []string{"/"}, where: whereView, hint: "/ search",
		when: func(a *app) bool { _, ok := a.focusedPane().(searcher); return ok },
		do:   func(a *app) tea.Cmd { return a.focusedPane().(searcher).search(&a.st) }},
	{name: "Show the earlier attempt", keys: []string{"["}, where: whereStep, hint: "[/] attempt",
		when: func(a *app) bool { return a.detail() != nil },
		do:   func(a *app) tea.Cmd { a.detail().attempts(&a.st, -1); return nil }},
	{name: "Show the later attempt", keys: []string{"]"}, where: whereStep,
		when: func(a *app) bool { return a.detail() != nil },
		do:   func(a *app) tea.Cmd { a.detail().attempts(&a.st, 1); return nil }},
	{name: "Show the previous execution or item", keys: []string{"<"}, where: whereStep, hint: "</> item",
		when: func(a *app) bool { return a.detail() != nil },
		do:   func(a *app) tea.Cmd { a.detail().step(&a.st, -1); return nil }},
	{name: "Show the next execution or item", keys: []string{">"}, where: whereStep,
		when: func(a *app) bool { return a.detail() != nil },
		do:   func(a *app) tea.Cmd { a.detail().step(&a.st, 1); return nil }},
	{name: "Go to the oldest record", keys: []string{"g", "home"}, where: whereTrail,
		when: func(a *app) bool { return a.trail() != nil },
		do:   func(a *app) tea.Cmd { a.trail().toTop(); return nil }},
	{name: "Go to the newest record and follow it", keys: []string{"G", "end"}, where: whereTrail, hint: "G newest",
		when: func(a *app) bool { return a.trail() != nil },
		do:   func(a *app) tea.Cmd { a.trail().toBottom(); return nil }},
	{name: "Fold or unfold the episode", keys: []string{"z"}, where: whereTrail, hint: "z fold",
		when: func(a *app) bool { t := a.trail(); return t != nil && !t.flat },
		do:   func(a *app) tea.Cmd { a.trail().fold(); return nil }},
	{name: "Show the next hit, an older one", keys: []string{"n"}, where: whereTrail, hint: "n/N hits",
		when: func(a *app) bool { t := a.trail(); return t != nil && t.find.q != "" },
		do:   func(a *app) tea.Cmd { a.trail().next(1); return nil }},
	{name: "Show the previous hit, a newer one", keys: []string{"N"}, where: whereTrail,
		when: func(a *app) bool { t := a.trail(); return t != nil && t.find.q != "" },
		do:   func(a *app) tea.Cmd { a.trail().next(-1); return nil }},
	{name: "Show the records flat, or in episodes", keys: []string{"v"}, where: whereTrail, hint: "v flat",
		when: func(a *app) bool { return a.trail() != nil },
		do:   func(a *app) tea.Cmd { a.trail().flip(); return nil }},
	{name: "Widen the trail to the whole run", keys: []string{"w"}, where: whereTrail, hint: "w whole run",
		when: func(a *app) bool { t := a.trail(); return t != nil && t.scope != "" },
		do:   func(a *app) tea.Cmd { a.trail().scopeTo(&a.st, ""); return nil }},
	{name: "Ask the operator about the run", where: whereOperator,
		when: func(a *app) bool { return a.operator() != nil && a.st.Run.Ask },
		do:   func(a *app) tea.Cmd { return a.operator().ask(&a.st) }},
	{name: "Have the operator reflect on the run", keys: []string{"r"}, where: whereOperator, hint: "r reflect",
		when: func(a *app) bool { o := a.operator(); return o != nil && o.reflectOffered(&a.st) },
		do:   func(a *app) tea.Cmd { return a.operator().reflectNow(&a.st) }},
	{name: "Stop the operator's turn selected", keys: []string{"x"}, where: whereOperator, hint: "x stop the turn",
		when: func(a *app) bool { return stoppableOf(a.operator(), &a.st) },
		do:   func(a *app) tea.Cmd { return a.operator().stop(&a.st) }},
	{name: "Show the next view", keys: []string{"tab"}, where: whereAnywhere, hint: "tab view",
		when: func(a *app) bool { return len(a.views()) > 1 },
		do:   func(a *app) tea.Cmd { a.cycle(1); return nil }},
	{name: "Show the previous view", keys: []string{"shift+tab"}, where: whereAnywhere,
		when: func(a *app) bool { return len(a.views()) > 1 },
		do:   func(a *app) tea.Cmd { a.cycle(-1); return nil }},
	{name: "Pause the run", keys: []string{"p"}, where: whereAnywhere, hint: "p pause",
		when: func(a *app) bool { return a.controls() != nil && controlsAvailable(&a.st) && a.st.Run.Pause == "" },
		do:   func(a *app) tea.Cmd { a.controls().toggle(&a.st); return nil }},
	{name: "Resume the run", keys: []string{"p"}, where: whereAnywhere, hint: "p resume",
		when: func(a *app) bool { return a.controls() != nil && controlsAvailable(&a.st) && a.st.Run.Pause != "" },
		do:   func(a *app) tea.Cmd { a.controls().toggle(&a.st); return nil }},
	{name: "Kill the run", keys: []string{"K"}, where: whereAnywhere, hint: "K kill",
		when: func(a *app) bool { return a.controls() != nil && controlsAvailable(&a.st) },
		do:   func(a *app) tea.Cmd { a.dialog = killDialog(); return nil }},
	{name: "Leave this screen", keys: []string{"q", "ctrl+c"}, where: whereAnywhere, hint: "q leave",
		when: func(*app) bool { return true },
		do:   func(a *app) tea.Cmd { return a.leave() }},
	{name: "Show every key", keys: []string{"?"}, where: whereAnywhere,
		when: func(*app) bool { return true },
		do:   func(a *app) tea.Cmd { a.openOverlay(overlayKeys); return nil }},
	{name: "List every action", keys: []string{"ctrl+p"}, where: whereAnywhere,
		when: func(*app) bool { return true },
		do:   func(a *app) tea.Cmd { a.openOverlay(overlayActions); return nil }},
}

// stoppableOf says the operator pane o has a turn selected that a stop
// can end.
func stoppableOf(o *opPane, st *State) bool {
	if o == nil {
		return false
	}
	_, ok := o.stoppable(st)
	return ok
}

// actions are the table and an action that shows each view.
func (a *app) actions() []action {
	out := slices.Clone(actionTable)
	for _, v := range a.views() {
		out = append(out, action{name: "Show " + v, where: whereAnywhere,
			when: func(a *app) bool { return a.view != v && slices.Contains(a.views(), v) },
			do:   func(a *app) tea.Cmd { a.view = v; return nil }})
	}
	return out
}

// do does the first action that key does and that applies.
func (a *app) do(key string) tea.Cmd {
	for _, act := range a.actions() {
		if slices.Contains(act.keys, key) && act.when(a) {
			return act.do(a)
		}
	}
	return nil
}

// keyText is how a key is shown.
func keyText(k string) string {
	switch k {
	case "down":
		return "↓"
	case "up":
		return "↑"
	}
	return k
}

const (
	suffix       = "? keys · ctrl+p actions"
	typingSuffix = "ctrl+p actions"
)

// footer is the few keys that matter now, in one line of width, always
// ending with how to see them all.
func (a *app) footer(width int) string {
	switch {
	case a.overlay == overlayKeys:
		return fit([]string{"↑/↓ scroll", "any other key closes"}, "", width)
	case a.overlay == overlayActions:
		return fit([]string{"type to filter", "↑/↓ choose", "enter does it", "esc closes"}, "", width)
	case a.dialog != nil:
		if a.dialog.list.typing {
			return fit(listHints(a.dialog.list), typingSuffix, width)
		}
		return fit(append(listHints(a.dialog.list)[:3], "esc cancels"), suffix, width)
	case a.boxed && current(&a.st) != nil:
		if a.guarded() {
			return fit([]string{"the run asks something: the keys answer it in a moment"}, "", width)
		}
		hints := a.boxHints()
		if len(a.st.Run.Requests) > 1 {
			hints = append(hints, "ctrl+n next request")
		}
		if a.boxTyping() {
			return fit(hints, typingSuffix, width)
		}
		return fit(hints, suffix, width)
	}
	if t, ok := a.focusedPane().(typer); ok && t.isTyping() {
		return fit([]string{"enter confirms", "esc cancels"}, typingSuffix, width)
	}
	var hints []string
	taken, kept := map[string]bool{}, map[string]bool{}
	for _, act := range a.actions() {
		if !act.when(a) {
			continue
		}
		if hint := freeHint(act, taken); hint != "" && !slices.Contains(hints, hint) {
			hints = append(hints, hint)
			kept[hint] = act.where == whereAnywhere
		}
		for _, k := range act.keys {
			taken[k] = true
		}
	}
	return fitKeeping(hints, kept, suffix, width)
}

// freeHint is act's hint, naming its first key no earlier action that
// applies has taken, as o open while Enter answers; "" when it has none.
func freeHint(act action, taken map[string]bool) string {
	if act.hint == "" || len(act.keys) == 0 || !taken[act.keys[0]] {
		return act.hint
	}
	words, ok := strings.CutPrefix(act.hint, keyText(act.keys[0])+" ")
	if !ok {
		return act.hint
	}
	for _, k := range act.keys[1:] {
		if !taken[k] {
			return keyText(k) + " " + words
		}
	}
	return ""
}

// fit joins hints, then end, dropping the last hints until the line fits
// width.
func fit(hints []string, end string, width int) string { return fitKeeping(hints, nil, end, width) }

// fitKeeping is fit dropping the last hint not kept first, so the keys
// that apply anywhere, as tab and q, outlast those of the view.
func fitKeeping(hints []string, kept map[string]bool, end string, width int) string {
	hints = slices.Clone(hints)
	for {
		parts := slices.Clone(hints)
		if end != "" {
			parts = append(parts, end)
		}
		line := strings.Join(parts, " · ")
		if lipgloss.Width(line) <= width || len(hints) == 0 {
			return lipgloss.NewStyle().MaxWidth(width).Render(line)
		}
		drop := len(hints) - 1
		for i := drop; i >= 0; i-- {
			if !kept[hints[i]] {
				drop = i
				break
			}
		}
		hints = slices.Delete(hints, drop, drop+1)
	}
}

// sheet is the key sheet: the box's keys, then every key of the table by
// where it applies.
func (a *app) sheet() []string {
	lines := []string{titleStyle.Render("Every key"), "", faint.Render("When the run asks something, its box takes the keys:")}
	for _, k := range boxKeys {
		lines = append(lines, fmt.Sprintf("  %-14s %s", k[0], k[1]))
	}
	acts := a.actions()
	for _, where := range whereOrder {
		lines = append(lines, "", faint.Render(where+":"))
		for _, act := range acts {
			if act.where != where || len(act.keys) == 0 {
				continue
			}
			var keys []string
			for _, k := range act.keys {
				keys = append(keys, keyText(k))
			}
			lines = append(lines, fmt.Sprintf("  %-14s %s", strings.Join(keys, " "), act.name))
		}
	}
	return append(lines, "", faint.Render("ctrl+p lists every action that applies here, those with no key among them."))
}

// matches are the actions that apply now whose name holds the filter, but
// the one that lists them.
func (a *app) matches() []action {
	var out []action
	for _, act := range a.actions() {
		if act.name != "List every action" && act.when(a) && strings.Contains(strings.ToLower(act.name), strings.ToLower(a.filter)) {
			out = append(out, act)
		}
	}
	return out
}

// palette is the action list: its filter line, then each action that
// applies, the one selected marked.
func (a *app) palette(height int) []string {
	lines := []string{titleStyle.Render("Actions") + "  > " + a.filter + choiceMark.Render("▌"), ""}
	list := a.matches()
	if len(list) == 0 {
		return append(lines, faint.Render("  No action that applies here matches."))
	}
	room := max(height-len(lines), 1)
	top := min(max(a.pal-room+1, 0), max(len(list)-room, 0))
	for i, act := range list[top:min(len(list), top+room)] {
		key := ""
		if len(act.keys) > 0 {
			key = keyText(act.keys[0])
		}
		row := fmt.Sprintf("  %-44s %s", act.name, faint.Render(key))
		if top+i == a.pal {
			row = choiceMark.Render("▸") + " " + choiceOn.Render(fmt.Sprintf("%-44s", act.name)) + " " + faint.Render(key)
		}
		lines = append(lines, row)
	}
	return lines
}
