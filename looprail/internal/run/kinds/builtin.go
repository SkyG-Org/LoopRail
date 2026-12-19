package kinds

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// builtinRuntimes holds the runner of each runtime looprail provides
// itself, by name, which package spec registers too. Each compiles the
// step's script, named name, into what one attempt runs over the rendered
// input.
var builtinRuntimes = map[string]func(sc Script, s *spec.Step, name string, input []byte) (builtinScript, error){
	spec.RuntimeStarlark: Script.starlarkScript,
	spec.RuntimeJQ:       Script.jqScript,
}

// builtinScript is a builtin runtime's part of one attempt of a script
// step, which runs inside looprail with no process. builtinAttempt does the
// rest, which every builtin runtime shares.
type builtinScript struct {
	// what names the script in a failure, as "the jq filter".
	what string
	// line is the call the step's log records.
	line string
	// gave says how the script gives its result, as "gave" or "returned".
	gave string
	// run runs the script once and gives its result as JSON. What the
	// script prints it writes to printed.
	run func(ctx context.Context, printed io.Writer) ([]byte, error)
	// failure says why run failed, and the text of the result record, for
	// an error that is neither a timeout nor a stop.
	failure func(err error) (string, string)
}

// builtinRun runs a script step on a builtin runtime, inside looprail and
// with no process: compile makes the step's script into b, and each attempt
// runs b over the rendered input, under the step's timeout and the run's
// cancellation. Any way an attempt fails is retried, as an external
// runtime's is, even a failure the same input repeats, such as a script
// error or a result that fails the outputs. That is on purpose: LRP-0047
// says retries work on a script step as on a shell step, whatever its
// runtime, so a builtin runtime's retries stay uniform with the rest
// (#1741, finding 6).
func (sc Script) builtinRun(ctx context.Context, t *engine.Task, input []byte, log *os.File, compile func(Script, *spec.Step, string, []byte) (builtinScript, error)) engine.Result {
	name := ScriptFile
	if t.Step.ScriptFile != "" {
		name = t.Step.ScriptFile
	}
	b, err := compile(sc, t.Step, name, input)
	if err != nil {
		return engine.Result{Err: err}
	}
	r := &scriptRun{t: t, log: log}
	return attempts(ctx, t, sc.timeLimit(), func(ctx context.Context, a attempt) (engine.Result, bool) {
		return r.builtinAttempt(ctx, a, b)
	})
}

// builtinAttempt runs b once: it logs the attempt and shows its line as
// the step's command, as an external runtime's attempt does, runs the
// script, checks its result against the step's outputs, records the result,
// "ok" when it passes, and, when the attempt fails, says why.
func (r *scriptRun) builtinAttempt(ctx context.Context, a attempt, b builtinScript) (engine.Result, bool) {
	t := r.t
	if a.of > 1 {
		fmt.Fprintf(r.log, "looprail: attempt %d of %d\n", a.n, a.of)
	}
	call := logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: b.line, Data: logs.ShellCallData{Attempt: a.logged()}}
	block := t.Log.Start(call)
	t.Hear(call)
	if t.Changed != nil {
		t.Changed(engine.Change{Commands: []string{b.line}})
	}
	fmt.Fprintf(r.log, "$ %s\n", b.line)
	start, err := r.log.Seek(0, io.SeekEnd)
	if err != nil {
		return engine.Result{Err: err}, false
	}
	end := &tail{}
	out, err := b.run(ctx, io.MultiWriter(r.log, t.Output, end))
	failure, text := "", "ok"
	var outputs map[string]any
	switch {
	case err == nil:
		var value any
		if value, err = scriptResult(out); err == nil {
			outputs, err = scriptOutputs(t.Step, value, b.gave)
		}
		if err != nil {
			failure, text = err.Error(), "failed"
		}
	case timedOut(ctx):
		failure = "timed out after " + a.timeout
		text = failure
	case ctx.Err() != nil:
		failure, text = fmt.Sprintf("was stopped: %v", ctx.Err()), "killed"
	default:
		failure, text = b.failure(err)
	}
	exit := 0
	if failure != "" {
		exit = -1
	}
	t.Log.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindResult, Block: block, Text: text, Data: logs.ShellResultData{Exit: exit, Attempt: a.logged()}})
	if failure == "" {
		return engine.Result{Outputs: outputs}, false
	}
	msg := b.what + " " + failure
	fmt.Fprintf(r.log, "looprail: %s\n", msg)
	r.keepOutput(start, a)
	return engine.Result{Err: &engine.CommandError{Msg: msg, Output: end.String(), Log: t.Log.Dir()}}, true
}
