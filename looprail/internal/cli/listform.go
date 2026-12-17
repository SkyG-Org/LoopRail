package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/confirm"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

// runModes are the ways the run form starts a run, each with the flags it
// passes. The form is the confirmation, so the run does not ask again.
var runModes = []struct {
	label string
	flags []string
	about string
}{
	{"attach TUI", []string{"--tui", "--yes"}, "Follow and answer the run in this terminal."},
	{"web", []string{"--web", "--yes"}, "Follow and answer it in the browser, on 127.0.0.1."},
	{"detach", []string{"--detach"}, "Start it in the background and come back to the list."},
}

const (
	fieldInput = iota
	fieldMode
	fieldUnattended
	fieldOverrides
	fieldStart
)

type formField struct {
	kind int
	in   events.ConfirmInput
	// values are what an enum or a boolean input is picked from, nil for
	// one that is typed.
	values  []string
	touched bool
}

type formResult int

const (
	formStay formResult = iota
	formBack
	formStart
	// formLogin asks the list to sign in with the inputs the form took.
	formLogin
)

// runForm is the run form of one looprail, which the list opens inside its
// row: one field per input, the run mode, unattended and the overrides. It
// holds the confirmation the run would show, so the inputs, the models and
// the limits are checked as the confirm screen checks them.
type runForm struct {
	entry      listEntry
	ref        string
	file       *spec.File
	project    string
	draft      *confirm.Draft
	fields     []formField
	cur        int
	mode       int
	unattended bool
	tried      bool
	note       string
	ov         *overrides
	// login has the form take only the inputs, for a sign-in, and start
	// no run.
	login bool
}

// launch is a run the list starts once its screen is gone: run's
// arguments, and the --set-file settings that hold a secret, which go
// through a pipe rather than the arguments.
type launch struct {
	name    string
	args    []string
	secrets map[string][]string
	detach  bool
}

func newRunForm(e listEntry, project, home string) (*runForm, error) {
	f, errs := catalog.LoadAll(e.File, project)
	if errs != nil {
		return nil, fmt.Errorf("%s no longer loads: r reads it again", filepath.Base(e.File))
	}
	ev := runner.ConfirmEvent(f, runner.Options{Path: e.File}, nil)
	form := &runForm{entry: e, ref: listRef(e, home), file: f, project: project, draft: confirm.New(&ev)}
	for _, in := range ev.Inputs {
		ff := formField{kind: fieldInput, in: in}
		sch := confirm.FieldSchema(in.Schema)
		values, enum := sch.Values()
		switch {
		case enum:
			for _, v := range values {
				ff.values = append(ff.values, confirm.ValueText(v))
			}
		case sch.Kind() == schema.KindBoolean:
			ff.values = []string{"true", "false"}
		}
		form.fields = append(form.fields, ff)
	}
	for _, k := range []int{fieldMode, fieldUnattended, fieldOverrides, fieldStart} {
		form.fields = append(form.fields, formField{kind: k})
	}
	form.ov = newOverrides(form)
	form.draft.Check()
	return form, nil
}

// listRef is what the form passes run for the looprail: its name when run
// finds this file by it, and its path when the name clashes or stands for
// another file from here.
func listRef(e listEntry, home string) string {
	if !e.Clash && isName(e.Name) {
		if found, err := catalog.Find(e.Name, ".", home); err == nil && len(found) == 1 && absPath(found[0].File) == absPath(e.File) {
			return e.Name
		}
	}
	return listPath(e.File)
}

// listPath is a path relative to the working directory when it is below
// it, and absolute otherwise.
func listPath(p string) string {
	abs := absPath(p)
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(absPath(wd), abs); err == nil && !strings.HasPrefix(rel, "..") {
			if !strings.ContainsRune(rel, filepath.Separator) {
				return "." + string(filepath.Separator) + rel
			}
			return rel
		}
	}
	return abs
}

func (f *runForm) field() *formField { return &f.fields[f.cur] }

func (f *runForm) move(d int) {
	f.cur = max(min(f.cur+d, len(f.fields)-1), 0)
}

