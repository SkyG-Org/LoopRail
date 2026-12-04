package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
)

// decisionModel runs decision-model steps. It asks the step's questions of
// the llm rows of its decision model in order, or only the one --set pins,
// taking the limit slot of each
// row's provider as it tries it, and moves to the next row only when the
// provider is the problem: unreachable, overloaded, the key rejected or
// missing, the model unknown, or an answer that does not fit. A rejected
// request or a refusal fails the step. wait spaces a provider's retries; nil
// is the client's own timer.
type decisionModel struct {
	wait func(context.Context, time.Duration) error
}

func (d decisionModel) Run(ctx context.Context, t *engine.Task) engine.Result {
	m := t.Step.DecisionModel.Model
	sec := newSecrets(decisionKeys(m.LLM))
	t.Log.Hide(sec.Hide)
	text, err := t.Step.StateT.Plain(t.Scope)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("state: %w", err)}
	}
	req := systemone.Request{State: decisionState(text), Questions: decisionQuestions(t.Step.Questions)}
	var tried []string
	rows := m.Rows()
	for n, i := range rows {
		l := m.LLM[i]
		out, err := d.ask(ctx, t, l, req)
		if err == nil {
			return sec.result(engine.Result{Outputs: out})
		}
		if ctx.Err() != nil {
			return sec.result(engine.Result{Err: err})
		}
		err = fmt.Errorf("llm[%d] %s %s: %w", i, l.Provider, l.Model, err)
		failure, ok := errors.AsType[*systemone.Error](err)
		if !ok || !failure.Failover() {
			return sec.result(engine.Result{Err: failed(t, fmt.Errorf("decision model %s: %w", m.Name, err))})
		}
		tried = append(tried, err.Error())
		if n < len(rows)-1 {
			fmt.Fprintf(t.Output, "looprail: %s: %s; trying the next llm row\n", t.Step.Name, sec.Hide(err.Error()))
		}
	}
	return sec.result(engine.Result{Err: failed(t, fmt.Errorf("decision model %s: every llm row failed: %s", m.Name, strings.Join(tried, "; ")))})
}

// ask asks one llm row, holding its provider's limit slot for the call.
func (d decisionModel) ask(ctx context.Context, t *engine.Task, l *spec.DecisionLLM, req systemone.Request) (map[string]any, error) {
	b, ok := l.Backend()
	if !ok {
		return nil, fmt.Errorf("provider %q is not a provider", l.Provider)
	}
	key := ""
	if b.AuthEnv != "" {
		key = os.Getenv(b.AuthEnv)
		if key == "" {
			return nil, &systemone.Error{Kind: systemone.KindKeyRejected, Message: "$" + b.AuthEnv + " is not set in looprail's environment"}
		}
	}
	if t.Slot != nil {
		release, err := t.Slot(ctx, spec.DecisionLimitKey(l.Provider))
		if err != nil {
			return nil, err
		}
		defer release()
	}
	req.Model = l.Model
	client := &systemone.Client{Endpoint: b.Endpoint, Format: b.Format, AuthHeader: b.AuthHeader, Key: key, Wait: d.wait}
	call := logs.Entry{Source: logs.SourceAPI, Kind: logs.KindCall, Text: fmt.Sprintf("POST %s (%s %s)", b.Endpoint, l.Provider, l.Model)}
	block := t.Log.Start(call)
	t.Hear(call)
	res, err := client.Decide(ctx, req)
	if err != nil {
		t.Log.Write(logs.Entry{Source: logs.SourceAPI, Kind: logs.KindResult, Block: block, Text: err.Error()})
		return nil, err
	}
	t.Log.Write(logs.Entry{Source: logs.SourceAPI, Kind: logs.KindResult, Block: block, Text: "answered by " + res.Model})
	fmt.Fprintf(t.Output, "looprail: %s: %s %s answered as %s\n", t.Step.Name, l.Provider, l.Model, res.Model)
	out, err := decisionOutputs(t.Step.Questions, res)
	if err == nil {
		out, err = spec.CheckOutputs(t.Step.Out, out)
	}
	if err != nil {
		return nil, &systemone.Error{Kind: systemone.KindUnexpected, Message: err.Error()}
	}
	return out, nil
}

// decisionKeys holds the keys of every llm row's provider that looprail's
// environment sets, by variable, for the step to hide.
func decisionKeys(rows []*spec.DecisionLLM) map[string]string {
	out := map[string]string{}
	for _, l := range rows {
		if b, ok := l.Backend(); ok && b.AuthEnv != "" {
			if v := os.Getenv(b.AuthEnv); v != "" {
				out[b.AuthEnv] = v
			}
		}
	}
	return out
}

// decisionState is the rendered state as JSON when it is a JSON object or
// array, and as text otherwise.
func decisionState(text string) any {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return text
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil || dec.More() {
		return text
	}
	return v
}

func decisionQuestions(qs map[string]*spec.Question) map[string]systemone.Question {
	out := make(map[string]systemone.Question, len(qs))
	for name, q := range qs {
		w := systemone.Question{Instructions: q.Instructions}
		switch q.Type {
		case spec.QuestionChoice:
			w.Type, w.Choices = systemone.TypeChoice, q.Criteria
		case spec.QuestionScore:
			w.Type, w.Levels = systemone.TypeScore, q.Levels
		default:
			w.Type = systemone.TypeNoul
		}
		out[name] = w
	}
	return out
}

// decisionOutputs turns the answers into the outputs the questions set. A
// choice's probabilities list its criteria by name and a score's its levels
// lowest first.
func decisionOutputs(qs map[string]*spec.Question, res *systemone.Response) (map[string]any, error) {
	out := map[string]any{}
	for name, q := range qs {
		a, ok := res.Answers[name]
		if !ok {
			return nil, fmt.Errorf("question %q has no answer", name)
		}
		if q.Type == spec.QuestionYesNo {
			out[name] = a.Noul
			continue
		}
		out[name+spec.ConfidenceSuffix] = a.Confidence
		var keys []string
		var entries []map[string]any
		if q.Type == spec.QuestionChoice {
			out[name] = a.Choice
			for _, v := range slices.Sorted(maps.Keys(q.Criteria)) {
				keys = append(keys, v)
				entries = append(entries, map[string]any{"value": v})
			}
		} else {
			out[name] = a.Score
			for i := range q.Levels {
				keys = append(keys, strconv.Itoa(i))
				entries = append(entries, map[string]any{"level": int64(i)})
			}
		}
		if !q.HasProbabilities() {
			continue
		}
		if a.Probabilities == nil {
			return nil, fmt.Errorf("question %q asks for probabilities, and the answer has none", name)
		}
		probs := make([]any, len(keys))
		for i, k := range keys {
			p, ok := a.Probabilities[k]
			if !ok {
				return nil, fmt.Errorf("question %q asks for probabilities, and the answer has none for %q", name, k)
			}
			entries[i]["probability"] = p
			probs[i] = entries[i]
		}
		out[name+spec.ProbabilitiesSuffix] = probs
	}
	return out, nil
}
