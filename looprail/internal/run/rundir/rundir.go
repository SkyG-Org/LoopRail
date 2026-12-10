// Package rundir keeps the record of a run in its run folder: state.json
// with every step's state and the run's own state, the run's own log under logs/ with every step
// event, question and answer, each unit's files under steps/, and what the
// run's operator writes under operator/.
package rundir

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const (
	StateFile = "state.json"
	stepsDir  = "steps"
	logsDir   = "logs"
	previous  = "previous"
)

type State struct {
	Looprail string `json:"loop"`
	File     string `json:"file,omitempty"`
	// Project is the absolute folder the run started in, which File and
	// the looprail steps' paths are relative to.
	Project string         `json:"project,omitempty"`
	Hash    string         `json:"hash"`
	Inputs  map[string]any `json:"inputs"`
	// Sets are the run's --set @<agent> sets, as given, which ask and
	// reflect apply again once the run ended. They hold no step's env.
	Sets     spec.Sets  `json:"sets,omitempty"`
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished,omitempty"`
	Exit     *int       `json:"exit,omitempty"`
	// End is how the run ended, one of the End values. A record an older
	// looprail wrote has none.
	End string `json:"end,omitempty"`
	// Pause is engine.Pausing or engine.Paused while a person has the run
	// paused, and empty otherwise.
	Pause string             `json:"pause,omitempty"`
	Steps []engine.StepState `json:"steps"`
	// Changes is what the run's agents changed and read, those of its
	// looprail steps included.
	Changes *engine.Changes `json:"changes,omitempty"`
	// Limits is how many units hold or wait for each limit key's slots, as
	// the run's slots last said. A looprail step's run shares its parent's.
	Limits map[string]engine.Usage `json:"limits,omitempty"`
	// Each is the list each for_each step's current loop runs over, by step.
	Each map[string][]any `json:"each,omitempty"`
	// Title is the run's title in force, and TitleBy who set it:
	// TitleByPerson, whose title wins, or TitleByOperator. ShownTitle reads
	// them, and the operator's title for a record an older looprail wrote.
	Title   string `json:"title,omitempty"`
	TitleBy string `json:"title_by,omitempty"`
	// Operator is what the run's operator is doing, nil for a run with none.
	Operator *OperatorState `json:"operator,omitempty"`
	// State is the run's state, as its last change left it, nil for a file
	// with no [state].
	State map[string]any `json:"state,omitempty"`
	// Outputs are the values of the file's [outputs] that have one, once the
	// run ended, by name: those of its passed steps, even when it failed. A
	// looprail step's run records them too.
	Outputs map[string]any `json:"outputs,omitempty"`
	// NeedsPerson is the question an unattended run stopped at, nil for a
	// run that stopped at none.
	NeedsPerson *NeedsPerson `json:"needs_person,omitempty"`
	// WaitMs is how long the session's wait steps waited on their
	// condition, in milliseconds, summed over the steps, as of the last wait
	// that ended: neither time a person was waited on nor time a step
	// worked (LRP-0041).
	WaitMs int64 `json:"wait_ms,omitempty"`
}

// NeedsPerson is the first question an unattended run stopped at, as nobody
// could be asked it: the step that asked, as a looprail step's run's step
// shows under the looprail step, the question whole, and the command that
// continues the run, attended, from its checkpoint. The question has no id,
// as nobody can answer it.
type NeedsPerson struct {
	Question Question `json:"question"`
	Resume   string   `json:"resume"`
}

// How a run ended, as State.End and the std done event say it.
const (
	EndPassed      = "passed"
	EndFailed      = "failed"
	EndCancelled   = "cancelled"
	EndInterrupted = "interrupted"
)

// Record writes a run's record as it happens.
type Record struct {
	dir   string
	lock  *os.File
	mu    sync.Mutex
	st    State
	log   *logs.Log
	run   *logs.Writer
	asked int
	// closed is set once Finish closed the record.
	closed bool
	// abandoned is set once Abandon wrote the record's last state.json.
	abandoned bool
	// open holds the id of each step's and item's open question, and ids
	// the id of its latest question, open or not, by questionKey.
	open map[string]string
	ids  map[string]string
	// waits holds when each open wait was last recorded, by its id.
	waits map[string]waitMark
	err   error
	// lmu guards limits, the slots' latest usage, apart from mu.
	lmu    sync.Mutex
	limits map[string]engine.Usage
}

