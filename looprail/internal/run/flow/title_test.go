package flow

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// personFront is a titleFront that takes a person's title: it keeps each
// title it is told stands, and sets give, when not empty, as soon as the
// run hands it the function that keeps one.
type personFront struct {
	titleFront
	give    string
	persons []string
}

func (f *personFront) SetTitler(set func(string) error) {
	if set != nil && f.give != "" {
		set(f.give)
	}
}

func (f *personFront) PersonTitle(title string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.persons = append(f.persons, title)
}

func (f *personFront) told() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.persons)
}

func newPersonFront() *personFront {
	return &personFront{titleFront: titleFront{childFront: childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}}}
}

// TestAResumeKeepsAPersonsTitleOverTheOperator titles a stopped run as a
// person would on its page once it ended, then continues it: the run's
// front hears the person's title, the operator's run-started turn is told
// to leave the title alone, and the operator's own title, emitted again
// from its folder, does not replace the person's in state.json.
func TestAResumeKeepsAPersonsTitleOverTheOperator(t *testing.T) {
	r := newOpRun(t)
	const title = "Fix flaky trail test"
	r.play(acptest.Play{When: "## Run started", Calls: []acptest.PlayCall{
		r.journal("notes_title", operator.Entry{Kind: operator.EntryTitle, Title: &operator.Title{Text: title}}),
		r.note("", "The run started."),
	}})
	flag := filepath.Join(r.work, "failed-once")
	f := r.file(fmt.Sprintf(`
[operator]
agent = { name = "ops" }

[[step.ci]]
kind = "shell"
description = "Fails once."
run = ["test -f %[1]s || { touch %[1]s; exit 3; }"]
`, flag))
	if code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: newPersonFront(), Output: io.Discard}); err != nil || code == 0 {
		t.Fatalf("the first run: exit %d, %v", code, err)
	}
	folder, err := operator.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := folder.WriteTitle(title); err != nil {
		t.Fatal(err)
	}
	const person = "Ship the release"
	shown, err := TitleEnded(r.dir, "  Ship the\nrelease ")
	if err != nil || shown != person {
		t.Fatalf("the ended run's title %q, %v", shown, err)
	}

	r.play(acptest.Play{When: "## Run started", Calls: []acptest.PlayCall{r.note("", "The run continued.")}})
	again := newPersonFront()
	if code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Continue, Front: again, Output: io.Discard}); err != nil || code != 0 {
		t.Fatalf("the continued run: exit %d, %v", code, err)
	}
	if got := again.told(); !slices.Equal(got, []string{person}) {
		t.Errorf("the continued run's front heard the person's titles %q", got)
	}
	st, err := rundir.Read(r.dir)
	if shown, by := st.ShownTitle(); err != nil || shown != person || by != rundir.TitleByPerson {
		t.Errorf("the continued run's title %q by %q, %v", shown, by, err)
	}
	if st.Operator == nil || st.Operator.Title != title {
		t.Errorf("the operator's own title is gone: %+v", st.Operator)
	}
	turns, _ := filepath.Glob(filepath.Join(r.dir, operator.Dir, "turns", "*", "prompt.md"))
	var started string
	for _, p := range turns {
		if b, _ := os.ReadFile(p); strings.Contains(string(b), "The run continued") || strings.Contains(string(b), "## Run started") {
			started = string(b)
		}
	}
	if !strings.Contains(started, "so leave it alone") || strings.Contains(started, "Set the run's title") {
		t.Errorf("the continued run's run-started prompt:\n%s", started)
	}
}

// A run whose file has no [operator] takes a person's title, cleaned and
// with the values the steps take as {{ env.<NAME> }} hidden, into its
// folder and state.json, and tells its front.
func TestARunWithNoOperatorTakesAPersonsTitle(t *testing.T) {
	t.Setenv("FLOW_TITLE_TOKEN", "s3cret-value")
	r := newOpRun(t)
	f := r.file(`
[[step.post]]
kind = "api"
description = "Posts."
method = "POST"
url = "https://example.com/notes"
headers = { Authorization = "Bearer {{ env.FLOW_TITLE_TOKEN }}" }
`)
	ok := runnerFunc(func(context.Context, *engine.Task) engine.Result { return engine.Result{} })
	front := newPersonFront()
	front.give = "Deploy\x1b[2J with s3cret-value\tnow " + strings.Repeat("x", 100)
	if code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: r.dir, Mode: Fresh, Front: front, Output: io.Discard,
		runners: map[string]engine.Runner{spec.KindAPI: ok}}); err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	got := front.told()
	if len(got) != 1 || strings.Contains(got[0], "s3cret") || !strings.HasPrefix(got[0], "Deploy[2J with [env.FLOW_TITLE_TOKEN] now x") || len([]rune(got[0])) != operator.TitleLimit {
		t.Fatalf("the front heard %q", got)
	}
	st, err := rundir.Read(r.dir)
	if shown, by := st.ShownTitle(); err != nil || shown != got[0] || by != rundir.TitleByPerson || st.Operator != nil {
		t.Errorf("the title %q by %q, operator %+v, %v", shown, by, st.Operator, err)
	}
	if kept, err := rundir.PersonTitle(r.dir); err != nil || kept != got[0] {
		t.Errorf("title.txt %q, %v", kept, err)
	}
}

