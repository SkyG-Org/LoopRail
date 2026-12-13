package rundir

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// OperatorDir is the folder of a run folder that the run's operator writes,
// and the only one: its notes, the run's title, reflection, answers, fix
// proposals, scripts and the transcripts of its turns, as OperatorPaths
// names them.
const OperatorDir = "operator"

// OperatorPaths are the files of the operator folder, as site/mds/run-folder.md lays it
// out.
type OperatorPaths struct {
	Dir string
}

// Operator are the operator folder's paths in the run folder dir.
func Operator(dir string) OperatorPaths {
	return OperatorPaths{Dir: filepath.Join(dir, OperatorDir)}
}

func (p OperatorPaths) Notes() string      { return filepath.Join(p.Dir, "notes.md") }
func (p OperatorPaths) Title() string      { return filepath.Join(p.Dir, "title.txt") }
func (p OperatorPaths) Status() string     { return filepath.Join(p.Dir, "status.jsonl") }
func (p OperatorPaths) Reflection() string { return filepath.Join(p.Dir, "reflection.md") }
func (p OperatorPaths) Scripts() string    { return filepath.Join(p.Dir, "scripts") }
func (p OperatorPaths) Answer(n int) string {
	return filepath.Join(p.Dir, "answers", strconv.Itoa(n)+".md")
}
func (p OperatorPaths) Proposal(n int) string {
	return filepath.Join(p.Dir, "proposals", strconv.Itoa(n)+".toml")
}
func (p OperatorPaths) Turn(n int) string { return filepath.Join(p.Dir, "turns", strconv.Itoa(n)) }

// The states of a run's operator: running from its start until the run
// ends, stopped then, failed once it failed, and reflected once it wrote
// the run's reflection.
const (
	OperatorRunning   = "running"
	OperatorStopped   = "stopped"
	OperatorFailed    = "failed"
	OperatorReflected = "reflected"
)

// noteLimit is how much of a note state.json keeps, as status shows it. The
// whole note is in operator/notes.md.
const noteLimit = 300

// OperatorState is the operator part of state.json: its state, why it
// failed, the run's title it set last, which State.Title holds unless a
// person's stands, its latest note on the run and on
// each step, each cut to noteLimit characters, and its latest status
// update, whose earlier ones are in operator/status.jsonl.
type OperatorState struct {
	State  string               `json:"state"`
	Error  string               `json:"error,omitempty"`
	Title  string               `json:"title,omitempty"`
	Note   string               `json:"note,omitempty"`
	Notes  map[string]string    `json:"notes,omitempty"`
	Status *engine.StatusUpdate `json:"status,omitempty"`
}

func (s *OperatorState) apply(ev engine.OperatorEvent) *OperatorState {
	if s == nil {
		s = &OperatorState{State: OperatorRunning}
	}
	switch ev.Kind {
	case engine.OperatorStarted:
		s.State, s.Error = OperatorRunning, ""
	case engine.OperatorFailed:
		s.State, s.Error = OperatorFailed, ev.Text
	case engine.OperatorReflect:
		s.State = OperatorReflected
	case engine.OperatorTitle:
		s.Title = ev.Text
	case engine.OperatorStatus:
		if ev.Status != nil {
			u := *ev.Status
			s.Status = &u
		}
	case engine.OperatorNote:
		note := cutNote(ev.Text)
		if ev.Step == "" {
			s.Note = note
			break
		}
		if s.Notes == nil {
			s.Notes = map[string]string{}
		}
		s.Notes[ev.Step] = note
	}
	return s
}

// applyOperator applies ev to the operator part of s, and a title it set
// to the title in force.
func (s *State) applyOperator(ev engine.OperatorEvent) {
	s.Operator = s.Operator.apply(ev)
	if ev.Kind == engine.OperatorTitle {
		s.operatorTitled()
	}
}

func cutNote(text string) string {
	r := []rune(text)
	if len(r) <= noteLimit {
		return text
	}
	return string(r[:noteLimit-1]) + "…"
}

func operatorEntry(ev engine.OperatorEvent) logs.Entry {
	d := logs.OperatorData{Event: ev.Kind, Seconds: ev.Seconds, Verdict: ev.Verdict, Edited: ev.Edited}
	if ev.Tokens != nil {
		d.Tokens = &logs.Tokens{In: ev.Tokens.In, Out: ev.Tokens.Out, Context: ev.Tokens.Context, Unknown: ev.Tokens.Unknown}
	}
	text := ev.Text
	if ev.Kind == engine.OperatorStatus && ev.Status != nil {
		text = ev.Status.Headline
	}
	return logs.Entry{Source: logs.SourceOperator, Kind: logs.KindOperator, Step: ev.Step, Item: ev.Item, Text: text, Data: d}
}

// Operator records what the run's operator did, in the run's log and in the
// operator part of state.json, and says whether it did. Once the record
// finished it records nothing, and AppendOperator records it instead.
func (r *Record) Operator(ev engine.OperatorEvent) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.st.applyOperator(ev)
	r.keep(r.write())
	r.run.Write(operatorEntry(ev))
	return true
}

// Revise records q as the revision of the open question of its step and
// item, under the same id, and returns that id. It is false when no
// question of that step and item is open.
func (r *Record) Revise(q engine.Question) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.open[questionKey(q.Step, q.Item)]
	if ok {
		r.writeQuestion(id, q, true)
	}
	return id, ok
}

// Resolution records how the latest question of res's step and item was
// resolved.
func (r *Record) Resolution(res engine.Resolution) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindResolution, Step: res.Step, Item: res.Item, Text: res.Answer,
		Data: logs.ResolutionData{ID: r.ids[questionKey(res.Step, res.Item)], Answer: res.Answer, Recommended: res.Recommended,
			Matched: res.Matched(), Verdict: res.Verdict, Fixed: res.Fixed, Failed: res.Failed.UTC(), Asked: res.Asked.UTC(), Answered: res.Answered.UTC(), Moving: res.Moving.UTC(),
			ToAnswer: res.ToAnswer().Seconds(), ToMoving: res.ToMoving().Seconds()}})
}

// AppendOperator records what the operator of a run that ended did, such as
// answer a question or reflect: into the operator producer of the run's
// latest session, and into the operator part of state.json. It leaves the
// checkpoint and the run's own log alone, so the run can still be
// continued and its open questions read as before. It fails while the run
// goes, whose operator records through its Record.
func AppendOperator(dir string, ev engine.OperatorEvent) error {
	if held(dir, RunLock) {
		return fmt.Errorf("the run in %s is still going: its operator records through the run", dir)
	}
	lock, err := Hold(dir, RunLock)
	if err != nil {
		return err
	}
	defer lock.Close()
	// A run that died left its PID, which no one may take for a live one's
	// while this holds the lock.
	if err := lock.Truncate(0); err != nil {
		return err
	}
	st, err := Read(dir)
	if err != nil {
		return err
	}
	log, err := logs.Reopen(dir, nil)
	if err != nil {
		return err
	}
	w := log.Operator(nil)
	w.Write(operatorEntry(ev))
	w.Close()
	if err := log.Close(); err != nil {
		return err
	}
	st.applyOperator(ev)
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return fsx.Replace(filepath.Join(dir, StateFile), append(b, '\n'), fsx.Options{Sync: true})
}
