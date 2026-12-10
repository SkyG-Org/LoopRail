package rundir

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// Question is a question a run asked and nobody has answered yet: its id
// in the run's log, the choices an answer may name, and the failure it asks
// about, with the operator's response once it investigated, or what a
// question about no step, the operator's, is about. An agent's question
// also holds its source, the shape of the answer it wants, the
// files it shows and the operator's proposal.
//
// WaitingOn says what the run waits on: WaitingOnHuman for a question, and
// WaitingOnWait for a wait step waiting on its condition (LRP-0041). A
// WaitingOnWait entry carries the wait step and its for_each item, the
// step's description, the condition it waits on and when it began to
// wait, and no ask or choices: nobody answers it.
type Question struct {
	ID          string              `json:"id"`
	Step        string              `json:"step"`
	Item        *int                `json:"item,omitempty"`
	Ask         string              `json:"ask"`
	Choices     []string            `json:"choices,omitempty"`
	Failure     *engine.Failure     `json:"failure,omitempty"`
	About       string              `json:"about,omitempty"`
	Source      string              `json:"source,omitempty"`
	Kind        string              `json:"kind,omitempty"`
	Options     []engine.Option     `json:"options,omitempty"`
	Schema      json.RawMessage     `json:"schema,omitempty"`
	Default     any                 `json:"default,omitempty"`
	Attachments []engine.Attachment `json:"attachments,omitempty"`
	Proposal    *engine.Proposal    `json:"proposal,omitempty"`
	WaitingOn   string              `json:"waiting_on,omitempty" jsonschema:"what the run waits on: human for a person's answer, or wait for a wait step waiting on its condition (LRP-0041), which nobody answers"`
	Description string              `json:"description,omitempty" jsonschema:"for a waiting_on wait entry, which has no ask or choices: the wait step's description, what it waits for"`
	Until       string              `json:"until,omitempty" jsonschema:"for a waiting_on wait entry: the condition the step waits on, as file, command, signal or api"`
	Since       *time.Time          `json:"since,omitempty" jsonschema:"for a waiting_on wait entry: when the step began to wait"`
	Attempt     int                 `json:"attempt,omitempty" jsonschema:"for a waiting_on wait entry: the attempt under way, from 1"`
	Attempts    int                 `json:"attempts,omitempty" jsonschema:"for a waiting_on wait entry: how many attempts the step may make, its retries and its first"`
	Timeout     string              `json:"timeout,omitempty" jsonschema:"for a waiting_on wait entry: the step's timeout, as written; absent with none"`
	TimeoutAt   *time.Time          `json:"timeout_at,omitempty" jsonschema:"for a waiting_on wait entry: when the attempt's timeout runs out; absent with none, and in a retry_delay"`
	RetryAt     *time.Time          `json:"retry_at,omitempty" jsonschema:"for a waiting_on wait entry: set while the step is in its retry_delay, when its next attempt starts to wait"`
	Signal      bool                `json:"takes_signal,omitempty" jsonschema:"for a waiting_on wait entry on until.signal: the step takes a signal now, a release or a failure"`
	Command     string              `json:"runs,omitempty" jsonschema:"for a waiting_on wait entry on until.command: the command that runs, its hidden values masked"`
	API         *engine.WaitAPI     `json:"api,omitempty" jsonschema:"for a waiting_on wait entry on until.api: what its requests met in the attempt under way"`
}

// What a run waits on, as a Question's WaitingOn and the --std question
// event's waiting_on say it: a person's answer, or a wait step's condition
// (LRP-0041).
const (
	WaitingOnHuman = "human"
	WaitingOnWait  = "wait"
)

// Activity is what the run's own log says about a run: when it last
// changed, and the questions its latest session asked that are still open,
// oldest first.
type Activity struct {
	Last time.Time
	Open []Question
	// started is when the latest session's first record was written.
	started time.Time
}

// ReadNestedActivity is NestedActivity of the run folder dir and the runs
// of its looprail steps, as ChildRuns finds them.
func ReadNestedActivity(dir string) (Activity, error) {
	return NestedActivity(dir, ChildRuns(dir))
}

