package oprun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// ReflectNote is what a reflection's caller says after it.
const ReflectNote = "A change it proposes to the looprail or its briefs takes a new run: a resume is refused once the file changed."

// askPoll is how often askRunner rereads the operator folder while it
// waits.
const askPoll = 50 * time.Millisecond

// AskRun puts question to the operator of the run in dir, and returns its
// answer and the operator/answers/<n>.md it is in. While a runner runs the
// run, the question goes to it, from the run's replies, and its operator
// answers in its own session. A run an older looprail runs in its front
// end's process takes no question from here. Otherwise, or when the run
// ends first, the operator is opened on the folder here. self is the command that
// starts looprail, for the tool server; nil is this binary.
func AskRun(ctx context.Context, dir, question string, self []string) (answer, path string, err error) {
	st, f, err := runFile(dir)
	if err != nil {
		return "", "", err
	}
	switch {
	case rundir.RunnerRuns(dir):
		answer, path, ended, err := AskLive(ctx, dir, question, awaitSender(dir, replyMode(self)))
		if err != nil || !ended {
			return answer, path, err
		}
	case owned(dir):
		return "", "", rundir.StartedHere(dir, "asked")
	}
	o, err := Open(Config{Dir: dir, File: f, Self: self, Cwd: st.Project})
	if err != nil {
		return "", "", err
	}
	if _, path, err = o.Ask(ctx, question); err != nil {
		return "", "", err
	}
	return written(path)
}

// Sender appends line, a reply that carries an id, to the replies of the
// run a runner runs, and hands outcome each event of the run until outcome
// says one is the reply's outcome, as attach.Await does: it gives what
// outcome gave, and attach.ErrGone when the runner went first.
type Sender func(ctx context.Context, line []byte, outcome func(events.Line) (bool, error)) error

// awaitSender sends a reply to the run in dir with attach.Await, naming
// mode.
func awaitSender(dir, mode string) Sender {
	return func(ctx context.Context, line []byte, outcome func(events.Line) (bool, error)) error {
		return attach.Await(ctx, dir, mode, line, outcome)
	}
}

// AskLive puts question to the operator of the run in dir, which a runner
// runs, as the operator reply send appends, and waits for the turn it made
// to end. It returns the answer and the file the runner wrote it to. ended
// says the runner, or its run, ended before the turn did, so the operator
// is to be opened on the folder instead.
func AskLive(ctx context.Context, dir, question string, send Sender) (answer, path string, ended bool, err error) {
	r := events.OperatorReply{Operator: events.OperatorAsk, Question: question}
	return askRunner(ctx, dir, send, r, func(msg string) error {
		return fmt.Errorf("the operator gave no answer: %s", msg)
	})
}

func owned(dir string) bool {
	_, err := rundir.Owner(dir)
	return err == nil
}

// replyMode is the mode the replies of AskRun and ReflectRun name: the
// tool server's when self is set, the command line's otherwise.
func replyMode(self []string) string {
	if self != nil {
		return "mcp"
	}
	return "cli"
}

// askRunner appends r, an ask or a reflect, to the replies of the run a
// runner runs in dir with send, and waits for the turn it made to end: for the
// operator_turn that names r, or for the turn's turn.json in the operator
// folder, which a runner that sends no operator_turn writes too. It returns
// the answer or the reflection and the file the runner wrote it to. ended
// says the runner, or its run, ended before the turn did. refused is the
// error of a reply the run refused, or of a turn that gave nothing.
func askRunner(ctx context.Context, dir string, send Sender, r events.OperatorReply, refused func(msg string) error) (text, path string, ended bool, err error) {
	folder, err := operator.Open(dir)
	if err != nil {
		return "", "", false, err
	}
	before, known := answerFiles(folder), turnNumbers(folder)
	r.ID = attach.NewID()
	line, err := json.Marshal(r)
	if err != nil {
		return "", "", false, err
	}
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	found := make(chan operator.TurnRecord, 1)
	go func() {
		if rec, ok := watchTurns(waitCtx, folder, known, r); ok {
			found <- rec
			cancel()
		}
	}()
	var turnDir string
	err = send(waitCtx, line, func(l events.Line) (bool, error) {
		switch e := l.Value.(type) {
		case *events.OperatorTurn:
			if e.Turn.Reply != r.ID {
				return false, nil
			}
			turnDir = e.Turn.Dir
			return true, nil
		case *events.Error:
			if e.Reply != r.ID {
				return false, nil
			}
			return true, refused(e.Message)
		}
		return false, nil
	})
	var rec operator.TurnRecord
	select {
	case rec = <-found:
	default:
		switch {
		case errors.Is(err, attach.ErrGone):
			return "", "", true, nil
		case err != nil && ctx.Err() == nil && !owned(dir):
			return "", "", true, nil
		case err != nil:
			return "", "", false, err
		}
		if rec, err = readTurn(filepath.Join(dir, filepath.FromSlash(turnDir))); err != nil {
			return "", "", false, err
		}
	}
	switch rec.Outcome {
	case operator.OutcomeDone:
	case operator.OutcomeCancelled:
		return "", "", true, nil
	case operator.OutcomeStopped:
		return "", "", false, refused("a person stopped its turn")
	default:
		msg := rec.Error
		if msg == "" {
			msg = "its turn ended " + rec.Outcome
		}
		return "", "", false, refused(msg)
	}
	if strings.TrimSpace(rec.Result) == "" {
		if r.Operator == events.OperatorAsk {
			return "", "", false, errors.New("the operator gave no answer")
		}
		return "", "", false, errors.New("the operator wrote no reflection")
	}
	text, path = resultFile(ctx, folder, r.Operator, rec.Result, before)
	if path == "" {
		return rec.Result, filepath.Join(folder.TurnDir(rec.N), "turn.json"), false, nil
	}
	return text, path, false, nil
}

