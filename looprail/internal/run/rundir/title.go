package rundir

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// TitleFile is the title a person gave the run, in the run folder beside
// state.json. The operator's own is operator/title.txt; a person's wins
// wherever a title is shown, and locks the operator out of setting one.
const TitleFile = "title.txt"

// Who set the run's title in force, as State.TitleBy says it.
const (
	TitleByOperator = "operator"
	TitleByPerson   = "person"
)

// PersonTitle reads the title a person gave the run in dir, "" when none
// stands.
func PersonTitle(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, TitleFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// writePersonTitle writes the person's title, already cleaned, or removes
// it when title is empty.
func writePersonTitle(dir, title string) error {
	path := filepath.Join(dir, TitleFile)
	if title == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return fsx.Replace(path, []byte(title+"\n"), fsx.Options{Sync: true})
}

// ShownTitle is the run's title in force and who set it: a person's, else
// the operator's, "" when neither set one. A record an older looprail wrote
// holds only the operator's.
func (s State) ShownTitle() (title, by string) {
	if s.Title != "" {
		return s.Title, s.TitleBy
	}
	if s.Operator != nil && s.Operator.Title != "" {
		return s.Operator.Title, TitleByOperator
	}
	return "", ""
}

// retitle makes the title in force a person's, or with person empty the
// operator's last one.
func (s *State) retitle(person string) {
	switch {
	case person != "":
		s.Title, s.TitleBy = person, TitleByPerson
	case s.Operator != nil && s.Operator.Title != "":
		s.Title, s.TitleBy = s.Operator.Title, TitleByOperator
	default:
		s.Title, s.TitleBy = "", ""
	}
}

// operatorTitled takes the title the operator set, which is in force
// unless a person's stands.
func (s *State) operatorTitled() {
	if s.TitleBy != TitleByPerson {
		s.retitle("")
	}
}

// PersonTitle keeps the title a person gave the run, already cleaned, in
// the run folder and in state.json, where it wins over the operator's. An
// empty title clears it, and the operator's last title is in force again.
// It fails once the record finished.
func (r *Record) PersonTitle(title string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("the run ended")
	}
	if err := writePersonTitle(r.dir, title); err != nil {
		return err
	}
	r.st.retitle(title)
	return r.write()
}

// SetPersonTitle is PersonTitle for a run that ended, which no runner
// holds: it writes the run folder's title and state.json under the run's
// lock, appends the run's last run event to events.jsonl again with the
// title in force, so every front that reads the events shows it, and
// returns the state it wrote. It fails while the run goes, whose runner
// takes the title.
func SetPersonTitle(dir, title string) (State, error) {
	if held(dir, RunLock) {
		return State{}, fmt.Errorf("the run in %s is still going: its runner takes the title", dir)
	}
	lock, err := Hold(dir, RunLock)
	if err != nil {
		return State{}, err
	}
	defer lock.Close()
	if err := lock.Truncate(0); err != nil {
		return State{}, err
	}
	st, err := Read(dir)
	if err != nil {
		return State{}, err
	}
	if err := writePersonTitle(dir, title); err != nil {
		return State{}, err
	}
	st.retitle(title)
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return State{}, err
	}
	if err := fsx.Replace(filepath.Join(dir, StateFile), append(b, '\n'), fsx.Options{Sync: true}); err != nil {
		return State{}, err
	}
	shown, by := st.ShownTitle()
	return st, appendTitleEvent(dir, shown, by)
}

// appendTitleEvent appends the last run event of the run's events again,
// with title and by in place of its own, so a front that reads the events
// later shows the title and nothing else changes.
func appendTitleEvent(dir, title, by string) error {
	return appendRunEvent(dir, func(last map[string]json.RawMessage) {
		delete(last, "title")
		delete(last, "title_by")
		if title != "" {
			last["title"], _ = json.Marshal(title)
			last["title_by"], _ = json.Marshal(by)
		}
	})
}

