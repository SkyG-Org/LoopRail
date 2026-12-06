package cli

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/confirm"
	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The tabs of the overrides submenu.
const (
	tabAgents = iota
	tabDecisionModels
	tabLimits
	tabSteps
	tabNotify
	tabRun
)

var overrideTabs = []string{"Agents", "Decision models", "Limits", "Steps", "Notify", "Run"}

// The kinds of row of the submenu.
const (
	ovHead = iota
	ovInfo
	ovChoice
	ovBool
	ovText
)

type ovRow struct {
	kind   int
	id     string
	label  string
	value  string
	source string
	edited bool
	hint   string
}

func (r ovRow) selectable() bool { return r.kind != ovHead && r.kind != ovInfo }

// envSet is one env.NAME=value an agent step, or every one, gets.
type envSet struct{ step, name, value string }

// secret says an env variable's value is kept out of the arguments and off
// the screen: its name holds TOKEN, KEY, SECRET or PASSWORD.
func (e envSet) secret() bool {
	n := strings.ToUpper(e.name)
	return strings.Contains(n, "TOKEN") || strings.Contains(n, "KEY") || strings.Contains(n, "SECRET") || strings.Contains(n, "PASSWORD")
}

// overrides is what one run changes without editing the file: the models
// of the named agents and the decision models, the limits, the agent steps'
// idle_limit and env, the notifications and the run's own flags. The models
// of the named agents and the limits live in the form's confirmation, so
// they are checked as the confirm screen checks them. Nothing outlives the
// form.
type overrides struct {
	open    bool
	tab     int
	sel     int
	editing bool
	buf     string
	err     string
	note    string

	models   []spec.AgentChoice
	steps    []string
	pins     map[string]int
	idle     map[string]string
	env      []envSet
	noNotify bool
	notify   string
	migrate  bool
	dir      string
}

func newOverrides(f *runForm) *overrides {
	o := &overrides{models: f.file.DecisionModelChoices(), steps: f.file.AgentSteps(), pins: map[string]int{}, idle: map[string]string{}}
	for _, m := range o.models {
		o.pins[m.Name] = confirm.Failover
	}
	return o
}

func (o *overrides) show(f *runForm) {
	o.open, o.editing, o.err = true, false, ""
	o.sel = max(min(o.sel, len(o.selectable(f))-1), 0)
}

func failoverText(models []string) string {
	return "Failover · " + strings.Join(models, " → ")
}

func pinText(model string) string { return "Pin model · " + model }

