package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// whereAnswer is the command an error event of looprail answer names.
const whereAnswer = "answer"

// answerTimeout is how long looprail answer waits for the run to take an
// answer and record it.
const answerTimeout = 30 * time.Second

// answerPoll is how often looprail answer rereads the run folder while it
// waits.
const answerPoll = 50 * time.Millisecond

const answerUsage = "looprail: usage: looprail answer [--project path] [--id question] <run folder | run id> <action> [text] | --text text"

// answerRequest answers the open question ID with an action, text or both.
type answerRequest struct {
	ID, Action, Text string
}

// errNotAnswered is an answer the run did not take: its message is printed
// already, and the command exits 1.
var errNotAnswered = errors.New("not answered")

func answerCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("answer", stderr)
	project := fs.String("project", ".", "`path` the project, whose .looprail/runs holds the runs a run id names")
	id := fs.String("id", "", "`question` the id of the open question to answer, as looprail status prints it; needed only when more than one waits")
	text := fs.String("text", "", "`text` the answer's text: alone, a text answer; with an action, the note, feedback or edited fix that goes with it")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	textSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "text" {
			textSet = true
		}
	})
	var action string
	switch {
	case len(pos) == 2:
		action = pos[1]
	case len(pos) == 3 && !textSet:
		action, *text = pos[1], pos[2]
		textSet = true
	}
	if len(pos) < 1 || len(pos) > 3 || len(pos) == 3 && action == "" || action == "" && !textSet {
		recordError(telemetry.ClassInvalidInvocation, whereAnswer)
		fmt.Fprintln(stderr, answerUsage)
		return 2
	}
	dir, err := rundir.Find(*project, pos[0])
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereAnswer)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	a := answerRequest{ID: *id, Action: action, Text: *text}
	q, err := pickQuestion(dir, &a, stderr)
	if errors.Is(err, errNotAnswered) {
		return 1
	}
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereAnswer)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if err := sendAnswer(ctx, dir, q, a); err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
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
	refuse := func(format string, args ...any) (rundir.Question, error) {
		fmt.Fprintf(stderr, "looprail: "+format+"\n", args...)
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
	switch {
	case a.Action == "":
	case len(q.Choices) == 0 && a.Text == "":
		a.Action, a.Text = "", a.Action
	case len(q.Choices) == 0:
		return refuse("question %s offers no action: answer it with --text alone", q.ID)
	case !slices.Contains(q.Choices, a.Action):
		return refuse("question %s does not offer %q: choose one of %s", q.ID, a.Action, strings.Join(q.Choices, ", "))
	}
	return q, nil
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
	id := attach.NewID()
	reply := map[string]string{"id": id, "answer": asked}
	if a.Action != "" {
		reply["action"] = a.Action
	}
	if a.Text != "" || a.Action == "" {
		reply["text"] = a.Text
	}
	line, err := json.Marshal(reply)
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
		if _, gone := rundir.Owner(dir); gone != nil {
			return fmt.Errorf("the run in %s ended before it recorded the answer", dir)
		}
		return err
	}
	return awaitRecorded(ctx, dir, q.ID)
}

// replyMode is the mode the replies of looprail answer name.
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
	switch {
	case a.Action == "":
		return fmt.Sprintf("the text %q", a.Text)
	case a.Text == "":
		return a.Action
	}
	return fmt.Sprintf("%s and the text %q", a.Action, a.Text)
}
