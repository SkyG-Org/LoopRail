package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// whereAnswer is the command an error event of looprail runs answer names.
const whereAnswer = "runs_answer"

// answerTimeout is how long looprail runs answer waits for the run to take an
// answer and record it.
const answerTimeout = 30 * time.Second

// answerPoll is how often looprail runs answer rereads the run folder while it
// waits.
const answerPoll = 50 * time.Millisecond

func init() {
	register(&node{
		name: "answer", parent: "runs", position: 30, usage: "<run folder | run id> (<action> [text] | --text <text> | --value <json>) [--file <path>]...",
		summary: "Answer a question a running run waits on", example: "looprail runs answer --id 1-1 a-028aac4ddb2f retry 'Run the tests first.'",
		details: []string{
			"Answers from another terminal a question a run waits on, with no MCP server, through the run folder, which the process running the run reads. Any front end may have started it, run --std included.",
			"The action is one of the question's choices, such as retry, skip, stop, feedback or fix. Text goes with it: a retry's or feedback's text, or the edited command or brief of a fix the operator proposed.",
			"--text alone gives a text answer. A typed question, a step's agent's or a human step's, takes an answer of its kind, as runs status shows it. Only an agent's takes decline, leaving it to the agent.",
			"An agent's text question takes --text, a confirm yes or no, a choice an option id, and a multi_choice or form --value with a JSON list of option ids or a JSON object of its fields.",
			"--value takes any kind's JSON value. An agent's question takes --text beside it as a note, and --file. A human step's typed one takes --value alone, with no decline; --text stop alone ends the run.",
			"With one open question --id may be left out. It waits until the run records the answer, and exits 1, changing nothing, when the run takes none, saying why; the question then still waits.",
		},
		arguments: []argument{
			{name: "run", required: true, complete: completeRunID, about: "A run folder, or the id of a run under --project."},
			{name: "action", complete: completeNone, about: "One of the question's choices, such as retry, skip, stop, feedback or fix; for a step's agent's question, yes or no for a confirm, an option id for a choice, or decline, which leaves the answer to the agent. Needed unless --text or --value gives the answer. Not with --value."},
			{name: "text", complete: completeNone, about: "The text that goes with the action: a retry's or feedback's text, or the edited command or brief of a fix. Not with --text."},
		},
		values: joinValues(projectValues, map[string]value{"id": {complete: completeNone}, "text": {complete: completeNone}, "value": {complete: completeNone}, "file": {complete: completeFile}}),
		exits: []exitCode{
			{0, "The run took the answer and recorded it."},
			{1, "Nothing was answered: no process runs the run, nothing waits, the id is not open, or more than one question waits and --id was left out. Or the question does not offer the action, --value is null or not JSON, or the run refused the answer, such as a value of the wrong kind; it still waits."},
			{2, "The invocation was wrong, or the run folder could not be found or read."},
		},
		aliases: []alias{{path: "answer", until: "2027-06-04"}},
		flags:   func(fs *flag.FlagSet) { answerFlags(fs) },
		run:     func(c *call) int { return answerCmd(c.ctx, c.env, c.args, c.stdout, c.stderr) },
	})
}

// answerOptions are the flags of answer.
type answerOptions struct {
	project, id, text, value string
	files                    []string
}

// answerFlags registers the flags of answer on fs.
func answerFlags(fs *flag.FlagSet) *answerOptions {
	o := &answerOptions{}
	fs.StringVar(&o.project, "project", ".", "`path` the project, whose runs folder (.tmp/agents/looprail/runs, or LOOPRAIL_RUN_DIR) holds the runs")
	fs.StringVar(&o.id, "id", "", "`question` the id of the open question to answer, as looprail runs status prints it; needed only when more than one waits")
	fs.StringVar(&o.text, "text", "", "`text` the answer's text: alone, a text answer; with an action, the note, feedback or edited fix that goes with it; with --value, a note beside it")
	fs.StringVar(&o.value, "value", "", "`json` the answer to a step's agent's question, or a human step's typed one, as a JSON value of its kind: a string for text, true or false for confirm, an option id for choice, a list of option ids for multi_choice, an object of the fields for form")
	fs.Func("file", "`path` a file to give a step's agent's question with the answer, copied into the run folder (repeatable)", func(s string) error {
		o.files = append(o.files, s)
		return nil
	})
	return o
}

// answerRequest answers the open question ID with an action, text or both,
// or, for an agent's question, with a value, as Value holds it once HasValue
// says it was given, and Files, the paths of files to give the agent.
type answerRequest struct {
	ID, Action, Text string
	Value            any
	HasValue         bool
	Files            []string
}

