package kinds

import (
	"context"
	"errors"
	"fmt"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Human asks a person through the task's Attention. The answer is the
// step's answer output, and stop ends the run at the step.
type Human struct{}

func (Human) Run(ctx context.Context, t *engine.Task) engine.Result {
	ask, err := t.Step.AskT.Plain(t.Scope)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("ask: %w", err), Stop: true}
	}
	if t.Attention == nil {
		return engine.Result{Err: errors.New("nobody can be asked"), Stop: true}
	}
	q := engine.Question{Step: t.Step.Name, Ask: ask, Choices: t.Step.Choices}
	if t.HasItem {
		i := t.Index
		q.Item = &i
	}
	answer, err := t.Attention.Ask(ctx, q)
	var nobody *engine.NobodyError
	if errors.As(err, &nobody) {
		return engine.Result{Err: nobody, Stop: true}
	}
	if err != nil {
		return engine.Result{Err: fmt.Errorf("no answer came: %w", err), Stop: true}
	}
	out := map[string]any{"answer": answer.Value()}
	if answer.Stops() {
		return engine.Result{Outputs: out, Err: errors.New("a person answered stop"), Stop: true}
	}
	return engine.Result{Outputs: out}
}

// NotImplemented fails every step it is given.
type NotImplemented struct {
	What string
}

func (n NotImplemented) Run(context.Context, *engine.Task) engine.Result {
	return engine.Result{Err: fmt.Errorf("%s is not implemented", n.What)}
}

// decisionModel fails until a provider exists; jev is a placeholder.
type decisionModel struct{}

func (decisionModel) Run(_ context.Context, t *engine.Task) engine.Result {
	return engine.Result{Err: fmt.Errorf("decision model %s: provider %s is not implemented", t.Step.DecisionModel.Name, t.Step.DecisionProvider())}
}

// Runners returns the runner for every kind.
func Runners() map[string]engine.Runner {
	return map[string]engine.Runner{
		spec.KindShell:         Shell{},
		spec.KindShellGate:     Shell{},
		spec.KindHuman:         Human{},
		spec.KindAgent:         Agent{},
		spec.KindAgentGate:     Agent{},
		spec.KindDecisionModel: decisionModel{},
		spec.KindAPI:           API{},
		spec.KindMCP:           MCP{},
		spec.KindLooprail:      NotImplemented{What: "running another looprail"},
	}
}