// rows are the rows of a tab, headings among them.
func (o *overrides) rows(f *runForm, tab int) []ovRow {
	var out []ovRow
	head := func(text string) { out = append(out, ovRow{kind: ovHead, label: text}) }
	d := f.draft
	switch tab {
	case tabAgents:
		head("Set by your environment (cannot change here)")
		for _, name := range []string{kinds.ModelsEnv, kinds.MCPServersEnv} {
			v := os.Getenv(name)
			if v == "" {
				v = "unset"
			}
			out = append(out, ovRow{kind: ovInfo, label: name, value: v, source: "environment"})
		}
		if len(d.Ev.Agents) == 0 {
			head("This looprail has no named agents.")
		}
		for _, a := range d.Ev.Agents {
			head("@" + a.Name + " · every step that names it, and the operator if it runs on it")
			out = append(out, choiceRow("agent:"+a.Name, a.Models, d.Text.Models[a.Name], d.Edited(confirm.ModelField(a.Name)), "@"+a.Name))
		}
	case tabDecisionModels:
		if len(o.models) == 0 {
			head("This looprail has no decision models.")
		}
		for _, m := range o.models {
			head("@" + m.Name + " · [decision-models." + m.Name + "], every step that names it")
			out = append(out, choiceRow("dm:"+m.Name, m.Models, o.pins[m.Name], o.pins[m.Name] != confirm.Failover, "@"+m.Name))
		}
	case tabLimits:
		head("This run, per key: a wide for_each stops at the cap")
		if len(d.Ev.Limits) == 0 {
			head("  No step of this looprail counts against a limit key.")
		}
		for _, l := range d.Ev.Limits {
			out = append(out, limitRow("limit:"+l.Key, l.Key, d.Text.Limits[l.Key], confirm.SourceText(l.Source), d.Edited(confirm.LimitField(l.Key)), "--limit "+l.Key+"=N"))
		}
		head("Across every run in your home: shared by every run")
		for _, l := range d.Ev.Kinds {
			out = append(out, limitRow("kind:"+l.Key, l.Key+" steps in all runs", d.Text.Kinds[l.Key], confirm.SourceText(l.Source), d.Edited(confirm.KindField(l.Key)), "--kind-limit "+l.Key+"=N"))
		}
	case tabSteps:
		if len(o.steps) == 0 {
			head("This looprail has no agent steps, and --set takes only agent steps.")
			break
		}
		for _, step := range append([]string{spec.AllSteps}, o.steps...) {
			if step == spec.AllSteps {
				head("* every agent step")
			} else {
				head("step " + step + " · wins over *")
			}
			v, set := o.idle[step]
			if !set {
				v = "as the looprail has it"
			}
			out = append(out, ovRow{kind: ovText, id: "idle:" + step, label: "idle_limit", value: v, source: "looprail", edited: set,
				hint: "How long an agent may stay silent: a duration such as 10m or 90s, or unlimited. --set " + quoteStep(step) + " idle_limit=<limit>"})
			for i, e := range o.env {
				if e.step != step {
					continue
				}
				v := e.value
				if e.secret() {
					v = "••••••"
				}
				out = append(out, ovRow{kind: ovText, id: "env:" + strconv.Itoa(i), label: "env." + e.name, value: v, edited: true, hint: envHint(e, step)})
			}
			out = append(out, ovRow{kind: ovText, id: "envadd:" + step, label: "env.NAME=value", value: "add one", source: "looprail",
				hint: "One variable per row. A name with TOKEN, KEY, SECRET or PASSWORD goes through --set-file on a pipe. PATH, PWD and LOOPRAIL_* are refused."})
		}
	case tabNotify:
		head("Desktop notifications for this run")
		off := "no"
		if o.noNotify {
			off = "yes"
		}
		out = append(out, ovRow{kind: ovBool, id: "nonotify", label: "no notifications", value: off, source: "your settings", edited: o.noNotify, hint: "Send no desktop notification for this run. --no-notify"})
		v := o.notify
		if v == "" {
			v = "as your settings say"
		}
		out = append(out, ovRow{kind: ovText, id: "notify", label: "events", value: v, source: "your settings", edited: o.notify != "",
			hint: "Event keys and the groups needs-input, error and done, comma-separated, with default, all and -key. --notify <events>"})
	case tabRun:
		head("Run (the mode and unattended are on the form)")
		m := "ask"
		if o.migrate {
			m = "yes, without asking"
		}
		out = append(out, ovRow{kind: ovBool, id: "migrate", label: "update an older file first", value: m, source: "built in", edited: o.migrate,
			hint: "Update a looprail of an older spec major, and the looprails it runs, without asking, then start. --migrate"})
		v := o.dir
		if v == "" {
			v = ".tmp/agents/looprail/runs/<run id>, or under LOOPRAIL_RUN_DIR"
		}
		out = append(out, ovRow{kind: ovText, id: "dir", label: "run folder", value: v, source: "built in", edited: o.dir != "", hint: "Where the run's events and checkpoint go. --dir <path>"})
	}
	return out
}

func choiceRow(id string, models []string, row int, edited bool, name string) ovRow {
	r := ovRow{kind: ovChoice, id: id, label: "models", value: failoverText(models), source: "looprail", edited: edited,
		hint: "Failover tries the models in the file's order; Pin model uses only that one, with no failover. --set " + name + " llm=<index>"}
	if len(models) < 2 {
		r.kind, r.value = ovInfo, models[0]+" · one model"
	}
	if row >= 0 && row < len(models) {
		r.value = pinText(models[row])
	}
	return r
}

