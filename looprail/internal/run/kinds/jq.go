package kinds

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/jq"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// jqScript compiles a script step's filter for the builtin runtime jq:
// each attempt runs the filter over the rendered input, and the one value
// it emits is the result.
func (Script) jqScript(s *spec.Step, name string, input []byte) (builtinScript, error) {
	filter, err := jq.Compile(s.ScriptText)
	if err != nil {
		return builtinScript{}, fmt.Errorf("the jq runtime rejects the filter: %w", err)
	}
	return builtinScript{
		what: "the jq filter",
		line: spec.RuntimeJQ + " " + name,
		gave: "gave",
		run: func(ctx context.Context, _ io.Writer) ([]byte, error) {
			return filter.Run(ctx, input)
		},
		failure: jqFailure,
	}, nil
}

// jqFailure says why the filter failed, and the text of its result record.
func jqFailure(err error) (string, string) {
	var count *jq.CountError
	if errors.As(err, &count) {
		return count.Error(), "failed"
	}
	return "failed: " + err.Error(), "failed"
}