// DefaultDir is the run folder for a looprail and its inputs, so the same
// invocation finds the same folder. The runs folder RunDirEnv names holds
// every project's runs, so there the working directory is part of the key,
// symlinks resolved, so a project reached through a symlink and through its
// real path finds the same folder.
func DefaultDir(looprailPath, name string, inputs map[string]any) string {
	base := name
	if looprailPath != "" {
		base = strings.TrimSuffix(filepath.Base(looprailPath), filepath.Ext(looprailPath))
	}
	key := looprailPath
	if SharedRunsDir() != "" {
		key = spec.Resolved(".") + "\x00" + looprailPath
	}
	b, _ := json.Marshal(inputs)
	sum := sha256.Sum256(append([]byte(key+"\x00"), b...))
	return filepath.Join(RunsDir("."), base+"-"+hex.EncodeToString(sum[:])[:12])
}

// Open starts a new record in dir. A record already there, and its
// checkpoint, are moved into previous/, so a run that stops is never picked
// up again. When cont is set the run continues from its checkpoint, so the
// record already there continues too. The record holds RunLock until
// Finish, so a reader can tell a live run from a dead one. When this
// process claimed dir, the claim holds RunLock instead, past Finish.
func Open(dir string, st State, cont bool) (*Record, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if claimed(dir) {
		return open(dir, st, cont)
	}
	lock, err := Hold(dir, RunLock)
	if err != nil {
		return nil, err
	}
	if err := recordPID(lock); err != nil {
		lock.Close()
		return nil, err
	}
	r, err := open(dir, st, cont)
	if err != nil {
		lock.Close()
		return nil, err
	}
	r.lock = lock
	return r, nil
}

func open(dir string, st State, cont bool) (*Record, error) {
	if !cont {
		if err := archive(dir); err != nil {
			return nil, fmt.Errorf("keeping the previous record: %w", err)
		}
	}
	log, err := logs.Open(dir, nil)
	if err != nil {
		return nil, err
	}
	r := &Record{dir: dir, st: st, log: log, run: log.Run(nil), open: map[string]string{}, ids: map[string]string{}}
	if err := r.write(); err != nil {
		log.Close()
		return nil, err
	}
	return r, nil
}