func limitRow(id, label, text, source string, edited bool, flag string) ovRow {
	if strings.TrimSpace(text) == "" {
		text = "no cap"
	}
	return ovRow{kind: ovText, id: id, label: label, value: text, source: source, edited: edited, hint: "A whole number of at least 1. " + flag}
}

func envHint(e envSet, step string) string {
	if e.secret() {
		return "A secret: it goes through --set-file on a pipe, and never shows. d removes it."
	}
	return "--set " + quoteStep(step) + " env." + e.name + "=<value> · d removes it."
}

func quoteStep(step string) string {
	if step == spec.AllSteps {
		return "'*'"
	}
	return step
}

func (o *overrides) selectable(f *runForm) []ovRow {
	var out []ovRow
	for _, r := range o.rows(f, o.tab) {
		if r.selectable() {
			out = append(out, r)
		}
	}
	return out
}

// edited counts the rows of a tab, or of every tab for -1, that change the
// run.
func (o *overrides) edited(f *runForm, tab int) int {
	n := 0
	for t := range overrideTabs {
		if tab >= 0 && t != tab {
			continue
		}
		for _, r := range o.rows(f, t) {
			if r.edited && r.selectable() {
				n++
			}
		}
	}
	return n
}

func (o *overrides) key(f *runForm, k tea.KeyMsg) formResult {
	if o.editing {
		o.editKey(f, k)
		return formStay
	}
	o.note, o.err = "", ""
	rows := o.selectable(f)
	switch s := k.String(); s {
	case "esc", "q":
		return formBack
	case "ctrl+s":
		return formStart
	case "tab", "]":
		o.tab, o.sel = (o.tab+1)%len(overrideTabs), 0
	case "shift+tab", "[":
		o.tab, o.sel = (o.tab+len(overrideTabs)-1)%len(overrideTabs), 0
	case "1", "2", "3", "4", "5", "6":
		o.tab, o.sel = int(s[0]-'1'), 0
	case "up", "k":
		o.sel = max(o.sel-1, 0)
	case "down", "j":
		o.sel = max(min(o.sel+1, len(rows)-1), 0)
	case "X":
		o.resetAll(f)
		o.note = "Every override is reset: the run uses the looprail as written."
	default:
		if o.sel < len(rows) {
			o.rowKey(f, rows[o.sel], s)
		}
	}
	o.sel = max(min(o.sel, len(o.selectable(f))-1), 0)
	return formStay
}

func (o *overrides) rowKey(f *runForm, r ovRow, key string) {
	kind, name, _ := strings.Cut(r.id, ":")
	if key == "d" || key == "backspace" {
		o.reset(f, r)
		return
	}
	switch r.kind {
	case ovChoice:
		var models []string
		at := 0
		switch kind {
		case "agent":
			for _, a := range f.draft.Ev.Agents {
				if a.Name == name {
					models = a.Models
				}
			}
			at = f.draft.Text.Models[name]
		case "dm":
			for _, m := range o.models {
				if m.Name == name {
					models = m.Models
				}
			}
			at = o.pins[name]
		}
		// The choices are Failover, then each model: -1, 0, 1 and on.
		n := len(models) + 1
		switch key {
		case "right", "l", " ", "enter":
			at = (at+2)%n - 1
		case "left", "h":
			at = (at+n)%n - 1
		default:
			return
		}
		if kind == "agent" {
			f.draft.SetModel(name, at)
		} else {
			o.pins[name] = at
		}
	case ovBool:
		switch key {
		case "right", "l", "left", "h", " ", "enter":
		default:
			return
		}
		switch r.id {
		case "nonotify":
			o.noNotify = !o.noNotify
			if o.noNotify {
				o.notify = ""
			}
		case "migrate":
			o.migrate = !o.migrate
		}
	case ovText:
		switch key {
		case "enter", "right", "l":
		default:
			return
		}
		o.editing, o.buf = true, o.raw(f, r)
	}
}

