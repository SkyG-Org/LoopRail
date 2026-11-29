package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// CheckWait bounds how long one harness has to start and close.
const CheckWait = 2 * time.Minute

// Check is one harness, model and env, and the steps that start them.
type Check struct {
	Agent spec.StepAgent
	Steps []spec.StepAgent
	Err   error
}

// CheckSteps starts each distinct harness, model and env the looprail's
// agent steps use, as a step would, and closes it again.
func CheckSteps(ctx context.Context, f *spec.File, stderr io.Writer) []*Check {
	var out []*Check
	for _, sa := range f.Agents() {
		i := slices.IndexFunc(out, func(c *Check) bool { return c.Agent.Same(sa) })
		if i < 0 {
			out = append(out, &Check{Agent: sa})
			i = len(out) - 1
		}
		out[i].Steps = append(out[i].Steps, sa)
	}
	for _, c := range out {
		c.Err = CheckAgent(ctx, c.Agent, stderr)
	}
	return out
}

// CheckAgent starts the harness of sa with its model and env, and closes it.
func CheckAgent(ctx context.Context, sa spec.StepAgent, stderr io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, CheckWait)
	defer cancel()
	s, err := harness.Start(ctx, harness.Spec{
		Command: sa.Agent.Command, Model: sa.Agent.Model, Stderr: stderr,
		Env: harness.MergeEnv(os.Environ(), sa.Env),
	})
	if err != nil {
		return err
	}
	return s.Close()
}

// ModelText names the model of a, as a check's line shows it.
func ModelText(a spec.Agent) string {
	if a.Model == "" {
		return " (its default model)"
	}
	return ", model " + a.Model
}

// verifyModels starts each distinct harness, model and env the looprail's
// agent steps use, as doctor does, so a run never starts with a harness that
// is missing or a model it refuses. When a harness does not offer a step's
// model, the person picks one it does offer, for this run only. It runs for
// every front end alike, but not on --continue, which resumes steps whose
// harnesses already ran. After a confirmation, nothing is offered in place of
// a model the harness refuses: the error says what to pin or fix instead.
func verifyModels(ctx context.Context, f *spec.File, front engine.Attention, confirmed bool) error {
	asked := map[string]bool{}
	for {
		var failed []string
		var picked, missing, refused bool
		for _, c := range CheckSteps(ctx, f, io.Discard) {
			if c.Err == nil {
				continue
			}
			var names []string
			for _, sa := range c.Steps {
				names = append(names, sa.Step)
			}
			list := strings.Join(names, ", ")
			var miss *harness.ModelNotOfferedError
			if errors.As(c.Err, &miss) && !asked[list] && !confirmed {
				asked[list] = true
				if model, err := pickModel(ctx, front, list, c.Agent.Agent.Command[0], miss); err == nil {
					sets := spec.Sets{}
					for _, n := range names {
						sets.Add(n, spec.AgentSet{Model: &model})
					}
					if err := f.ApplySets(sets); err != nil {
						return err
					}
					picked = true
					continue
				}
			}
			if errors.As(c.Err, &miss) {
				refused = true
			} else {
				missing = true
			}
			failed = append(failed, fmt.Sprintf("%s: harness %s%s: %v", list, c.Agent.Agent.Command[0], ModelText(c.Agent.Agent), c.Err))
			if confirmed && miss != nil {
				failed[len(failed)-1] += "; fix the step's model in the looprail, or rerun with --set <step> model=<model>"
			}
		}
		if picked {
			continue
		}
		if len(failed) > 0 {
			return &verifyError{
				err:     fmt.Errorf("not running: the harness or model of an agent step does not check out:\n%s", strings.Join(failed, "\n")),
				missing: missing, refused: refused,
			}
		}
		return nil
	}
}

// verifyError is verifyModels stopping a run: missing when a harness did
// not check out, refused when it did not offer a model.
type verifyError struct {
	err              error
	missing, refused bool
}

func (e *verifyError) Error() string { return e.err.Error() }
func (e *verifyError) Unwrap() error { return e.err }

// pickModel asks which of the models the harness offers the steps should use
// instead of the one it refuses, with a warning beside the choices.
func pickModel(ctx context.Context, front engine.Attention, steps, command string, miss *harness.ModelNotOfferedError) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "WARNING: %s does not offer model %q, which %s uses. Pick one it offers, for this run only:", command, miss.Model, steps)
	for i, m := range miss.Offered {
		fmt.Fprintf(&b, "\n  %d) %s", i+1, m)
	}
	b.WriteString("\nAnswer a number or a model name")
	for {
		a, err := front.Ask(ctx, engine.Question{Step: steps, Ask: b.String()})
		if err != nil {
			return "", err
		}
		text := strings.TrimSpace(a.Value())
		if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(miss.Offered) {
			return miss.Offered[n-1], nil
		}
		if slices.Contains(miss.Offered, text) {
			return text, nil
		}
		b.Reset()
		fmt.Fprintf(&b, "%q is not one of the models offered (%s). Answer a number or a model name", text, strings.Join(miss.Offered, ", "))
	}
}