// appendRunEvent appends the last run event of the run's events again, as
// edit changes it, for a run no runner holds. A run folder with no
// events.jsonl, which a front replays from state.json, or whose events
// hold no run event, gets none.
func appendRunEvent(dir string, edit func(last map[string]json.RawMessage)) error {
	if !exists(filepath.Join(dir, EventsFile)) {
		return nil
	}
	last, err := lastRunEvent(dir)
	if err != nil || last == nil {
		return err
	}
	edit(last)
	line, err := json.Marshal(last)
	if err != nil {
		return err
	}
	w, err := OpenEvents(dir)
	if err != nil {
		return err
	}
	if err := w.Write(line); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

// lastRunEvent is the last run event of the run's events, by its keys, nil
// when they hold none.
func lastRunEvent(dir string) (map[string]json.RawMessage, error) {
	r := ReadEvents(dir, func() bool { return false })
	defer r.Close()
	var last map[string]json.RawMessage
	for {
		raw, err := r.Next(context.Background())
		if errors.Is(err, io.EOF) {
			return last, nil
		}
		if err != nil {
			return nil, err
		}
		var line map[string]json.RawMessage
		if json.Unmarshal(raw, &line) != nil {
			continue
		}
		if ev, ok := line["event"]; ok && string(ev) == `"run"` {
			last = line
		}
	}
}

// RunTitle is the title of a looprail step's run in its run folder dir: the
// one a person gave it, which wins, else the one the operator of the run
// above it set in its operator/title.txt, "" when neither stands.
func RunTitle(dir string) string {
	if person, err := PersonTitle(dir); err == nil && person != "" {
		return person
	}
	b, err := os.ReadFile(Operator(dir).Title())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// NestedRun is the run folder, inside the run folder dir, of the for_each
// item's run name names, as run-waves[0]/single-ticket[2]: each part a
// looprail step of the run before it, with [<item>] for a for_each item, in
// the step's current loop. The last part names an item. It fails on a step
// that is no looprail step, and on a run that has not started.
func NestedRun(dir, name string) (string, error) {
	if _, _, ok := events.ItemRun(name); !ok {
		return "", fmt.Errorf("%q names no for_each item's run: name it <step>[<item>], as run_status names a step of it", name)
	}
	for part := range strings.SplitSeq(name, "/") {
		base, item := part, -1
		if step, i, ok := events.ItemRun(part); ok {
			base, item = step, i
		}
		st, err := Read(dir)
		if err != nil {
			return "", fmt.Errorf("the record of the run of %s: %w", part, err)
		}
		i := slices.IndexFunc(st.Steps, func(s engine.StepState) bool { return s.Name == base })
		if i < 0 {
			return "", fmt.Errorf("the run has no step %q", base)
		}
		if st.Steps[i].Kind != spec.KindLooprail {
			return "", fmt.Errorf("step %q is no looprail step, so it runs no run to title", base)
		}
		dir = stepRunDir(dir, base, st.Steps[i].Loops, item)
	}
	if !exists(filepath.Join(dir, StateFile)) {
		return "", fmt.Errorf("the run of %s has not started", name)
	}
	return dir, nil
}

// ItemRunDir is the run folder, inside the run folder dir, of the run of
// the item item of the for_each looprail step step in its loop loop, which
// keeps the run's title.
func ItemRunDir(dir, step string, loop, item int) string {
	return stepRunDir(dir, step, loop, item)
}

// stepRunDir is the run folder, inside the run folder dir, of the run of
// the looprail step step in its loop loop: of its item item, or with item
// -1 of the step that has no for_each.
func stepRunDir(dir, step string, loop, item int) string {
	dir = filepath.Join(dir, "steps", url.PathEscape(step), strconv.Itoa(loop))
	if item >= 0 {
		dir = filepath.Join(dir, "items", strconv.Itoa(item))
	}
	return filepath.Join(dir, "run")
}

// ShownNames names a step of the run in dir as the fronts show it: the
// step's name in the events, as run-waves[0]/single-ticket[2]/code, with
// each for_each item's run of a looprail step in it named by its title once
// it has one, as run-waves[wave 3]/single-ticket[#1563]/code, and by its
// index until then. It reads the titles once, when it is called.
func ShownNames(dir string) func(name string) string {
	titles := map[string]string{}
	for _, r := range TitledRuns(dir) {
		titles[r.Name] = r.Title
	}
	return func(name string) string {
		return events.ShownName(name, func(run string) string { return titles[run] })
	}
}

// TitledRun is a for_each item's run of a looprail step: its name, as
// run-waves[0]/single-ticket[2], the name shown for it, as
// run-waves[wave 3]/single-ticket[#1563], its title, "" for none, and its
// item's status.
type TitledRun struct {
	Name, Shown, Title, Status string
	// Inputs are the run's inputs, as its record holds them.
	Inputs map[string]any
}

// TitledRuns are the ItemRuns of the run in dir that have a title.
func TitledRuns(dir string) []TitledRun {
	return slices.DeleteFunc(ItemRuns(dir), func(r TitledRun) bool { return r.Title == "" })
}

// ItemRuns are the for_each items' runs of the looprail steps of the run in
// dir, those nested in them included, each in its step's current loop, in
// the order of the steps and their items, with their titles, "" for none.
func ItemRuns(dir string) []TitledRun {
	var out []TitledRun
	if st, err := Read(dir); err == nil {
		itemRuns(dir, st, "", &out)
	}
	titles := map[string]string{}
	for _, r := range out {
		titles[r.Name] = r.Title
	}
	for i := range out {
		out[i].Shown = events.ShownName(out[i].Name, func(run string) string { return titles[run] })
	}
	return out
}

func itemRuns(dir string, st State, prefix string, out *[]TitledRun) {
	for _, s := range st.Steps {
		if s.Kind != spec.KindLooprail || s.Loops == 0 {
			continue
		}
		base := filepath.Join(dir, "steps", url.PathEscape(s.Name), strconv.Itoa(s.Loops))
		items, _ := os.ReadDir(filepath.Join(base, "items"))
		if len(items) == 0 {
			run := stepRunDir(dir, s.Name, s.Loops, -1)
			if child, err := Read(run); err == nil {
				itemRuns(run, child, prefix+s.Name+"/", out)
			}
			continue
		}
		slices.SortFunc(items, func(a, b os.DirEntry) int { return byNumber(a.Name(), b.Name()) })
		for _, it := range items {
			n, err := strconv.Atoi(it.Name())
			if err != nil {
				continue
			}
			run := ItemRunDir(dir, s.Name, s.Loops, n)
			name := prefix + events.ItemRunName(s.Name, n)
			child, err := Read(run)
			if err != nil {
				continue
			}
			*out = append(*out, TitledRun{Name: name, Title: RunTitle(run), Status: itemStatus(s, n), Inputs: child.Inputs})
			itemRuns(run, child, name+"/", out)
		}
	}
}

// itemStatus is the status of item i of the for_each step s, whose run
// started: running when its record holds none yet.
func itemStatus(s engine.StepState, i int) string {
	for _, it := range s.Items {
		if it.Index == i {
			return it.Status
		}
	}
	return engine.Running
}