// A title on an ended run whose looprail is gone or no longer loads is
// refused, since the secrets of the file cannot be hidden in it, and the
// run folder keeps what it had.
func TestATitleOnAnEndedRunWhoseLooprailNoLongerLoadsIsRefused(t *testing.T) {
	for name, text := range map[string]string{"gone": "", "broken": "[metadata\n"} {
		t.Run(name, func(t *testing.T) {
			work, dir := t.TempDir(), t.TempDir()
			if text != "" {
				if err := os.WriteFile(filepath.Join(work, "w.toml"), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			rec, err := rundir.Open(dir, rundir.State{Looprail: "w", File: "w.toml", Project: work}, false)
			if err != nil {
				t.Fatal(err)
			}
			rec.Finish(0, rundir.EndPassed)
			before, err := os.ReadFile(filepath.Join(dir, rundir.StateFile))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := TitleEnded(dir, "Ship it"); err == nil || !strings.Contains(err.Error(), "no longer loads") {
				t.Errorf("TitleEnded: %v", err)
			}
			after, err := os.ReadFile(filepath.Join(dir, rundir.StateFile))
			if err != nil || string(after) != string(before) {
				t.Errorf("state.json changed, %v:\n%s", err, after)
			}
			if _, err := os.Stat(filepath.Join(dir, rundir.TitleFile)); !os.IsNotExist(err) {
				t.Errorf("title.txt: %v", err)
			}
		})
	}
}

// The run's record keeps the @<agent> sets it was given, for ask and
// reflect once it ended, and no step's set, whose env may hold a secret.
func TestTheRecordKeepsOnlyTheAgentSets(t *testing.T) {
	r := newOpRun(t)
	f := r.file("\n[[step.ci]]\nkind = \"shell\"\ndescription = \"Passes.\"\nrun = [\"true\"]\n")
	model := "big"
	sets := spec.Sets{"@ops": {Model: &model}, "code": {Env: map[string]string{"TOKEN": "SECRET-VALUE"}}}
	if code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Sets: sets, Dir: r.dir, Mode: Fresh, Front: newPersonFront(), Output: io.Discard}); err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	raw, err := os.ReadFile(filepath.Join(r.dir, rundir.StateFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "SECRET-VALUE") {
		t.Errorf("state.json holds a step's env value:\n%s", raw)
	}
	st, err := rundir.Read(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Sets) != 1 || st.Sets["@ops"].Model == nil || *st.Sets["@ops"].Model != model {
		t.Errorf("the record's sets %+v", st.Sets)
	}
}

// A continue records the @<agent> sets it ran with, its own, and none of
// the previous record's, which it never applied: one given no --set records
// none, so the record names no model the run did not use.
func TestAContinueRecordsOnlyTheSetsItApplied(t *testing.T) {
	r := newOpRun(t)
	f := r.file("\n[[step.ci]]\nkind = \"shell\"\ndescription = \"Fails, so the checkpoint stays.\"\nrun = [\"false\"]\n")
	model := "big"
	start := func(sets spec.Sets, mode Mode) {
		t.Helper()
		if code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Sets: sets, Dir: r.dir, Mode: mode, Front: newPersonFront(), Output: io.Discard}); err != nil || code == 0 {
			t.Fatalf("exit %d, %v", code, err)
		}
	}
	start(spec.Sets{"@ops": {Model: &model}}, Fresh)
	start(nil, Continue)
	if st, err := rundir.Read(r.dir); err != nil || st.Sets != nil {
		t.Errorf("after a continue with no sets, the record's sets %+v, %v", st.Sets, err)
	}
	start(spec.Sets{"@ops": {Model: &model}}, Continue)
	other := "small"
	start(spec.Sets{"@ops": {Command: []string{"ops-acp"}}, "@review": {Model: &other}}, Continue)
	st, err := rundir.Read(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	ops := st.Sets["@ops"]
	if len(st.Sets) != 2 || ops.Model != nil || !slices.Equal(ops.Command, []string{"ops-acp"}) ||
		st.Sets["@review"].Model == nil || *st.Sets["@review"].Model != other {
		t.Errorf("after a continue with sets, the record's sets %+v", st.Sets)
	}
}

type heard struct{ evs []engine.Event }

func (h *heard) Changed(ev engine.Event, _ []engine.StepState) { h.evs = append(h.evs, ev) }

// An item's event of a looprail step carries the title of the item's run,
// from that run's folder in the step's loop, and none while it has none;
// an item of any other step carries none.
func TestALooprailItemsEventCarriesItsRunsTitle(t *testing.T) {
	dir := t.TempDir()
	h := &heard{}
	obs := titled{observers: observers{h}, dir: dir}
	zero, one := 0, 1
	item := func(kind string, loops int, i *int) engine.Event {
		return engine.Event{Step: "single-ticket", Kind: kind, Status: engine.Running, Loops: loops, Item: i}
	}
	op := rundir.Operator(rundir.ItemRunDir(dir, "single-ticket", 2, 0))
	if err := os.MkdirAll(op.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(op.Title(), []byte("#1563\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	obs.Changed(item(spec.KindLooprail, 2, &zero), nil)
	obs.Changed(item(spec.KindLooprail, 2, &one), nil)
	obs.Changed(item(spec.KindLooprail, 1, &zero), nil)
	obs.Changed(item(spec.KindShell, 2, &zero), nil)
	obs.Changed(item(spec.KindLooprail, 2, nil), nil)
	want := []string{"#1563", "", "", "", ""}
	for i, ev := range h.evs {
		if ev.Title != want[i] {
			t.Errorf("event %d (%s, loop %d, item %v) has the title %q, want %q", i, ev.Kind, ev.Loops, ev.Item, ev.Title, want[i])
		}
	}
	if run := filepath.Dir(op.Dir); run != filepath.Join(dir, "steps", "single-ticket", "2", "items", "0", "run") {
		t.Errorf("the item's run folder is %s", run)
	}
}
