package rundir

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
	return writeAtomic(path, []byte(title+"\n"))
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
	if r.st.Finished != nil {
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
// lock, and returns the state it wrote. It fails while the run goes, whose
// runner takes the title.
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
	return st, writeAtomic(filepath.Join(dir, StateFile), append(b, '\n'))
}
