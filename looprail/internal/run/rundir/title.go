package rundir

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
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