func (f *runForm) key(k tea.KeyMsg) formResult {
	if f.ov.open {
		switch f.ov.key(f, k) {
		case formBack:
			f.ov.open = false
		case formStart:
			f.ov.open = false
			return f.start()
		}
		return formStay
	}
	f.note = ""
	fl := f.field()
	switch k.String() {
	case "esc":
		return formBack
	case "ctrl+s":
		return f.start()
	case "ctrl+o":
		if f.login {
			return formStay
		}
		f.ov.show(f)
		return formStay
	case "tab", "down":
		f.touch(fl)
		f.move(1)
		return formStay
	case "shift+tab", "up":
		f.touch(fl)
		f.move(-1)
		return formStay
	}
	switch fl.kind {
	case fieldStart:
		switch k.String() {
		case "enter", " ":
			return f.start()
		case "k":
			f.move(-1)
		}
	case fieldOverrides:
		switch k.String() {
		case "enter", " ", "right", "l":
			f.ov.show(f)
		case "j":
			f.move(1)
		case "k":
			f.move(-1)
		}
	case fieldMode:
		f.mode = pick(k.String(), f.mode, len(runModes), f.move)
		if k.String() == "enter" {
			f.move(1)
		}
	case fieldUnattended:
		switch k.String() {
		case "left", "right", "h", "l", " ":
			f.unattended = !f.unattended
		case "y":
			f.unattended = true
		case "n":
			f.unattended = false
		case "enter", "j":
			f.move(1)
		case "k":
			f.move(-1)
		}
	default:
		f.editInput(fl, k)
	}
	return formStay
}

// pick moves a choice of n by the key, as ←/→, h/l, space or a digit
// does, and moves the form for enter, j and k.
func pick(key string, at, n int, move func(int)) int {
	switch key {
	case "right", "l", " ":
		return (at + 1) % n
	case "left", "h":
		return (at + n - 1) % n
	case "j":
		move(1)
	case "k":
		move(-1)
	}
	if len(key) == 1 && key[0] >= '1' && int(key[0]-'0') <= n {
		return int(key[0] - '1')
	}
	return at
}

func (f *runForm) touch(fl *formField) {
	if fl.kind == fieldInput {
		fl.touched = true
	}
}

func (f *runForm) editInput(fl *formField, k tea.KeyMsg) {
	name := fl.in.Name
	text := f.draft.Text.Inputs[name]
	if fl.values != nil {
		at := -1
		for i, v := range fl.values {
			if v == text {
				at = i
			}
		}
		switch k.String() {
		case "enter":
			f.touch(fl)
			f.move(1)
			return
		case "y":
			if len(fl.values) == 2 && fl.values[0] == "true" {
				at = 0
			}
		case "n":
			if len(fl.values) == 2 && fl.values[0] == "true" {
				at = 1
			}
		default:
			if at < 0 && (k.String() == "left" || k.String() == "h") {
				at = 0
			}
			at = pick(k.String(), at, len(fl.values), f.move)
		}
		if at >= 0 {
			f.draft.Set(name, fl.values[at])
		}
		fl.touched = true
		f.draft.Check()
		return
	}
	switch k.Type {
	case tea.KeyEnter:
		f.touch(fl)
		f.move(1)
		return
	case tea.KeyBackspace:
		r := []rune(text)
		if len(r) > 0 {
			text = string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		text = ""
	case tea.KeySpace:
		text += " "
	case tea.KeyRunes:
		text += string(k.Runes)
	default:
		return
	}
	f.draft.Set(name, text)
	fl.touched = true
	f.draft.Check()
}

// start checks every field, and the run's flags as run parses them; the
// first field in error gets the keys.
func (f *runForm) start() formResult {
	f.tried = true
	_, errs := f.draft.Choice()
	if len(errs) > 0 {
		var names []string
		first := -1
		for i, fl := range f.fields {
			if fl.kind == fieldInput && f.draft.Errors[fl.in.Name] != "" {
				names = append(names, fl.in.Name)
				if first < 0 {
					first = i
				}
			}
		}
		if first < 0 {
			f.note = "Not started: an override needs fixing."
			f.ov.show(f)
			return formStay
		}
		f.cur = first
		f.note = "Not started: " + strings.Join(names, ", ") + " needs fixing."
		if f.login {
			f.note = "Not signed in: " + strings.Join(names, ", ") + " needs fixing."
		}
		return formStay
	}
	if f.login {
		return formLogin
	}
	if err := f.check(); err != nil {
		f.note = "Not started: " + err.Error()
		return formStay
	}
	return formStart
}

// check parses the run's arguments as run does, and applies its --set
// settings to a copy of the looprail, so what run would refuse is said here.
func (f *runForm) check() error {
	l := f.launch()
	opts, err := parseRunArgs(l.args[1:], io.Discard)
	if err != nil {
		if errors.Is(err, errFlagsShown) {
			return errors.New("run refuses these flags")
		}
		return err
	}
	if len(l.secrets) > 0 {
		data, _ := json.Marshal(l.secrets)
		secret, err := spec.ParseSetFile(data)
		if err != nil {
			return err
		}
		for step, a := range secret {
			opts.sets.Add(step, a)
		}
	}
	copied, errs := catalog.LoadAll(f.entry.File, f.project)
	if errs != nil {
		return fmt.Errorf("%s no longer loads", filepath.Base(f.entry.File))
	}
	return copied.ApplySets(opts.sets)
}

// inputs are the inputs the run is given: every value the draft resolves,
// defaults included, or nil when the looprail has none.
func (f *runForm) inputs() map[string]any {
	ch, _ := f.draft.Choice()
	if len(ch.Inputs) == 0 {
		return nil
	}
	return ch.Inputs
}

func (f *runForm) launch() launch {
	l := launch{name: f.entry.Name, args: []string{"run", f.ref}, detach: f.mode == 2}
	if in := f.inputs(); in != nil {
		data, _ := json.Marshal(in)
		l.args = append(l.args, string(data))
	}
	l.args = append(l.args, runModes[f.mode].flags...)
	if f.unattended {
		l.args = append(l.args, "--unattended")
	}
	flags, secrets := f.ov.flags(f)
	l.args = append(l.args, flags...)
	l.secrets = secrets
	return l
}

// command is the command the form starts, as a shell would read it. A
// secret goes through a pipe, shown as its path and never its value.
func (l launch) command() string {
	return "looprail " + argsText(l.args, len(l.secrets) > 0)
}

// argsText is the arguments as a shell reads them, and a --set-file of the
// pipe that holds the secrets when there are any.
func argsText(args []string, secrets bool) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = runner.ShellQuote(a)
	}
	if secrets {
		parts = append(parts, "--set-file", "/dev/fd/<pipe>")
	}
	return strings.Join(parts, " ")
}

