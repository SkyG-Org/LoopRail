package oprun

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/redact"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// commandTimeout is the longest a command a person agreed to run runs.
const commandTimeout = 10 * time.Minute

// commandOutputBytes is the most of a command's output kept.
const commandOutputBytes = 1 << 20

// askCommand puts command n, which a tool call of a turn on step and item
// asked a person to run, to a person in a goroutine of its own: neither
// the turn nor the run waits for the answer. The operator of a run that
// ended has no one to ask.
func (o *Operator) askCommand(step string, item *int, n int) {
	if o.ctx == nil {
		o.command(step, item, n)
		return
	}
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		o.command(step, item, n)
	}()
}

// command asks a person to run command n, runs it when they agree, and
// records what came of it in its file, as operator events and for the
// operator's next turn.
func (o *Operator) command(step string, item *int, n int) {
	c, err := o.folder.ReadCommand(n)
	if err != nil {
		o.emit(engine.OperatorEvent{Kind: engine.OperatorCommand, Step: step, Item: item, Text: o.hide(err.Error())})
		return
	}
	o.emit(engine.OperatorEvent{Kind: engine.OperatorCommand, Step: step, Item: item,
		Text: o.hide(fmt.Sprintf("asked a person to run command %d: %s", n, oneLine(c.Command, commandLine)))})
	c = o.answerCommand(c)
	if err := o.folder.UpdateCommand(c); err != nil {
		o.emit(engine.OperatorEvent{Kind: engine.OperatorCommand, Step: step, Item: item, Text: o.hide(err.Error())})
	}
	o.emit(engine.OperatorEvent{Kind: engine.OperatorCommand, Step: step, Item: item, Text: o.hide(fmt.Sprintf("command %d: %s", n, c.Outcome()))})
	o.noteResult(c)
}

// answerCommand asks a person about c, and runs it, or the command they
// edited, on run or run_edited. Nothing runs otherwise. The question
// closes when the run ends.
func (o *Operator) answerCommand(c operator.Command) operator.Command {
	switch {
	case o.cfg.Ask == nil || o.asks == nil:
		return closedCommand(c, "no one can be asked in this run")
	case o.asks.Err() != nil:
		return closedCommand(c, "the run had ended")
	}
	a, err := o.cfg.Ask.Ask(o.asks, engine.Question{About: engine.AboutOperatorCommand, Ask: commandQuestion(c),
		Choices: []string{engine.CommandRun, engine.CommandRunEdited, engine.CommandDecline},
		Command: &engine.CommandAsk{Run: c.Command, Cwd: c.Cwd, Why: c.Why}, Check: checkCommandAnswer, Hide: o.hide})
	switch {
	case err != nil && o.asks.Err() != nil:
		return closedCommand(c, "the run ended before a person answered")
	case err != nil:
		return closedCommand(c, "its question closed with no answer")
	case a.Action == engine.CommandDecline:
		c.State, c.Ended = operator.CommandDeclined, now()
		return c
	case a.Action == engine.CommandRunEdited:
		c.Ran, c.Edited = strings.TrimSpace(a.Text), true
	default:
		c.Ran = c.Command
	}
	c.State = operator.CommandRunning
	o.folder.UpdateCommand(c)
	return o.runCommand(c)
}

// checkCommandAnswer refuses an answer to a command's question that is not
// one of its choices, and run_edited with no command.
func checkCommandAnswer(a engine.Answer) error {
	switch a.Action {
	case engine.CommandRun, engine.CommandDecline:
		return nil
	case engine.CommandRunEdited:
		if strings.TrimSpace(a.Text) == "" {
			return &engine.BadAnswer{Field: "text", Msg: "run_edited runs the answer's text: give the command to run"}
		}
		return nil
	}
	return &engine.BadAnswer{Field: "action", Msg: "answer run, run_edited with the command to run as its text, or decline"}
}

// runCommand runs c.Ran as a shell step runs a command, in c.Cwd with the
// run's environment, within commandTimeout, and writes its output, the
// run's secrets and what looks like a secret hidden, to its log. The
// operator stopping kills it.
func (o *Operator) runCommand(c operator.Command) operator.Command {
	ctx, cancel := context.WithTimeout(o.ctx, commandTimeout)
	defer cancel()
	out := &capped{most: commandOutputBytes}
	code, err := kinds.RunLine(ctx, c.Ran, c.Cwd, kinds.RunEnv(o.dir), out)
	c.State, c.Ended, c.Bytes, c.Cut = operator.CommandRan, now(), out.total, out.total > int64(len(out.buf))
	if code >= 0 {
		c.Exit = &code
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) && o.ctx.Err() == nil:
		c.Error = "timed out after " + commandTimeout.String()
	case o.ctx.Err() != nil:
		c.Error = "killed: the operator stopped"
	case err != nil:
		c.Error = err.Error()
	}
	text := redact.Text(string(out.buf), o.hide)
	if c.Cut {
		text += fmt.Sprintf("\n(looprail kept the first %d of %d bytes of the output)\n", len(out.buf), out.total)
	}
	if err := o.folder.WriteCommandOutput(c.N, text); err != nil && c.Error == "" {
		c.Error = "writing its output: " + err.Error()
	}
	return c
}

func closedCommand(c operator.Command, why string) operator.Command {
	c.State, c.Closed, c.Ended = operator.CommandClosed, why, now()
	return c
}

func now() *time.Time {
	t := time.Now().UTC()
	return &t
}

// capped keeps the first most bytes written to it, and counts them all.
type capped struct {
	most  int
	buf   []byte
	total int64
}

func (w *capped) Write(p []byte) (int, error) {
	w.total += int64(len(p))
	if room := w.most - len(w.buf); room > 0 {
		w.buf = append(w.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// commandQuestion is the question that asks a person to run c: the command
// in full, where it runs, why the operator asks, and what each answer does.
func commandQuestion(c operator.Command) string {
	fence := "```"
	for strings.Contains(c.Command, fence) {
		fence += "`"
	}
	return fmt.Sprintf("The operator asks you to run a command, which it cannot run itself, in %s:\n\n%ssh\n%s\n%s\n\nWhy: %s\n\n"+
		"run runs it as written, run_edited runs the command you give as the answer's text in its place, and decline runs nothing. "+
		"It runs with the run's environment, and its exit code and output go back to the operator.",
		c.Cwd, fence, strings.TrimRight(c.Command, "\n"), fence, c.Why)
}

// commandLine is the most of a command an event or a result line holds.
const commandLine = 200

// noteResult keeps a line on what came of c for the operator's next turn.
func (o *Operator) noteResult(c operator.Command) {
	line := fmt.Sprintf("- Command %d, `%s`, which you asked a person to run: %s.", c.N, oneLine(c.Command, commandLine), c.Outcome())
	if c.Edited {
		line += fmt.Sprintf(" They ran `%s` in its place.", oneLine(c.Ran, commandLine))
	}
	if c.State == operator.CommandRan {
		line += fmt.Sprintf(" Read its output with operator.command_result, n = %d.", c.N)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.results = append(o.results, o.hide(line))
}

// takeResults is the part of a turn's prompt on the commands that reached
// their end since the last turn took them, "" when none did.
func (o *Operator) takeResults() string {
	o.mu.Lock()
	lines := o.results
	o.results = nil
	o.mu.Unlock()
	if len(lines) == 0 {
		return ""
	}
	return "## Commands you asked a person to run\n\n" + strings.Join(lines, "\n") + "\n\n"
}