// errNotAnswered is an answer the run did not take: its message is printed
// already, and the command exits 1.
var errNotAnswered = errors.New("not answered")

func answerCmd(ctx context.Context, env environ, args []string, stdout, stderr io.Writer) int {
	errs := ui.New(stderr, env.get)
	fs := newFlags("runs answer", stderr)
	o := answerFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	textSet, valueSet := false, false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "text":
			textSet = true
		case "value":
			valueSet = true
		}
	})
	var action string
	switch {
	case len(pos) == 2:
		action = pos[1]
	case len(pos) == 3 && !textSet:
		action, o.text = pos[1], pos[2]
		textSet = true
	}
	if len(pos) < 1 || len(pos) > 3 || len(pos) == 3 && action == "" || action == "" && !textSet && !valueSet || valueSet && action != "" {
		recordError(telemetry.ClassInvalidInvocation, whereAnswer)
		return usageTo(errs, "runs answer")
	}
	a := answerRequest{ID: o.id, Action: action, Text: o.text, HasValue: valueSet, Files: o.files}
	if valueSet {
		if err := json.Unmarshal([]byte(o.value), &a.Value); err != nil {
			errs.Error("--value is not JSON: " + err.Error())
			return 1
		}
	}
	dir, err := rundir.Find(o.project, pos[0])
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereAnswer)
		errs.Error(err.Error())
		return 2
	}
	q, err := pickQuestionOn(dir, &a, errs)
	if errors.Is(err, errNotAnswered) {
		return 1
	}
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereAnswer)
		errs.Error(err.Error())
		return 2
	}
	if err := sendAnswer(ctx, dir, q, a); err != nil {
		errs.Error(err.Error())
		return 1
	}
	fmt.Fprintf(stdout, "answered question %s of %s with %s\n", q.ID, questionOf(q), answerText(a))
	return 0
}

// pickQuestion checks a against the run in dir before anything is sent: a
// runner runs it, the question a names is open, or, with no id, only one
// is, and the action is one it offers. It sets a's id to the
// question it answers, and an action a question with no choices cannot take
// becomes its text. Each refusal is printed, and is errNotAnswered.
func pickQuestion(dir string, a *answerRequest, stderr io.Writer) (rundir.Question, error) {
	return pickQuestionOn(dir, a, ui.New(stderr, processEnviron().get))
}

// pickQuestionOn is pickQuestion printing each refusal on errs.
func pickQuestionOn(dir string, a *answerRequest, errs *ui.Out) (rundir.Question, error) {
	refuse := func(format string, args ...any) (rundir.Question, error) {
		errs.Error(fmt.Sprintf(format, args...))
		return rundir.Question{}, errNotAnswered
	}
	st, err := rundir.Read(dir)
	if err != nil {
		return rundir.Question{}, err
	}
	open, err := waitingOn(dir, st)
	if err != nil {
		return rundir.Question{}, err
	}
	// A wait step waiting on its condition is no question: no answer ends
	// it (LRP-0041).
	if i := slices.IndexFunc(open, func(q rundir.Question) bool { return q.Waits() && q.ID == a.ID }); i >= 0 {
		return refuse("%s is step %s waiting for: %s; a wait takes no answer, and ends once its condition holds", a.ID, open[i].Step, open[i].Description)
	}
	open = slices.DeleteFunc(open, rundir.Question.Waits)
	if _, err := rundir.Owner(dir); err != nil || st.Exit != nil && len(open) == 0 {
		return refuse("the run in %s is not running: no looprail process holds it, so nothing can take an answer", dir)
	}
	if !rundir.RunnerRuns(dir) {
		return refuse("%v", rundir.StartedHere(dir, "answered"))
	}
	if len(open) == 0 {
		return refuse("nothing in the run in %s waits for an answer", dir)
	}
	var q rundir.Question
	switch i := slices.IndexFunc(open, func(q rundir.Question) bool { return q.ID == a.ID }); {
	case a.ID != "" && i < 0:
		return refuse("question %s is not open in the run in %s. Open: %s", a.ID, dir, openList(open))
	case a.ID != "":
		q = open[i]
	case len(open) > 1:
		return refuse("%d questions wait in the run in %s: name one with --id\n%s", len(open), dir, openList(open))
	default:
		q = open[0]
	}
	a.ID = q.ID
	if why := checkAnswer(q, a); why != "" {
		return refuse("%s", why)
	}
	return q, nil
}