// lines are the form's lines as its row shows them, and the line the keys
// are on.
func (f *runForm) lines(v listView, width int) ([]string, int) {
	var out []string
	focus := 0
	lw := len("unattended")
	for _, fl := range f.fields {
		if fl.kind == fieldInput {
			lw = max(lw, len([]rune(fl.in.Name)))
		}
	}
	lw = min(lw, 24)
	for i, fl := range f.fields {
		on := i == f.cur
		if fl.kind == fieldMode {
			out = append(out, v.out.Faint(strings.Repeat("─", min(width, 60))))
		}
		if fl.kind == fieldStart {
			out = append(out, "")
		}
		if on {
			focus = len(out)
		}
		lead := "  "
		if on {
			lead = v.strong(ui.Cyan, "▸ ")
			if !v.out.Color {
				lead = "> "
			}
		}
		label := padCut(f.label(fl), lw)
		errText := ""
		if fl.kind == fieldInput && (fl.touched || f.tried) {
			errText = f.draft.Errors[fl.in.Name]
		}
		switch {
		case errText != "":
			label = v.strong(ui.Bad, label)
		case on:
			label = v.out.Bold(label)
		}
		out = append(out, lead+label+"  "+f.value(v, fl, on))
		pad := strings.Repeat(" ", lw+4)
		switch {
		case errText != "":
			out = append(out, pad+v.out.Paint(ui.Bad, "✗ "+fl.in.Name+" "+errText))
		case on:
			if hint := f.hint(fl); hint != "" {
				for _, l := range wordWrap(hint, width-lw-4) {
					out = append(out, pad+v.out.Faint(l))
				}
			}
		}
	}
	if f.login {
		return out, focus
	}
	out = append(out, "")
	for i, l := range wordWrap(f.launch().command(), width-2) {
		lead := "  "
		if i == 0 {
			lead = v.out.Paint(ui.Green, "$ ")
		}
		out = append(out, lead+v.out.Faint(l))
	}
	if len(f.launch().secrets) > 0 {
		out = append(out, v.out.Paint(ui.Yellow, "A secret env value goes through --set-file on a pipe: never the arguments or this screen."))
	}
	return out, focus
}