// NestedActivity is ReadActivity of the run folder dir with the open
// questions of children, the runs of its looprail steps, after the run's
// own. A looprail step's run records its questions in its own log, and
// numbers them on its own, so each of its questions takes the prefix its
// steps show under on its id and its step, as code[0]/1-2 and
// code[0]/implement, the step the run's events name. A child run that
// ended, or whose log has nothing since the run's latest session started,
// asks nothing. Last is the latest change of any of them.
func NestedActivity(dir string, children []ChildRun) (Activity, error) {
	a, err := ReadActivity(dir)
	if err != nil {
		return a, err
	}
	for _, c := range children {
		if c.State.Exit != nil {
			continue
		}
		ca, err := ReadActivity(filepath.Join(dir, filepath.FromSlash(c.Rel)))
		if err != nil || ca.Last.Before(a.started) {
			continue
		}
		if ca.Last.After(a.Last) {
			a.Last = ca.Last
		}
		for _, q := range ca.Open {
			q.ID, q.Step = c.Prefix+q.ID, c.Prefix+q.Step
			a.Open = append(a.Open, q)
		}
	}
	return a, nil
}

// ReadActivity reads the looprail producer of the run folder's logs, not
// those of its looprail steps: ReadNestedActivity reads those too. A
// folder without one has no activity. A question of an earlier session can
// no longer be answered, so it is not open, nor is one answered or closed.
// A revised question takes the place of the one it revises.
func ReadActivity(dir string) (Activity, error) {
	var a Activity
	page, err := logs.Search(dir, logs.Query{}, logs.NoNested(), logs.OnlyProducer(logs.RunProducer))
	if err != nil || len(page.Records) == 0 {
		return a, err
	}
	newest := page.Records[0]
	a.Last = newest.At
	var order []string
	open := map[string]Question{}
	for _, r := range slices.Backward(page.Records) {
		if r.Session != newest.Session {
			continue
		}
		if a.started.IsZero() {
			a.started = r.At
		}
		switch r.Kind {
		case logs.KindQuestion:
			var d logs.QuestionData
			if json.Unmarshal(r.Data, &d) != nil {
				continue
			}
			if _, ok := open[d.ID]; !ok {
				order = append(order, d.ID)
			}
			open[d.ID] = questionOf(dir, r, d)
		case logs.KindWait:
			var d logs.WaitData
			if json.Unmarshal(r.Data, &d) != nil {
				continue
			}
			if _, ok := open[d.ID]; !ok {
				order = append(order, d.ID)
			}
			open[d.ID] = waitQuestion(r, d)
		case logs.KindAnswer, logs.KindClosed:
			var d logs.ClosedData
			if json.Unmarshal(r.Data, &d) == nil {
				delete(open, d.ID)
			}
		}
	}
	for _, id := range order {
		if q, ok := open[id]; ok {
			a.Open = append(a.Open, q)
			delete(open, id)
		}
	}
	return a, nil
}

// questionOf is the question the run's log record r, with its data d,
// asked.
func questionOf(dir string, r logs.Record, d logs.QuestionData) Question {
	eq := engineQuestion(r, d)
	eq.Failure = failureOf(dir, d)
	q := QuestionOf(eq)
	q.ID = d.ID
	return q
}

// QuestionOf is the question q, with no id, which waits on a person.
func QuestionOf(q engine.Question) Question {
	return Question{Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices, Failure: q.Failure, About: q.About,
		Source: q.Source, Kind: q.Kind, Options: q.Options, Schema: q.Schema, Default: q.Default,
		Attachments: q.Attachments, Proposal: q.Proposal, WaitingOn: WaitingOnHuman}
}