// checkAnswer says what is wrong with a as the answer to q, empty when
// nothing is, and turns an action a question with no choices cannot take
// into its text. A typed question, an agent's or a human step's with
// input, takes a value. An agent's question takes decline whatever its
// choices, and files, and a note beside its answer; a human step's takes
// its answer alone. A value of null is no answer.
func checkAnswer(q rundir.Question, a *answerRequest) string {
	if a.HasValue && a.Value == nil {
		return "--value null gives no answer; give a value, --text or an action"
	}
	typed, isTyped := q.Typed()
	isAgent := isTyped && typed.Agent
	if !isTyped && (a.HasValue || len(a.Files) > 0) {
		return fmt.Sprintf("question %s is not a step's agent's question or a human step's typed one, and takes no --value or --file: answer it with an action or --text", q.ID)
	}
	what := "question " + q.ID
	if isTyped {
		what = typed.Kind + " question " + q.ID
	}
	if isTyped && !isAgent {
		switch {
		case len(a.Files) > 0:
			return fmt.Sprintf("%s is a human step's and takes no --file: answer it with %s", what, kindAnswer(typed.Kind))
		case a.Text != "" && (a.HasValue || a.Action != ""):
			return fmt.Sprintf("%s is a human step's and takes its answer alone, with no --text beside it", what)
		}
	}
	switch {
	case a.Action == "", isAgent && a.Action == engine.ActionDecline:
	case len(q.Choices) == 0 && a.Text == "":
		a.Action, a.Text = "", a.Action
	case len(q.Choices) == 0 && isAgent:
		return fmt.Sprintf("%s offers no action but decline: answer it with %s", what, kindAnswer(typed.Kind))
	case len(q.Choices) == 0 && isTyped:
		return fmt.Sprintf("%s offers no action: answer it with %s", what, kindAnswer(typed.Kind))
	case len(q.Choices) == 0:
		return fmt.Sprintf("%s offers no action: answer it with --text alone", what)
	case !slices.Contains(q.Choices, a.Action) && isAgent:
		return fmt.Sprintf("%s does not offer %q: choose one of %s, or decline", what, a.Action, strings.Join(q.Choices, ", "))
	case !slices.Contains(q.Choices, a.Action):
		return fmt.Sprintf("%s does not offer %q: choose one of %s", what, a.Action, strings.Join(q.Choices, ", "))
	}
	return ""
}

// kindAnswer says how a typed question of kind is answered.
func kindAnswer(kind string) string {
	switch kind {
	case engine.QuestionMultiChoice:
		return `--value and a JSON list of option ids, such as '["a", "b"]'`
	case engine.QuestionForm:
		return "--value and a JSON object of its fields"
	}
	return "--text"
}

// questionOf names who asks q: its step, or the run's operator for a
// question about no step.
func questionOf(q rundir.Question) string {
	if q.Step == "" {
		return "the run's operator"
	}
	return "step " + q.Step
}

// openList lists the open questions, one per line.
func openList(open []rundir.Question) string {
	var b strings.Builder
	for _, q := range open {
		fmt.Fprintf(&b, "\n  %s  %s", q.ID, questionOf(q))
		if typed, ok := q.Typed(); ok && typed.Agent {
			fmt.Fprintf(&b, "  the agent's %s question", typed.Kind)
		} else if ok {
			fmt.Fprintf(&b, "  a %s question", typed.Kind)
		}
		if len(q.Choices) > 0 {
			fmt.Fprintf(&b, "  choices: %s", strings.Join(q.Choices, ", "))
		}
	}
	return strings.TrimPrefix(b.String(), "\n")
}

// sendAnswer appends a, the answer to q, to the replies of the run a
// runner runs in dir, as the answer reply to the question the events name
// for q, and waits for the closed event or the error that names the reply,
// then for the run's record to show the question answered.
func sendAnswer(ctx context.Context, dir string, q rundir.Question, a answerRequest) error {
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	notTaken := fmt.Errorf("the run has not taken the answer in %s; it may still take it", answerTimeout)
	asked, err := stdQuestion(ctx, dir, q)
	if errors.Is(err, context.DeadlineExceeded) {
		return notTaken
	}
	if err != nil {
		return err
	}
	files, err := storeAnswerFiles(dir, asked, a.Files)
	if err != nil {
		return err
	}
	id := attach.NewID()
	line, err := json.Marshal(answerReply(id, asked, a, files))
	if err != nil {
		return err
	}
	err = attach.Await(ctx, dir, replyMode, line, func(l events.Line) (bool, error) {
		switch e := l.Value.(type) {
		case *events.Closed:
			return e.Reply == id, nil
		case *events.Error:
			if e.Reply != id {
				return false, nil
			}
			if e.Error == events.NotWaiting {
				return true, fmt.Errorf("the run refused the answer: question %s is not open", q.ID)
			}
			return true, fmt.Errorf("the run refused the answer: %s", e.Message)
		}
		return false, nil
	})
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return notTaken
	case errors.Is(err, attach.ErrGone):
	case err != nil:
		removeAll(files)
		if _, gone := rundir.Owner(dir); gone != nil {
			return fmt.Errorf("the run in %s ended before it recorded the answer", dir)
		}
		return err
	}
	return awaitRecorded(ctx, dir, q.ID)
}

