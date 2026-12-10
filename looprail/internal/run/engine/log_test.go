package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// heardLogs runs the harness with each unit writing a record named after
// its call through its Task.Log, and returns the folders the writers had.
func heardLogs(h *harness, step string, fn func(t *Task, call int) Result) map[string]bool {
	var mu sync.Mutex
	dirs := map[string]bool{}
	h.fake.fn[step] = func(_ context.Context, t *Task, call int) Result {
		mu.Lock()
		dirs[t.Log.Dir()] = true
		mu.Unlock()
		t.Log.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindResult, Text: fmt.Sprintf("call %d", call)})
		if fn == nil {
			return Result{}
		}
		return fn(t, call)
	}
	return dirs
}

func unitRecords(t *testing.T, dir string) []logs.Record {
	t.Helper()
	recs, err := logs.Tail(dir, math.MaxInt)
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestEachUnitWritesItsOwnProducer(t *testing.T) {
	h := newHarness(t, shell("src", "[step.src.outputs]\nl = { description = \"The list.\", schema = { type = \"array\" } }")+
		shell("each", "needs = [\"src\"]\nfor_each = \"{{ steps.src.outputs.l }}\""))
	src := heardLogs(h, "src", func(*Task, int) Result { return Result{Outputs: map[string]any{"l": []any{"x", "y"}}} })
	each := heardLogs(h, "each", nil)
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	session := filepath.Join(h.runDir, "logs", "0001")
	if !src[filepath.Join(session, "src~1")] || len(src) != 1 {
		t.Errorf("src wrote to %v", src)
	}
	if !each[filepath.Join(session, "each~1~0")] || !each[filepath.Join(session, "each~1~1")] || len(each) != 2 {
		t.Errorf("each wrote to %v", each)
	}
	var items []int
	for _, r := range unitRecords(t, h.runDir) {
		if r.Step == "each" && r.Loop == 1 && r.Item != nil {
			items = append(items, *r.Item)
		}
	}
	slices.Sort(items)
	if !slices.Equal(items, []int{0, 1}) {
		t.Errorf("each's records have the items %v", items)
	}
}

func TestARetryWritesToItsLoop(t *testing.T) {
	h := newHarness(t, shell("ci", ""))
	dirs := heardLogs(h, "ci", func(_ *Task, call int) Result {
		if call == 1 {
			return Result{Err: errors.New("flaky")}
		}
		return Result{}
	})
	h.att = answerFunc(func(context.Context, Question) (Answer, error) { return Answer{Action: ActionRetry}, nil })
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if want := filepath.Join(h.runDir, "logs", "0001", "ci~1"); !dirs[want] || len(dirs) != 1 {
		t.Errorf("ci and its retry wrote to %v, want %s", dirs, want)
	}
	var texts []string
	for _, r := range unitRecords(t, h.runDir) {
		texts = append(texts, r.Text)
	}
	if !slices.Equal(texts, []string{"call 1", "call 2"}) {
		t.Errorf("records %v", texts)
	}
}

func TestAnEngineWritesToTheLogItIsGiven(t *testing.T) {
	h := newHarness(t, shell("a", ""))
	dirs := heardLogs(h, "a", nil)
	given := t.TempDir()
	log, err := logs.Open(given, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{File: h.f, Inputs: map[string]any{}, Runners: map[string]Runner{"shell": h.fake}, RunDir: t.TempDir(), Log: log}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(given, "logs", "0001", "a~1"); !dirs[want] {
		t.Errorf("a wrote to %v, want %s", dirs, want)
	}
	if recs := unitRecords(t, given); len(recs) != 1 || recs[0].Step != "a" || recs[0].Text != "call 1" {
		t.Errorf("records %+v", recs)
	}
}

func TestHearGivesAFailedToolCallsErrorWithItsSecretsHidden(t *testing.T) {
	log, err := logs.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	hide := func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") }
	failed := logs.Entry{Source: logs.SourceAgent, Kind: logs.KindResult, Text: "failed: state_set", Data: logs.AgentResultData{ID: "1", Error: "refused s3cret"}}
	for _, c := range []struct {
		name string
		log  *logs.Writer
		want string
	}{
		{"hidden", log.Step("a", 1, nil, hide), "failed: state_set\nrefused [env.TOKEN]"},
		{"no log", nil, "failed: state_set\nrefused s3cret"},
	} {
		var heard []string
		task := &Task{Log: c.log, Tool: func(s string) { heard = append(heard, s) }}
		task.Hear(failed)
		task.Hear(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindResult, Text: "done: state_get", Data: logs.AgentResultData{ID: "2"}})
		if want := []string{c.want, "done: state_get"}; !slices.Equal(heard, want) {
			t.Errorf("%s: heard %q, want %q", c.name, heard, want)
		}
	}
}