// raw is the text a row's editor starts from.
func (o *overrides) raw(f *runForm, r ovRow) string {
	kind, name, _ := strings.Cut(r.id, ":")
	switch kind {
	case "limit":
		return f.draft.Text.Limits[name]
	case "kind":
		return f.draft.Text.Kinds[name]
	case "idle":
		return o.idle[name]
	case "env":
		i, _ := strconv.Atoi(name)
		return o.env[i].name + "=" + o.env[i].value
	case "notify":
		return o.notify
	case "dir":
		return o.dir
	}
	return ""
}

func (o *overrides) editKey(f *runForm, k tea.KeyMsg) {
	switch k.Type {
	case tea.KeyEsc:
		o.editing, o.err = false, ""
	case tea.KeyEnter:
		rows := o.selectable(f)
		if o.sel >= len(rows) {
			o.editing = false
			return
		}
		if msg := o.commit(f, rows[o.sel].id, o.buf); msg != "" {
			o.err = msg
			return
		}
		o.editing, o.err, o.buf = false, "", ""
	case tea.KeyBackspace:
		r := []rune(o.buf)
		if len(r) > 0 {
			o.buf = string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		o.buf = ""
	case tea.KeySpace:
		o.buf += " "
	case tea.KeyRunes:
		o.buf += string(k.Runes)
	}
}

// commit takes the text typed for a row, checked as run checks the flag it
// becomes, and says what is wrong with it, or "".
func (o *overrides) commit(f *runForm, id, raw string) string {
	kind, name, _ := strings.Cut(id, ":")
	text := strings.TrimSpace(raw)
	switch kind {
	case "limit", "kind":
		field := confirm.LimitField(name)
		if kind == "kind" {
			field = confirm.KindField(name)
		}
		old := f.draft.Text.Limits[name]
		if kind == "kind" {
			old = f.draft.Text.Kinds[name]
		}
		f.draft.Set(field, text)
		f.draft.Check()
		if msg := f.draft.Errors[field]; msg != "" {
			f.draft.Set(field, old)
			f.draft.Check()
			return msg
		}
	case "idle":
		if text == "" {
			delete(o.idle, name)
			return ""
		}
		if _, err := spec.ParseSet(name, "idle_limit="+text); err != nil {
			return err.Error()
		}
		o.idle[name] = text
	case "env", "envadd":
		e, msg := parseEnv(raw)
		if msg != "" {
			return msg
		}
		e.step = name
		if kind == "env" {
			i, _ := strconv.Atoi(name)
			e.step = o.env[i].step
		}
		if _, err := spec.ParseSet(e.step, "env."+e.name+"="+e.value); err != nil {
			return err.Error()
		}
		if kind == "env" {
			i, _ := strconv.Atoi(name)
			o.env = slices.Delete(o.env, i, i+1)
		}
		o.env = slices.DeleteFunc(o.env, func(x envSet) bool { return x.step == e.step && x.name == e.name })
		o.env = append(o.env, e)
	case "notify":
		if text != "" {
			if _, err := notify.ParseList(text); err != nil {
				return "--notify: " + err.Error()
			}
			o.noNotify = false
		}
		o.notify = text
	case "dir":
		o.dir = text
	}
	return ""
}

func parseEnv(text string) (envSet, string) {
	name, value, ok := strings.Cut(text, "=")
	if !ok || strings.TrimSpace(name) == "" {
		return envSet{}, "write it as NAME=value"
	}
	return envSet{name: strings.TrimSpace(name), value: value}, ""
}

func (o *overrides) reset(f *runForm, r ovRow) {
	kind, name, _ := strings.Cut(r.id, ":")
	switch kind {
	case "agent":
		f.draft.Reset(confirm.ModelField(name))
	case "dm":
		o.pins[name] = confirm.Failover
	case "limit":
		f.draft.Reset(confirm.LimitField(name))
	case "kind":
		f.draft.Reset(confirm.KindField(name))
	case "idle":
		delete(o.idle, name)
	case "env":
		i, _ := strconv.Atoi(name)
		o.env = slices.Delete(o.env, i, i+1)
	case "nonotify":
		o.noNotify = false
	case "notify":
		o.notify = ""
	case "migrate":
		o.migrate = false
	case "dir":
		o.dir = ""
	}
	f.draft.Check()
}

func (o *overrides) resetAll(f *runForm) {
	f.draft.ResetSection(confirm.Models)
	f.draft.ResetSection(confirm.Limits)
	f.draft.Check()
	for name := range o.pins {
		o.pins[name] = confirm.Failover
	}
	o.idle, o.env = map[string]string{}, nil
	o.noNotify, o.notify, o.migrate, o.dir = false, "", false, ""
}

// flags are the flags of run the overrides add, and the --set-file
// settings that hold a secret, by step.
func (o *overrides) flags(f *runForm) ([]string, map[string][]string) {
	var out []string
	d := f.draft
	for _, a := range d.Ev.Agents {
		if row := d.Text.Models[a.Name]; d.Edited(confirm.ModelField(a.Name)) && row >= 0 {
			out = append(out, "--set", spec.AgentPrefix+a.Name, "llm="+strconv.Itoa(row))
		}
	}
	for _, m := range o.models {
		if row := o.pins[m.Name]; row >= 0 {
			out = append(out, "--set", spec.AgentPrefix+m.Name, "llm="+strconv.Itoa(row))
		}
	}
	for _, l := range d.Ev.Limits {
		if t := strings.TrimSpace(d.Text.Limits[l.Key]); t != "" && d.Edited(confirm.LimitField(l.Key)) {
			out = append(out, "--limit", l.Key+"="+t)
		}
	}
	for _, l := range d.Ev.Kinds {
		if t := strings.TrimSpace(d.Text.Kinds[l.Key]); t != "" && d.Edited(confirm.KindField(l.Key)) {
			out = append(out, "--kind-limit", l.Key+"="+t)
		}
	}
	var secrets map[string][]string
	for _, step := range append([]string{spec.AllSteps}, o.steps...) {
		if v, ok := o.idle[step]; ok {
			out = append(out, "--set", step, "idle_limit="+v)
		}
		for _, e := range o.env {
			if e.step != step {
				continue
			}
			set := "env." + e.name + "=" + e.value
			if e.secret() {
				if secrets == nil {
					secrets = map[string][]string{}
				}
				secrets[step] = append(secrets[step], set)
				continue
			}
			out = append(out, "--set", step, set)
		}
	}
	if o.noNotify {
		out = append(out, "--no-notify")
	}
	if o.notify != "" {
		out = append(out, "--notify", o.notify)
	}
	if o.migrate {
		out = append(out, "--migrate")
	}
	if o.dir != "" {
		out = append(out, "--dir", o.dir)
	}
	return out, secrets
}

// overridesChrome is the lines around the rows: the title, the tabs, the
// rule, and the command, the hint and the keys below.
const overridesChrome = 11

func (o *overrides) view(f *runForm, v listView) string {
	w := v.screenWidth()
	var b strings.Builder
	title := v.paint(bold, "Overrides") + v.paint(cyan+bold, " · "+f.entry.Name) + v.paint(dim, " · this run only, the file is not touched")
	if n := o.edited(f, -1); n > 0 {
		title += "  " + v.paint(yellow+bold, fmt.Sprintf("%d changed", n))
	}
	b.WriteString(title + "\n")
	var tabs []string
	for i, name := range overrideTabs {
		label := fmt.Sprintf(" %d %s ", i+1, name)
		if n := o.edited(f, i); n > 0 {
			label = fmt.Sprintf(" %d %s %d ", i+1, name, n)
		}
		switch {
		case i == o.tab:
			tabs = append(tabs, v.paint(cyan+bold+reverse, label))
			if !v.color {
				tabs[len(tabs)-1] = "[" + strings.TrimSpace(label) + "]"
			}
		case o.edited(f, i) > 0:
			tabs = append(tabs, v.paint(yellow, label))
		default:
			tabs = append(tabs, v.paint(dim, label))
		}
	}
	b.WriteString(strings.Join(tabs, " ") + "\n")
	b.WriteString(v.paint(dim, strings.Repeat("─", w)) + "\n")
	lines, focus, hint := o.body(f, v)
	room := len(lines)
	if v.height > 0 {
		room = max(v.height-overridesChrome, 3)
	}
	top := 0
	if focus >= room {
		top = focus - room + 1
	}
	for _, l := range lines[top:min(top+room, len(lines))] {
		b.WriteString(l + "\n")
	}
	b.WriteString(v.paint(dim, "─ added to the command "+strings.Repeat("─", max(w-23, 0))) + "\n")
	flags, secrets := o.flags(f)
	if len(flags) == 0 && len(secrets) == 0 {
		b.WriteString(v.paint(dim, "  none: the run starts exactly as the looprail is written") + "\n")
	} else {
		for i, l := range wordWrap(argsText(flags, len(secrets) > 0), w-4) {
			lead := "  "
			if i == 0 {
				lead = "+ "
			}
			b.WriteString(v.paint(green, lead+l) + "\n")
		}
	}
	if len(secrets) > 0 {
		b.WriteString(v.paint(yellow, "  A secret value goes through --set-file on a pipe: it never shows in the arguments or here.") + "\n")
	}
	switch {
	case o.err != "":
		b.WriteString(v.paint(red+bold, "✗ "+o.err) + "\n")
	case o.note != "":
		b.WriteString(o.note + "\n")
	case f.note != "":
		b.WriteString(v.paint(red+bold, f.note) + "\n")
	default:
		b.WriteString(v.paint(dim, hint) + "\n")
	}
	keys := "tab/1-6 category · ↑/↓ row · ←/→ choose · enter edit · d reset · X reset all · ctrl+s start · esc back to the form"
	if o.editing {
		keys = "type the value · enter keeps it · ctrl+u clears · esc cancels"
	}
	b.WriteString(v.paint(dim, keys))
	return b.String()
}

// body is the rows of the open tab as lines, the line of the row the keys
// are on, and that row's hint.
func (o *overrides) body(f *runForm, v listView) ([]string, int, string) {
	var lines []string
	focus, hint, at := 0, "", 0
	for _, r := range o.rows(f, o.tab) {
		if r.kind == ovHead {
			lines = append(lines, v.paint(cyan+bold, "  "+r.label))
			continue
		}
		on := r.selectable() && at == o.sel
		if r.selectable() {
			at++
		}
		lead := "   "
		if on {
			focus, hint = len(lines), r.hint
			lead = v.paint(cyan+bold, " ▸ ")
			if !v.color {
				lead = " > "
			}
		}
		label := padCut(r.label, 28)
		switch {
		case r.edited:
			label = v.paint(yellow+bold, label)
		case on:
			label = v.paint(bold, label)
		}
		if on && o.editing {
			lines = append(lines, lead+label+v.paint(dim, "[")+v.paint(bold, o.masked(r))+v.paint(dim, "█]"))
			continue
		}
		value := padCut(r.value, 48)
		tail := v.paint(dim, r.source)
		switch {
		case r.edited:
			value, tail = v.paint(yellow+bold, value), v.paint(yellow, "edited")
		case r.kind == ovInfo:
			value = v.paint(dim, value)
		}
		lines = append(lines, lead+label+value+"  "+tail)
	}
	return lines, focus, hint
}

// masked is the editor's text as it shows: a secret env value as dots.
func (o *overrides) masked(r ovRow) string {
	if !strings.HasPrefix(r.id, "env") {
		return o.buf
	}
	name, value, ok := strings.Cut(o.buf, "=")
	if !ok || !(envSet{name: name}).secret() {
		return o.buf
	}
	return name + "=" + strings.Repeat("•", len([]rune(value)))
}