func archive(dir string) error {
	old, err := Read(dir)
	if errors.Is(err, fs.ErrNotExist) && !HasCheckpoint(dir) {
		return nil
	}
	stamp := time.Now().UTC()
	if err == nil {
		stamp = old.Started.UTC()
	}
	dest := filepath.Join(dir, previous, stamp.Format("20060102T150405Z"))
	for n := 2; exists(dest); n++ {
		dest = filepath.Join(dir, previous, fmt.Sprintf("%s-%d", stamp.Format("20060102T150405Z"), n))
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	events, err := filepath.Glob(filepath.Join(dir, "events*.jsonl"))
	if err != nil {
		return err
	}
	names := []string{StateFile, logsDir, stepsDir, CheckpointFile, OperatorDir, RepliesFile, TitleFile}
	for _, path := range events {
		names = append(names, filepath.Base(path))
	}
	for _, name := range names {
		if err := os.Rename(filepath.Join(dir, name), filepath.Join(dest, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Changed records a step's change. It makes Record an engine.Observer.
func (r *Record) Changed(ev engine.Event, steps []engine.StepState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.Steps = steps
	r.st.Each = eachOf(steps)
	if ev.Run != nil {
		r.st.Changes = ev.Run
	}
	// The state goes first: a reader that sees the step record then also
	// sees the steps it brought, such as their outputs.
	r.keep(r.write())
	r.run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStep, Step: ev.Step, Loop: ev.Loops, Item: ev.Item,
		Text: ev.Status, Data: stepData(ev)})
}

var _ engine.StateObserver = (*Record)(nil)

// StateChanged records the run's state. It makes Record an
// engine.StateObserver.
func (r *Record) StateChanged(st map[string]any, _ *engine.StateChange) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.State = st
	r.keep(r.write())
}

// eachOf is the list each for_each step of steps runs over, nil when none
// does.
func eachOf(steps []engine.StepState) map[string][]any {
	var each map[string][]any
	for _, s := range steps {
		if len(s.Each) == 0 {
			continue
		}
		if each == nil {
			each = map[string][]any{}
		}
		each[s.Name] = s.Each
	}
	return each
}

// Limits keeps the slots' usage, which the next write of the state holds.
// It never waits for a write, so it does not hold up the slots. It makes
// Record a flow.LimitsObserver.
func (r *Record) Limits(usage map[string]engine.Usage) {
	r.lmu.Lock()
	defer r.lmu.Unlock()
	r.limits = usage
}

// Pause records the run's pause state, as engine.Gate.State says it. It
// makes Record a flow.PauseObserver.
func (r *Record) Pause(state string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st.Finished != nil || r.st.Pause == state {
		return
	}
	r.st.Pause = state
	r.keep(r.write())
}

// stepData is the data of ev's step record.
func stepData(ev engine.Event) logs.StepData {
	d := logs.StepData{Status: ev.Status, Loops: ev.Loops, Error: ev.Error, Outcome: ev.Outcome,
		Started: ev.Started, Finished: ev.Finished, Model: ev.Model, Brief: ev.Brief, Input: ev.Input, Output: ev.Output,
		Waiting: ev.Waiting, Retry: ev.Retry, Feedback: ev.Feedback,
		Changes: changes(ev.Changes), RunChanges: changes(ev.Run)}
	if ev.Kind == spec.KindShellGate || ev.Kind == spec.KindAgentGate {
		d.Accepted = &ev.Accepted
	}
	if ev.Tokens != nil {
		d.Tokens = &logs.Tokens{In: ev.Tokens.In, Out: ev.Tokens.Out, Context: ev.Tokens.Context, Unknown: ev.Tokens.Unknown}
	}
	return d
}

func changes(c *engine.Changes) *logs.Changes {
	if c == nil {
		return nil
	}
	return &logs.Changes{Added: c.Added, Removed: c.Removed, FilesEdited: c.FilesEdited, FilesRead: c.FilesRead}
}

// Question records q being asked, and returns the id its answer names:
// the session and the question's number in it, as 2-1.
func (r *Record) Question(q engine.Question) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked++
	id := fmt.Sprintf("%d-%d", r.log.Session(), r.asked)
	key := questionKey(q.Step, q.Item)
	r.open[key], r.ids[key] = id, id
	r.writeQuestion(id, q, false)
	return id
}

func (r *Record) writeQuestion(id string, q engine.Question, revised bool) {
	data := questionData(id, q)
	data.Revised = revised
	if f := q.Failure; f != nil {
		data.Failure, data.Output, data.Log, data.Summary, data.Reply, data.SessionError =
			f.Error, f.Output, inFolder(r.dir, f.Log), f.Summary, f.Reply, f.SessionError
		if f.Operator != nil {
			b, err := json.Marshal(f.Operator)
			r.keep(err)
			data.Operator = b
		}
	}
	r.run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: q.Step, Item: q.Item, Text: q.Ask, Data: data})
}

// questionData is the data of the question record of q under id, but its
// failure. engineQuestion reads it back.
func questionData(id string, q engine.Question) logs.QuestionData {
	d := logs.QuestionData{ID: id, Choices: q.Choices, About: q.About, Source: q.Source, Prompt: q.Prompt, Kind: q.Kind, Schema: q.Schema, Default: q.Default}
	for _, o := range q.Options {
		d.Options = append(d.Options, logs.QuestionOption(o))
	}
	for _, a := range q.Attachments {
		d.Attachments = append(d.Attachments, logs.QuestionAttachment(a))
	}
	if q.Proposal != nil {
		p := logs.QuestionProposal(*q.Proposal)
		d.Proposal = &p
	}
	return d
}

// engineQuestion is the question the record r with its data d asked, but
// its failure: questionData the other way.
func engineQuestion(r logs.Record, d logs.QuestionData) engine.Question {
	q := engine.Question{Step: r.Step, Item: r.Item, Ask: r.Text, Choices: d.Choices, About: d.About, Source: d.Source, Prompt: d.Prompt, Kind: d.Kind,
		Schema: d.Schema, Default: d.Default}
	for _, o := range d.Options {
		q.Options = append(q.Options, engine.Option(o))
	}
	for _, a := range d.Attachments {
		q.Attachments = append(q.Attachments, engine.Attachment(a))
	}
	if d.Proposal != nil {
		p := engine.Proposal(*d.Proposal)
		q.Proposal = &p
	}
	return q
}

// NeededPerson records q as the question the unattended run stopped at,
// with resume, the command that continues it. Only the first is kept.
func (r *Record) NeededPerson(q engine.Question, resume string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st.NeedsPerson != nil || r.closed {
		return
	}
	r.st.NeedsPerson = &NeedsPerson{Question: QuestionOf(q), Resume: resume}
	r.keep(r.write())
}