// failureOf is the failure a question's data holds, nil for a question
// about none. Its log folder, relative to the run folder dir in the data,
// is a path again.
func failureOf(dir string, d logs.QuestionData) *engine.Failure {
	f := engine.Failure{Error: d.Failure, Output: d.Output, Log: d.Log, Summary: d.Summary, Reply: d.Reply, SessionError: d.SessionError}
	if f.Log != "" && !filepath.IsAbs(f.Log) {
		f.Log = filepath.Join(dir, filepath.FromSlash(f.Log))
	}
	if len(d.Operator) > 0 {
		var op engine.OperatorResponse
		if json.Unmarshal(d.Operator, &op) == nil {
			f.Operator = &op
		}
	}
	if f == (engine.Failure{}) {
		return nil
	}
	return &f
}

// dirName is the folder under a home that holds looprail's slots. The runs
// are in SharedRunsDir.
const dirName = ".looprail"

// Base is project's looprail folder.
func Base(project string) string { return filepath.Join(project, dirName) }

// SlotsDir is where every run of one home shares the kind limits: see
// engine.KindSlots.
func SlotsDir(home string) string {
	return filepath.Join(Base(home), "slots")
}

// RunDirEnv names the environment variable that replaces every project's
// runs folder with one folder. Unset or empty, it is DefaultRunDir.
const RunDirEnv = "LOOPRAIL_RUN_DIR"

// DefaultRunDir is the runs folder when RunDirEnv is unset or empty, relative
// to the working directory like any RunDirEnv value.
const DefaultRunDir = ".tmp/agents/looprail/runs"

// RunsDir is the folder that holds a project's run folders. It is
// SharedRunsDir for every project, so the project picks none.
func RunsDir(_ string) string { return SharedRunsDir() }

// SharedRunsDir is the absolute folder RunDirEnv names, else the config
// file's run.dir, resolved against the working directory, or DefaultRunDir
// when neither names one.
func SharedRunsDir() string {
	home, _ := os.UserHomeDir()
	return SharedRunsDirIn(ConfiguredRunDir(os.Getenv(RunDirEnv), home), "")
}

// ConfiguredRunDir is the runs folder RunDirEnv's value env names, else the
// one home's config file names, or "" for neither. A config file that
// cannot be used names none here: the commands that load settings stop on
// it themselves.
func ConfiguredRunDir(env, home string) string {
	if env != "" {
		return env
	}
	return userconfig.RunDir(home)
}

// SharedRunsDirIn is SharedRunsDir for the RunDirEnv value env and the
// working directory wd, for a caller that holds its own environment. An
// empty wd is this process's.
func SharedRunsDirIn(env, wd string) string {
	if env == "" {
		env = DefaultRunDir
	}
	if wd != "" && !filepath.IsAbs(env) {
		env = filepath.Join(wd, env)
	}
	if abs, err := filepath.Abs(env); err == nil {
		return abs
	}
	return filepath.Clean(env)
}

// Find returns the run folder that arg names: a folder holding a record,
// or the id of a run under the project's RunsDir, as looprail runs lists it.
func Find(project, arg string) (string, error) {
	if exists(filepath.Join(arg, StateFile)) {
		return arg, nil
	}
	if arg != "" && !strings.ContainsRune(arg, filepath.Separator) {
		dir := filepath.Join(RunsDir(project), arg)
		if exists(filepath.Join(dir, StateFile)) {
			return dir, nil
		}
	}
	return "", fmt.Errorf("%s is neither a run folder nor the id of a run under %s", arg, RunsDir(project))
}

// Waits tells whether q is a wait step waiting on its condition, which
// nobody answers, rather than a question for a person.
func (q Question) Waits() bool { return q.WaitingOn == WaitingOnWait }

// waitQuestion is the wait the run's log record r, with its data d, shows.
func waitQuestion(r logs.Record, d logs.WaitData) Question {
	since := d.Since
	q := Question{ID: d.ID, Step: r.Step, Item: r.Item, WaitingOn: WaitingOnWait, Description: r.Text, Until: d.Until, Since: &since,
		Attempt: d.Attempt, Attempts: d.Attempts, Timeout: d.Timeout, TimeoutAt: d.TimeoutAt, RetryAt: d.RetryAt, Signal: d.Signal, Command: d.Command}
	if d.API != nil {
		api := engine.WaitAPI(*d.API)
		q.API = &api
	}
	return q
}
