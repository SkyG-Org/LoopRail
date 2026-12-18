package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/scripting"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The budgets of one attempt of a script step on the starlark runtime, which
// its docs page states: how many Starlark steps it may take, how many bytes
// it may print, and how many bytes its result may hold as JSON. The step
// budget is 1000 times the operator's scripting.DefaultMaxSteps, about 20
// seconds of the simplest loop, so a step's timeout stops a runaway script
// first, and the budget stops one with no timeout. A person chose this
// figure over the operator's (#1712), which stops any endless loop in about
// 20 ms, before any timeout could.
const (
	StarlarkMaxSteps       = 10_000_000_000
	StarlarkMaxPrintBytes  = scripting.DefaultMaxPrintBytes
	StarlarkMaxOutputBytes = scripting.DefaultMaxOutputBytes
)

// starlarkRun runs a script step on the builtin runtime starlark, inside
// looprail and with no process: each attempt calls the script's main with
// the rendered input, under the step's timeout, the run's cancellation and
// the budgets, and its return value is the result. What it prints goes to
// the step's output.log.
func (sc Script) starlarkRun(ctx context.Context, t *engine.Task, input []byte, log *os.File) engine.Result {
	s := t.Step
	name := ScriptFile
	if s.ScriptFile != "" {
		name = s.ScriptFile
	}
	script, err := scripting.Compile(name, []byte(s.ScriptText))
	if err != nil {
		return engine.Result{Err: fmt.Errorf("the starlark runtime rejects the script: %w", err)}
	}
	steps := sc.maxSteps
	if steps == 0 {
		steps = StarlarkMaxSteps
	}
	r := &scriptRun{t: t, log: log}
	within := sc.within
	if within == nil {
		within = withTimeLimit
	}
	return attempts(ctx, t, within, func(ctx context.Context, a attempt) (engine.Result, bool) {
		return r.starlarkAttempt(ctx, a, script, input, steps)
	})
}

// starlarkAttempt runs the script once. Any way it fails may pass next
// time, as an external runtime's may, so each is retried.
func (r *scriptRun) starlarkAttempt(ctx context.Context, a attempt, script *scripting.Script, input []byte, steps uint64) (engine.Result, bool) {
	t := r.t
	if a.of > 1 {
		fmt.Fprintf(r.log, "looprail: attempt %d of %d\n", a.n, a.of)
	}
	line := spec.RuntimeStarlark + " " + script.Name()
	call := logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: line, Data: logs.ShellCallData{Attempt: a.logged()}}
	block := t.Log.Start(call)
	t.Hear(call)
	start, err := r.log.Seek(0, io.SeekEnd)
	if err != nil {
		return engine.Result{Err: err}, false
	}
	end := &tail{}
	printed := io.MultiWriter(r.log, t.Output, end)
	res, err := script.RunJSON(ctx, json.RawMessage(input),
		scripting.WithTimeout(0), // the step's timeout and the run's context stop it
		scripting.WithMaxSteps(steps),
		scripting.WithMaxPrintBytes(StarlarkMaxPrintBytes),
		scripting.WithMaxOutputBytes(StarlarkMaxOutputBytes),
		scripting.WithPrints(func(msg string) { fmt.Fprintln(printed, msg) }),
	)
	var value any
	if err == nil {
		var out []byte
		if out, err = res.JSON(); err == nil {
			value, err = scriptResult(out)
		}
	}
	var outputs map[string]any
	if err == nil {
		outputs, err = scriptOutputs(t.Step, value, "returned")
	}
	failure, text := starlarkFailure(ctx, a, err, steps)
	exit := 0
	if failure != "" {
		exit = -1
	}
	t.Log.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindResult, Block: block, Text: text, Data: logs.ShellResultData{Exit: exit, Attempt: a.logged()}})
	if failure == "" {
		return engine.Result{Outputs: outputs}, false
	}
	fmt.Fprintf(r.log, "looprail: %s\n", failure)
	r.keepOutput(start, a)
	return engine.Result{Err: &engine.CommandError{Msg: "the starlark script " + failure, Output: end.String(), Log: t.Log.Dir()}}, true
}

// starlarkFailure says why an attempt failed, "" when it passed, and the
// text of its result record. A timeout and a stop are read from ctx, as
// the scripting package cannot tell the step's timeout from the run's.
func starlarkFailure(ctx context.Context, a attempt, err error, steps uint64) (string, string) {
	var se *scripting.Error
	switch {
	case err == nil:
		return "", "ok"
	case timedOut(ctx):
		text := "timed out after " + a.timeout
		return text, text
	case ctx.Err() != nil:
		return fmt.Sprintf("was stopped: %v", ctx.Err()), "killed"
	case !errors.As(err, &se):
		return err.Error(), "failed"
	case se.Kind == scripting.KindLimit && se.Limit == scripting.LimitSteps:
		return fmt.Sprintf("ran past its step budget of %d steps", steps), "over its step budget"
	case se.Kind == scripting.KindLimit && se.Limit == scripting.LimitPrints:
		return fmt.Sprintf("printed past its print budget of %d bytes", StarlarkMaxPrintBytes), "over its print budget"
	case se.Kind == scripting.KindLimit && se.Limit == scripting.LimitOutput:
		return fmt.Sprintf("returned a result over its budget of %d bytes as JSON", StarlarkMaxOutputBytes), "over its result budget"
	case se.Kind == scripting.KindData:
		msg := se.Msg
		if se.Path != "" {
			msg = se.Path + ": " + msg
		}
		return "returned a value that is not JSON-safe: " + msg, "failed"
	}
	return "failed: " + se.Error(), "failed"
}