// inFolder is path relative to the run folder dir, with slashes, when it
// is inside it, so a moved or copied run folder still names its own log
// folder. Any other path stays as it is.
func inFolder(dir, path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return path
	}
	if rel := engine.RelTo(abs, path); rel != path {
		return filepath.ToSlash(rel)
	}
	return path
}

// questionKey names the step and item a question is about.
func questionKey(step string, item *int) string {
	if item == nil {
		return step
	}
	return fmt.Sprintf("%s\x00%d", step, *item)
}

// Answer records a's answer to the question q that Question gave id. Its
// text is what the person said, or the action they took when they said
// nothing. q's Hide hides secrets in every text of it the record holds.
func (r *Record) Answer(id string, q engine.Question, a engine.Answer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if key := questionKey(q.Step, q.Item); r.open[key] == id {
		delete(r.open, key)
	}
	text := a.Text
	if text == "" {
		text = a.Action
	}
	data := logs.AnswerData{ID: id, Choice: a.Action, Values: a.Values, Files: a.Files, Declined: a.Declined}
	if hide := q.Hide; hide != nil {
		text, data.Values, data.Files = hide(text), hideIn(a.Values, hide), nil
		for _, f := range a.Files {
			data.Files = append(data.Files, hide(f))
		}
	}
	r.run.Write(logs.Entry{Source: logs.SourceHuman, Kind: logs.KindAnswer, Step: q.Step, Item: q.Item, Text: text, Data: data})
}

// Closed records that the question q that Question gave id got no answer,
// because of err, so it is no longer open and Revise leaves it alone.
func (r *Record) Closed(id string, q engine.Question, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if key := questionKey(q.Step, q.Item); r.open[key] == id {
		delete(r.open, key)
	}
	text := closedWhy(err)
	if q.Hide != nil {
		text = q.Hide(text)
	}
	r.run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindClosed, Step: q.Step, Item: q.Item, Text: text,
		Data: logs.ClosedData{ID: id}})
}

// closedWhy says why a question closed with err.
func closedWhy(err error) string {
	var nobody *engine.NobodyError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &nobody):
		return "nobody to ask"
	}
	return err.Error()
}

// hideIn is v, a decoded JSON value, with hide run over each string it
// holds, keys too.
func hideIn(v any, hide func(string) string) any {
	switch v := v.(type) {
	case string:
		return hide(v)
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = hideIn(e, hide)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[hide(k)] = hideIn(e, hide)
		}
		return out
	}
	return v
}

// Log is the run folder's log for this session, which the run's steps
// write to as well. Finish closes it.
func (r *Record) Log() *logs.Log { return r.log }

func (r *Record) keep(err error) {
	if err != nil && r.err == nil {
		r.err = err
	}
}

// SetChanges records the run's changes as its tally has them: a looprail
// step's steps change them without an event of the run's own.
func (r *Record) SetChanges(c *engine.Changes) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c == nil || r.st.Changes != nil && *r.st.Changes == *c {
		return
	}
	r.st.Changes = c
	if r.st.Finished == nil {
		r.keep(r.write())
	}
}

// Ended records the exit code and how the run ended, and when, in
// state.json, so they are read before the record closes: the run's
// operator still records through it while it finishes its turns. Pause and
// a person's title are no longer taken.
func (r *Record) Ended(exit int, end string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ended(exit, end)
	r.keep(r.write())
}

func (r *Record) ended(exit int, end string) {
	if r.st.Finished == nil {
		now := time.Now().UTC()
		r.st.Finished = &now
	}
	r.st.Exit, r.st.End, r.st.Pause = &exit, end, ""
}

// Finish records the exit code and how the run ended, as Ended does, and
// closes the record. It returns the first error writing the record met.
func (r *Record) Finish(exit int, end string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ended(exit, end)
	r.closed = true
	if op := r.st.Operator; op != nil && op.State == OperatorRunning {
		op.State = OperatorStopped
	}
	r.keep(r.write())
	r.run.Close()
	r.keep(r.log.Close())
	if r.lock != nil {
		r.lock.Truncate(0)
		r.lock.Close()
	}
	return r.err
}