func (f *runForm) label(fl formField) string {
	switch fl.kind {
	case fieldMode:
		return "run mode"
	case fieldUnattended:
		return "unattended"
	case fieldOverrides:
		return "overrides"
	case fieldStart:
		return ""
	}
	return fl.in.Name
}

func (f *runForm) value(v listView, fl formField, on bool) string {
	switch fl.kind {
	case fieldMode:
		var parts []string
		for i, m := range runModes {
			parts = append(parts, choiceText(v, m.label, i == f.mode))
		}
		return strings.Join(parts, "  ")
	case fieldUnattended:
		return checkbox(v, f.unattended, on)
	case fieldOverrides:
		n := f.ov.edited(f, -1)
		text := v.out.Faint("none: the run uses the looprail as written")
		if n > 0 {
			text = v.strong(ui.Yellow, fmt.Sprintf("%d edited", n))
		}
		if on {
			text += v.out.Faint(" · enter opens")
		}
		return text
	case fieldStart:
		if f.login && on {
			return v.out.Reverse(v.strong(ui.Green, "[ Sign in ]")) + v.out.Faint("  enter signs in · no step runs")
		}
		if f.login {
			return v.strong(ui.Green, "[ Sign in ]") + v.out.Faint("  ctrl+s signs in · no step runs")
		}
		if on {
			return v.out.Reverse(v.strong(ui.Green, "[ Start run ]")) + v.out.Faint("  enter starts · ctrl+s starts from any field")
		}
		return v.strong(ui.Green, "[ Start run ]") + v.out.Faint("  ctrl+s starts from any field")
	}
	text := f.draft.Text.Inputs[fl.in.Name]
	req := ""
	if fl.in.Default == nil {
		req = " " + v.out.Paint(ui.Yellow, "required")
	}
	if fl.values != nil {
		var parts []string
		chosen := false
		for _, val := range fl.values {
			parts = append(parts, choiceText(v, val, val == text))
			chosen = chosen || val == text
		}
		if !chosen {
			parts = append([]string{v.out.Paint(ui.Yellow, "(choose)")}, parts...)
		}
		return strings.Join(parts, "  ") + req
	}
	shown := text
	if r := []rune(shown); len(r) > 40 {
		shown = "…" + string(r[len(r)-39:])
	}
	cursor := ""
	if on {
		cursor = v.out.Faint("█")
	}
	return v.out.Faint("[") + v.out.Bold(shown) + cursor + v.out.Faint("]") + req
}

func choiceText(v listView, label string, chosen bool) string {
	if chosen {
		return v.strong(ui.Cyan, "● "+label)
	}
	return v.out.Faint("○ " + label)
}

func checkbox(v listView, set, on bool) string {
	text := v.out.Faint("[ ]") + " no"
	if set {
		text = v.out.Faint("[") + v.strong(ui.Green, "x") + v.out.Faint("]") + " yes"
	}
	if on {
		text += v.out.Faint("   space toggles")
	}
	return text
}

func (f *runForm) hint(fl formField) string {
	switch fl.kind {
	case fieldMode:
		m := runModes[f.mode]
		return m.about + " " + strings.Join(m.flags, " ")
	case fieldUnattended:
		return "Nobody watches: a question or a human step stops the run. --unattended"
	case fieldOverrides:
		return "Models, limits, steps, notifications and the run folder, for this run only. ctrl+o opens them from any field."
	case fieldStart:
		return ""
	}
	sch := confirm.FieldSchema(fl.in.Schema)
	hint := sch.Describe()
	if fl.in.Description != "" {
		hint = fl.in.Description + " · " + hint
	}
	if fl.in.Default != nil {
		hint += " · default " + confirm.ValueText(fl.in.Default)
	}
	return hint
}

// signIn makes the form a sign-in's: it takes only the inputs a server's
// address needs, and its button signs in to the looprail's servers with
// them (LRP-0046).
func (f *runForm) signIn() {
	f.login = true
	need := addressInputs(f.file)
	f.fields = slices.DeleteFunc(f.fields, func(fl formField) bool {
		return fl.kind == fieldInput && !need[fl.in.Name] || fl.kind != fieldInput && fl.kind != fieldStart
	})
	f.draft.Ev.Inputs = slices.DeleteFunc(f.draft.Ev.Inputs, func(in events.ConfirmInput) bool { return !need[in.Name] })
	f.draft.Check()
	f.cur = 0
}