// turnNumbers are the numbers of the turns the operator folder holds.
func turnNumbers(folder *operator.Folder) map[int]bool {
	turns, _ := folder.Turns()
	known := map[int]bool{}
	for _, t := range turns {
		known[t.N] = true
	}
	return known
}

// watchTurns waits for a turn the operator folder did not hold among
// known, made for r, to end, until ctx ends.
func watchTurns(ctx context.Context, folder *operator.Folder, known map[int]bool, r events.OperatorReply) (operator.TurnRecord, bool) {
	kind, ask := operator.TurnAnswer, strings.TrimSpace(r.Question)
	if r.Operator == events.OperatorReflect {
		kind, ask = operator.TurnReflection, ""
	}
	tick := time.NewTicker(askPoll)
	defer tick.Stop()
	for {
		turns, _ := folder.Turns()
		for _, t := range turns {
			if !known[t.N] && t.Kind == kind && strings.TrimSpace(t.Ask) == ask && t.Ended != nil {
				return t, true
			}
		}
		select {
		case <-ctx.Done():
			return operator.TurnRecord{}, false
		case <-tick.C:
		}
	}
}

// readTurn reads the turn.json of the turn folder dir.
func readTurn(dir string) (operator.TurnRecord, error) {
	var rec operator.TurnRecord
	b, err := os.ReadFile(filepath.Join(dir, "turn.json"))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return rec, fmt.Errorf("the operator's turn in %s: %w", dir, err)
	}
	return rec, nil
}

// resultWait is how long askRunner waits for the file the runner writes a
// turn's result to, just after the turn's event.
const resultWait = 5 * time.Second

// resultFile waits for the file the runner writes result to once the turn
// ended: a new answers/<n>.md for an ask, reflection.md for a reflect. It
// returns the file's text and path, and no path when none came in
// resultWait.
func resultFile(ctx context.Context, folder *operator.Folder, kind, result string, before []string) (string, string) {
	ctx, cancel := context.WithTimeout(ctx, resultWait)
	defer cancel()
	tick := time.NewTicker(askPoll)
	defer tick.Stop()
	holds := func(path string) (string, bool) {
		b, err := os.ReadFile(path)
		return string(b), err == nil && strings.TrimSpace(string(b)) == strings.TrimSpace(result)
	}
	for {
		if kind == events.OperatorReflect {
			if text, ok := holds(folder.ReflectionPath()); ok {
				return text, folder.ReflectionPath()
			}
		} else {
			for _, path := range answerFiles(folder) {
				if text, ok := holds(path); ok && !slices.Contains(before, path) {
					return text, path
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", ""
		case <-tick.C:
		}
	}
}

// answerFiles are the operator's answers/<n>.md.
func answerFiles(folder *operator.Folder) []string {
	paths, _ := filepath.Glob(filepath.Join(filepath.Dir(folder.AnswerPath(1)), "*.md"))
	return paths
}

// written is the text of the file the operator wrote at path, which is what
// every caller shows.
func written(path string) (string, string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	return string(b), path, nil
}

// ReflectRun has the operator of the run in dir, which ended, look back at
// it, and returns the reflection and the operator/reflection.md it is in.
// While a runner runs the run, the reflect goes to it, which refuses it
// until the run ended. A run in its front end's process refuses it here.
func ReflectRun(ctx context.Context, dir string, self []string) (reflection, path string, err error) {
	st, f, err := runFile(dir)
	if err != nil {
		return "", "", err
	}
	if rundir.RunnerRuns(dir) {
		r := events.OperatorReply{Operator: events.OperatorReflect}
		text, path, ended, err := askRunner(ctx, dir, awaitSender(dir, replyMode(self)), r, errors.New)
		if err != nil || !ended {
			return text, path, err
		}
	}
	if owned(dir) && st.Finished == nil {
		return "", "", errLive
	}
	o, err := Open(Config{Dir: dir, File: f, Self: self, Cwd: st.Project})
	if err != nil {
		return "", "", err
	}
	if _, path, err = o.Reflect(ctx); err != nil {
		return "", "", err
	}
	return written(path)
}

// runFile reads the record of the run in dir and loads its looprail, with
// the @<agent> sets the run started with, which must enable an operator. A
// set of an agent the looprail no longer defines is left out, so an edit
// that removed it does not keep the operator from opening.
func runFile(dir string) (rundir.State, *spec.File, error) {
	st, err := rundir.Read(dir)
	if err != nil {
		return st, nil, err
	}
	if st.File == "" {
		return st, nil, fmt.Errorf("the run in %s records no looprail file, so its operator cannot be opened", dir)
	}
	path := st.File
	if !filepath.IsAbs(path) {
		path = filepath.Join(st.Project, path)
	}
	f, err := spec.Load(path)
	if err != nil {
		return st, nil, fmt.Errorf("loading the run's looprail: %w", err)
	}
	if err := f.ApplySets(f.Defined(st.Sets)); err != nil {
		return st, nil, fmt.Errorf("applying the sets the run in %s started with: %w", dir, err)
	}
	if !f.OperatorEnabled() {
		return st, nil, fmt.Errorf("the looprail %s has no enabled operator: add an [operator] table to ask it or have it reflect", path)
	}
	return st, f, nil
}