// answerReply is the answer reply, named id, that answers the question the
// run's events name asked with a, and the files stored for it.
func answerReply(id, asked string, a answerRequest, files []string) map[string]any {
	reply := map[string]any{"id": id, "answer": asked}
	if a.Action != "" {
		reply["action"] = a.Action
	}
	if a.HasValue {
		reply["values"] = a.Value
	}
	if a.Text != "" || a.Action == "" && !a.HasValue {
		reply["text"] = a.Text
	}
	if len(files) > 0 {
		reply["files"] = files
	}
	return reply
}

// storeAnswerFiles copies the files an answer gives question id into the
// run folder dir, where the agent reads them, and returns their paths.
func storeAnswerFiles(dir, id string, paths []string) ([]string, error) {
	var stored []string
	for _, path := range paths {
		got, err := storeAnswerFile(dir, id, path)
		if err != nil {
			removeAll(stored)
			return nil, err
		}
		stored = append(stored, got)
	}
	return stored, nil
}

func storeAnswerFile(dir, id, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("--file: %w", err)
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("--file %s is not a regular file", path)
	}
	return askhuman.StoreUpload(dir, id, filepath.Base(path), f)
}

func removeAll(paths []string) {
	for _, p := range paths {
		os.Remove(p)
	}
}

// replyMode is the mode the replies of looprail runs answer name.
const replyMode = "cli"

// stdQuestion is the id the events of the run in dir give q, the open
// question of the run's record: the latest waiting question of q's step and
// item. The record holds a question just before the events do, so it waits
// for it until ctx ends.
func stdQuestion(ctx context.Context, dir string, q rundir.Question) (string, error) {
	tick := time.NewTicker(answerPoll)
	defer tick.Stop()
	for {
		waiting, err := attach.Waiting(ctx, dir)
		if err != nil {
			return "", err
		}
		slices.Reverse(waiting)
		i := slices.IndexFunc(waiting, func(w events.Question) bool {
			return w.Step == q.Step && (w.Item == nil) == (q.Item == nil) && (w.Item == nil || *w.Item == *q.Item)
		})
		if i >= 0 {
			return waiting[i].ID, nil
		}
		if act, err := rundir.ReadNestedActivity(dir); err != nil {
			return "", err
		} else if !slices.ContainsFunc(act.Open, func(o rundir.Question) bool { return o.ID == q.ID }) {
			return "", fmt.Errorf("the run refused the answer: question %s is not open", q.ID)
		}
		if !rundir.Running(dir) {
			return "", fmt.Errorf("the run in %s ended before it recorded the answer", dir)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
		}
	}
}

// awaitRecorded waits until the record of the run in dir no longer holds
// the question id open, once the run took its answer.
func awaitRecorded(ctx context.Context, dir, id string) error {
	tick := time.NewTicker(answerPoll)
	defer tick.Stop()
	recorded := func() (bool, error) {
		act, err := rundir.ReadNestedActivity(dir)
		return err == nil && !slices.ContainsFunc(act.Open, func(q rundir.Question) bool { return q.ID == id }), err
	}
	for {
		if done, err := recorded(); err != nil || done {
			return err
		}
		if !rundir.Running(dir) {
			if done, err := recorded(); err != nil || done {
				return err
			}
			return fmt.Errorf("the run in %s ended before it recorded the answer", dir)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the run took the answer but has not recorded it in %s", answerTimeout)
		case <-tick.C:
		}
	}
}

// answerText is how the command's last line names the answer.
func answerText(a answerRequest) string {
	var s string
	switch {
	case a.HasValue && a.Text != "":
		s = fmt.Sprintf("the value %s and the text %q", rundir.JSONText(a.Value), a.Text)
	case a.HasValue:
		s = "the value " + rundir.JSONText(a.Value)
	case a.Action == "":
		s = fmt.Sprintf("the text %q", a.Text)
	case a.Text == "":
		s = a.Action
	default:
		s = fmt.Sprintf("%s and the text %q", a.Action, a.Text)
	}
	if n := len(a.Files); n == 1 {
		s += " and 1 file"
	} else if n > 1 {
		s += fmt.Sprintf(" and %d files", n)
	}
	return s
}