// Abandon is for a process about to be killed with its run still going: it
// records the exit code and how the run ended, as Ended does, unless the
// run already recorded its end, and writes no state.json after that, so
// the record never shows a run with no end. It leaves the log and RunLock
// to the process's death. It answers the exit code and the end the record
// holds, which are the run's own when it had recorded them.
func (r *Record) Abandon(exit int, end string) (int, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var err error
	if !r.abandoned && !r.closed {
		if r.st.Finished == nil {
			r.ended(exit, end)
		}
		if op := r.st.Operator; op != nil && op.State == OperatorRunning {
			op.State = OperatorStopped
		}
		err = r.write()
		r.abandoned = true
	}
	if r.st.Exit != nil && r.st.End != "" {
		return *r.st.Exit, r.st.End, err
	}
	return exit, end, err
}

func (r *Record) write() error {
	if r.abandoned {
		return nil
	}
	r.lmu.Lock()
	if r.limits != nil {
		r.st.Limits = r.limits
	}
	r.lmu.Unlock()
	b, err := json.MarshalIndent(r.st, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(r.dir, StateFile), append(b, '\n'))
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Read reads the record in a run folder.
func Read(dir string) (State, error) {
	var st State
	b, err := os.ReadFile(filepath.Join(dir, StateFile))
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("%s: %w", filepath.Join(dir, StateFile), err)
	}
	return st, nil
}

// SetOutputs records the run's outputs, as State.Outputs says. It is called
// as the run ends, before Ended or Finish.
func (r *Record) SetOutputs(outputs map[string]any) {
	if r == nil || len(outputs) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.Outputs = outputs
	if r.st.Finished == nil {
		r.keep(r.write())
	}
}

// Wait records w, a wait step that began to wait, and returns its id, from
// the count questions take theirs from, as 2-3. WaitUpdated records it
// anew, and WaitEnded closes it.
func (r *Record) Wait(w engine.Wait) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked++
	id := fmt.Sprintf("%d-%d", r.log.Session(), r.asked)
	r.writeWait(id, w)
	return id
}

// waitRecordEvery is how often at most WaitUpdated records a wait anew
// when only its counts and times changed, such as the requests of
// until.api, which a poll of 1s would otherwise record every second.
const waitRecordEvery = 10 * time.Second

// waitMark is when a wait was last recorded, and what of it, by waitKey.
type waitMark struct {
	at  time.Time
	key string
}

// waitKey is what of w WaitUpdated records at once when it changes: the
// attempt, a retry_delay, whether it takes a signal, the command that runs
// and the status and the unanswered count of until.api.
func waitKey(w engine.Wait) string {
	key := fmt.Sprintf("%d|%t|%t|%s", w.Attempt, w.RetryAt != nil, w.Signal, w.Command)
	if w.API != nil {
		key += fmt.Sprintf("|%d|%d", w.API.Status, w.API.Unanswered)
	}
	return key
}

// WaitUpdated records the wait id anew as w: at once when what waitKey
// says changed, and otherwise once waitRecordEvery passed since its last
// record. It says whether it recorded w, so a front end shows the wait as
// often as the record does, and no more.
func (r *Record) WaitUpdated(id string, w engine.Wait) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m, ok := r.waits[id]; ok && m.key == waitKey(w) && time.Since(m.at) < waitRecordEvery {
		return false
	}
	r.writeWait(id, w)
	return true
}

func (r *Record) writeWait(id string, w engine.Wait) {
	d := logs.WaitData{ID: id, Until: w.Until, Since: w.Since, Attempt: w.Attempt, Attempts: w.Attempts, Timeout: w.Timeout,
		TimeoutAt: w.TimeoutAt, RetryAt: w.RetryAt, Signal: w.Signal, Command: w.Command}
	if w.API != nil {
		api := logs.WaitAPIData(*w.API)
		d.API = &api
	}
	r.run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindWait, Step: w.Step, Item: w.Item, Text: w.Description, Data: d})
	if r.waits == nil {
		r.waits = map[string]waitMark{}
	}
	r.waits[id] = waitMark{at: time.Now(), key: waitKey(w)}
}

// WaitEnded records that the wait id of w ended, after it waited for
// waited: its condition held, it failed or timed out, or the run stopped.
// The record's WaitMs counts waited.
func (r *Record) WaitEnded(id string, w engine.Wait, waited time.Duration) {
	r.run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindClosed, Step: w.Step, Item: w.Item, Text: "the wait ended",
		Data: logs.ClosedData{ID: id}})
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.waits, id)
	r.st.WaitMs += waited.Milliseconds()
	if r.st.Finished == nil {
		r.keep(r.write())
	}
}
