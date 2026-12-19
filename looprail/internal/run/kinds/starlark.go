package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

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

// starlarkScript compiles a script step's script for the builtin runtime
// starlark: each attempt calls the script's main with the rendered input,
// under the budgets, and its return value is the result. What it prints
// goes to the step's output.log.
func (sc Script) starlarkScript(s *spec.Step, name string, input []byte) (builtinScript, error) {
	script, err := scripting.Compile(name, []byte(s.ScriptText))
	if err != nil {
		return builtinScript{}, fmt.Errorf("the starlark runtime rejects the script: %w", err)
	}
	steps := sc.maxSteps
	if steps == 0 {
		steps = StarlarkMaxSteps
	}
	return builtinScript{
		what: "the starlark script",
		line: spec.RuntimeStarlark + " " + script.Name(),
		gave: "returned",
		run: func(ctx context.Context, printed io.Writer) ([]byte, error) {
			res, err := script.RunJSON(ctx, json.RawMessage(input),
				scripting.WithTimeout(0), // the step's timeout and the run's context stop it
				scripting.WithMaxSteps(steps),
				scripting.WithMaxPrintBytes(StarlarkMaxPrintBytes),
				scripting.WithMaxOutputBytes(StarlarkMaxOutputBytes),
				scripting.WithPrints(func(msg string) { fmt.Fprintln(printed, msg) }),
			)
			if err != nil {
				return nil, err
			}
			return res.JSON()
		},
		failure: func(err error) (string, string) { return starlarkFailure(err, steps) },
	}, nil
}

// starlarkFailure says why the script failed, and the text of its result
// record.
func starlarkFailure(err error, steps uint64) (string, string) {
	var se *scripting.Error
	switch {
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
