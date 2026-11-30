package oprun

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func agentsQuestion(step string) engine.Question {
	return engine.Question{Step: step, Ask: "Which plan?", Source: engine.SourceAgent, Kind: engine.QuestionMultiChoice,
		Options: []engine.Option{{ID: "a", Label: "Plan A"}, {ID: "b", Label: "Plan B"}}}
}

func (r *fakeRun) proposeValue(v any) acptest.PlayCall {
	return r.journal("propose_value", operator.Entry{Kind: operator.EntryProposedAnswer, Proposed: &operator.ProposedAnswer{Value: v, Text: "both", Evidence: "the brief"}})
}

// TestAProposalTurnProposesAValueThatFitsTheQuestion runs a proposal turn
// on an agent's question that proposes a value of its kind, and one that
// proposes a value of another shape, which is dropped.
func TestAProposalTurnProposesAValueThatFitsTheQuestion(t *testing.T) {
	r := newFakeRun(t)
	r.play(
		acptest.Play{When: "## Agent's question: code", Calls: []acptest.PlayCall{r.proposeValue([]any{"a", "b"})}},
		acptest.Play{When: "## Agent's question: review", Calls: []acptest.PlayCall{r.proposeValue("a")}},
	)
	o := r.start(Config{})
	ctx := context.Background()
	p, err := o.Propose(ctx, agentsQuestion("code"))
	if err != nil || p == nil || !reflect.DeepEqual(p.Value, []string{"a", "b"}) || p.Text != "both" || p.Evidence != "the brief" {
		t.Fatalf("proposed %+v, %v", p, err)
	}
	if p, err := o.Propose(ctx, agentsQuestion("review")); err != nil || p != nil {
		t.Errorf("a value of the wrong shape was proposed: %+v, %v", p, err)
	}
	if p, err := o.Propose(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices}); err != nil || p != nil {
		t.Errorf("a question no agent asked got %+v, %v", p, err)
	}
	o.End(ctx, 0)
	var proposals []operator.TurnRecord
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnProposal {
			proposals = append(proposals, turn)
		}
	}
	if len(proposals) != 2 || proposals[0].Step != "code" || proposals[0].Outcome != operator.OutcomeDone || proposals[0].Result != `proposed ["a","b"]` {
		t.Fatalf("proposal turns %+v", proposals)
	}
	f, err := operator.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	q, err := f.ReadQuestion(proposals[0].N)
	if err != nil || q.Kind != "multi_choice" || len(q.Options) != 2 || q.Prompt != "Which plan?" {
		t.Errorf("question.json %+v, %v", q, err)
	}
	prompt, err := os.ReadFile(filepath.Join(f.TurnDir(proposals[0].N), "prompt.md"))
	if err != nil || !strings.Contains(string(prompt), "- b: Plan B") || !strings.Contains(string(prompt), "a list of option ids") {
		t.Errorf("the prompt %s, %v", prompt, err)
	}
	if ev := r.kinds(engine.OperatorProposal); len(ev) != 2 || ev[0].Step != "code" || !strings.Contains(ev[0].Text, `["a","b"]`) {
		t.Errorf("proposal events %+v", ev)
	}
}

// TestNoStuckCheckWhileAQuestionWaits finds no stuck check is queued for a
// running unit while its question waits for a person, a human step's as
// well as an agent's, and one is once the question is answered.
func TestNoStuckCheckWhileAQuestionWaits(t *testing.T) {
	o := blank(Config{StuckAfter: time.Hour})
	o.status["code"] = engine.Running
	defer func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.stopTimers()
	}()
	ctx, cancel := context.WithCancel(context.Background())
	o.Waits(ctx, engine.Question{Step: "code", Ask: "Ship it?", Choices: []string{"yes", "no"}})
	o.stuck("code", "code")
	if q := o.lanes[laneNotes].queue; len(q) != 0 {
		t.Fatalf("queued %+v while the question waits", q)
	}
	cancel()
	waitForUnmarked(t, o, "code")
	o.stuck("code", "code")
	if q := o.lanes[laneNotes].queue; len(q) != 1 || q[0].kind != operator.TurnStuckCheck {
		t.Errorf("queued %+v once the question was answered", q)
	}
}

func waitForUnmarked(t *testing.T, o *Operator, key string) {
	t.Helper()
	waitfor.WaitFor(t, "the question to be answered", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.asking[key] == 0
	})
}
