package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

type summaryCall struct {
	agent, from, dir, failed, failure string
}

type summariserFake struct {
	*fake
	mu    sync.Mutex
	calls []summaryCall
	say   func(context.Context) (string, error)
}

func (s *summariserFake) Summarise(ctx context.Context, t *Task, from string, failed *looprail.Step, failure error) (string, error) {
	s.mu.Lock()
	s.calls = append(s.calls, summaryCall{t.Step.Name, from, t.Dir, failed.Name, failure.Error()})
	s.mu.Unlock()
	return s.say(ctx)
}

func agentStep(name, body string) string {
	return "\n[[step." + name + "]]\nkind = \"agent\"\ndescription = \"Runs it.\"\nagent = { command = [\"x\"] }\nbrief = \"b.md\"\n" + body + "\n"
}

func summaryHarness(t *testing.T, text string, answer Answer) (*harness, *summariserFake, *[]Question) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("do it"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := looprail.Parse([]byte("name = \"t\"\n"+text), looprail.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, f: f, fake: newFake(), ev: &events{}}
	s := &summariserFake{fake: h.fake}
	h.extra = map[string]Runner{looprail.KindAgent: s}
	asked := &[]Question{}
	h.att = answerFunc(func(_ context.Context, q Question) (Answer, error) {
		*asked = append(*asked, q)
		return answer, nil
	})
	return h, s, asked
}

func TestAFailedShellStepGetsASummaryFromTheAgentItNeeds(t *testing.T) {
	h, s, asked := summaryHarness(t, agentStep("code", "")+shell("lint", `needs = ["code"]`)+shell("ci", `needs = ["lint"]`)+shell("after", `needs = ["ci"]`), Answer{Action: ActionSkip})
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result {
		return Result{Err: &CommandError{Msg: "run[0] exited 1", Output: "FAIL TestLogin"}}
	}
	s.say = func(context.Context) (string, error) {
		return "TestLogin fails: the login handler lost its nil check.\n", nil
	}
	if code := h.run(); code != 0 || h.fake.calls["after"] != 1 {
		t.Fatalf("exit %d, calls %v", code, h.fake.calls)
	}
	if len(*asked) != 1 || (*asked)[0].Failure.Summary != "TestLogin fails: the login handler lost its nil check." {
		t.Fatalf("asked %+v", *asked)
	}
	ciDir := filepath.Join(h.runDir, "steps", "ci", "1")
	want := summaryCall{agent: "code", from: filepath.Join(h.runDir, "steps", "code", "1"), dir: filepath.Join(ciDir, "summary"), failed: "ci", failure: "run[0] exited 1\nFAIL TestLogin"}
	if len(s.calls) != 1 || s.calls[0] != want {
		t.Errorf("summarise calls %+v, want %+v", s.calls, want)
	}
	b, err := os.ReadFile(filepath.Join(ciDir, FailureSummaryFile))
	if err != nil || string(b) != "TestLogin fails: the login handler lost its nil check.\n" {
		t.Errorf("%s: %v %q", FailureSummaryFile, err, b)
	}
}

func TestASummaryThatTimesOutLeavesTheQuestionAlone(t *testing.T) {
	h, s, asked := summaryHarness(t, agentStep("code", "")+shell("ci", `needs = ["code"]`)+shell("after", `needs = ["ci"]`), Answer{Action: ActionSkip})
	h.summaryWait = 50 * time.Millisecond
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("exit 1")} }
	s.say = func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}
	if code := h.run(); code != 0 || h.fake.calls["after"] != 1 {
		t.Fatalf("exit %d, calls %v", code, h.fake.calls)
	}
	if len(*asked) != 1 || *(*asked)[0].Failure != (Failure{Error: "exit 1"}) || !strings.HasPrefix((*asked)[0].Ask, "Step ci failed: exit 1.") {
		t.Fatalf("asked %+v", *asked)
	}
	if _, err := os.Stat(filepath.Join(h.runDir, "steps", "ci", "1", FailureSummaryFile)); !os.IsNotExist(err) {
		t.Errorf("%s: %v", FailureSummaryFile, err)
	}
}

func TestAFailureWithNoAgentUpstreamHasNoSummary(t *testing.T) {
	h, s, asked := summaryHarness(t, agentStep("code", "")+shell("ci", ""), Answer{Action: ActionSkip})
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("exit 1")} }
	if code := h.run(); code != 0 || len(*asked) != 1 || (*asked)[0].Failure.Summary != "" || len(s.calls) != 0 {
		t.Fatalf("exit %d, asked %+v, summarise calls %+v", code, *asked, s.calls)
	}
}

func TestAFailedAgentStepAsksItsOwnSessionForASummary(t *testing.T) {
	h, s, asked := summaryHarness(t, agentStep("code", ""), Answer{Action: ActionSkip})
	var wait time.Duration
	h.fake.fn["code"] = func(_ context.Context, task *Task, _ int) Result {
		wait = task.SummaryWait
		return Result{Err: errors.New("no JSON"), Summary: "it ran out of turns"}
	}
	if code := h.run(); code != 0 || len(*asked) != 1 || (*asked)[0].Failure.Summary != "it ran out of turns" || len(s.calls) != 0 {
		t.Fatalf("exit %d, asked %+v, summarise calls %+v", code, *asked, s.calls)
	}
	if wait != DefaultSummaryWait {
		t.Errorf("summary wait %v", wait)
	}
}

func TestAnAgentStepOnFailSendsBackIsNotSummarised(t *testing.T) {
	h, _, _ := summaryHarness(t, shell("fix", "")+agentStep("code", `needs = ["fix"]`+"\non_fail = \"fix\"\nmax_loops = 1"), Answer{Action: ActionSkip})
	var waits []time.Duration
	h.fake.fn["code"] = func(_ context.Context, task *Task, _ int) Result {
		waits = append(waits, task.SummaryWait)
		return Result{Err: errors.New("no JSON")}
	}
	h.run()
	if len(waits) != 2 || waits[0] != 0 || waits[1] != DefaultSummaryWait {
		t.Errorf("summary waits %v: only the run on_fail no longer takes should summarise", waits)
	}
}
