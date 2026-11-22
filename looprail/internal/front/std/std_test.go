package std

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

func TestAnswersGoToTheOldestQuestion(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := New(inR, outW)
	lines := bufio.NewScanner(outR)
	next := func() map[string]any {
		t.Helper()
		if !lines.Scan() {
			t.Fatal("stdout closed")
		}
		var m map[string]any
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	type answer struct {
		text string
		err  error
	}
	answers := make(chan answer, 2)
	ask := func(item int) {
		a, err := s.Ask(context.Background(), engine.Question{Step: "q", Item: &item, Ask: "?"})
		answers <- answer{a.Text, err}
	}
	go ask(0)
	if ev := next(); ev["event"] != "question" || ev["item"] != 0.0 {
		t.Fatalf("event %v", ev)
	}
	go ask(1)
	if ev := next(); ev["item"] != 1.0 {
		t.Fatalf("event %v", ev)
	}
	go io.WriteString(inW, "{\"answer\":\"q\",\"text\":\"first\"}\n[1]\n{\"answer\":\"q\"}\n")
	if a := <-answers; a.text != "first" {
		t.Errorf("first answer %+v", a)
	}
	for _, want := range []string{"not a JSON object", `an answer is`} {
		if ev := next(); ev["error"] != "bad input" || !strings.Contains(ev["message"].(string), want) {
			t.Errorf("event %v, want %s", ev, want)
		}
	}
	inW.Close()
	if a := <-answers; a.err != errClosed {
		t.Errorf("after stdin closed: %+v", a)
	}
}

type reader struct {
	t     *testing.T
	lines *bufio.Scanner
}

func pipe(t *testing.T) (*Std, *io.PipeWriter, *reader) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	t.Cleanup(func() { inW.Close() })
	return New(inR, outW), inW, &reader{t: t, lines: bufio.NewScanner(outR)}
}

func (r *reader) next() map[string]any {
	r.t.Helper()
	if !r.lines.Scan() {
		r.t.Fatal("stdout closed")
	}
	var m map[string]any
	if err := json.Unmarshal(r.lines.Bytes(), &m); err != nil {
		r.t.Fatal(err)
	}
	return m
}

func TestQuestionsCarryIDsAndAnswersFindThem(t *testing.T) {
	s, in, out := pipe(t)
	type answer struct {
		item int
		text string
	}
	answers := make(chan answer, 3)
	ask := func(step string, item int) {
		a, _ := s.Ask(context.Background(), engine.Question{Step: step, Item: &item, Ask: "?"})
		answers <- answer{item, a.Text}
	}
	for i, want := range []string{"q1", "q2", "q3"} {
		go ask("review", i)
		if ev := out.next(); ev["event"] != "question" || ev["id"] != want || ev["item"] != float64(i) {
			t.Fatalf("event %v, want id %s", ev, want)
		}
	}
	io.WriteString(in, `{"answer":"q2","text":"second"}`+"\n")
	if a := <-answers; a != (answer{1, "second"}) {
		t.Errorf("answer by id reached %+v", a)
	}
	io.WriteString(in, `{"answer":"q2","text":"again"}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["id"] != "q2" || ev["step"] != nil {
		t.Errorf("event %v", ev)
	}
	io.WriteString(in, `{"answer":"review","text":"oldest"}`+"\n")
	if a := <-answers; a != (answer{0, "oldest"}) {
		t.Errorf("answer by step reached %+v", a)
	}
	io.WriteString(in, `{"answer":"q3","text":"third"}`+"\n")
	if a := <-answers; a != (answer{2, "third"}) {
		t.Errorf("answer by id reached %+v", a)
	}
	io.WriteString(in, `{"answer":"q9","text":"x"}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["step"] != "q9" {
		t.Errorf("an id never asked: %v", ev)
	}
}

func TestStepNamedLikeAnID(t *testing.T) {
	s, in, out := pipe(t)
	got := make(chan string, 1)
	go func() {
		a, _ := s.Ask(context.Background(), engine.Question{Step: "q7", Ask: "?"})
		got <- a.Text
	}()
	if ev := out.next(); ev["id"] != "q1" || ev["step"] != "q7" {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"answer":"q7","text":"by step"}`+"\n")
	if a := <-got; a != "by step" {
		t.Errorf("answer %q", a)
	}
}

// lineLog records each line written.
type lineLog struct {
	mu    sync.Mutex
	lines []string
}

func (w *lineLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lines = append(w.lines, strings.TrimSpace(string(p)))
	return len(p), nil
}

func (w *lineLog) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.lines)
}

func TestLimitsEventIsThrottled(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	s.limitsEvery = time.Hour
	busy := func(waiting int) map[string]engine.Usage {
		return map[string]engine.Usage{"agent.x": {Max: 2, InUse: 2, Waiting: waiting}, "shell": {InUse: 1}}
	}
	for i := range 20 {
		s.Limits(busy(i))
	}
	waitfor.WaitFor(t, "the first limits event", func() bool { return out.count() > 0 })
	s.Limits(busy(20))
	s.lmu.Lock()
	timer := s.timer
	s.lmu.Unlock()
	if timer == nil {
		t.Fatal("no limits timer is armed after a change within the interval")
	}
	if n := out.count(); n != 1 {
		t.Errorf("%d limits events within the interval, want 1", n)
	}
	s.Limits(map[string]engine.Usage{"agent.x": {Max: 2}, "shell": {}})
	s.Done(0, "passed")
	if timer.Stop() {
		t.Error("Done left the limits timer running")
	}
	s.Limits(busy(1))

	out.mu.Lock()
	defer out.mu.Unlock()
	if len(out.lines) == 0 || !strings.HasPrefix(out.lines[0], `{"event":"limits"`) {
		t.Fatalf("lines %q", out.lines)
	}
	want := []string{
		`{"event":"limits","limits":{"agent.x":{"max":2,"in_use":0,"waiting":0},"shell":{"in_use":0}}}`,
		`{"event":"done","exit":0,"end":"passed"}`,
	}
	if tail := out.lines[1:]; !slices.Equal(tail, want) {
		t.Errorf("after the first event:\n%s\nwant\n%s", strings.Join(tail, "\n"), strings.Join(want, "\n"))
	}
}

func TestTheFirstStepEventListsEveryStepInOrder(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	steps := []engine.StepState{
		{Name: "branch", Kind: "shell", Status: engine.Passed, Loops: 1},
		{Name: "code", Kind: "looprail", Status: engine.Passed, Loops: 1},
		{Name: "ci", Kind: "shell-gate", Status: engine.Pending},
		{Name: "merge", Kind: "shell", Status: engine.Pending},
	}
	// A continued run sends its restored steps first, one by one.
	s.Changed(engine.Event{Step: "code", Kind: "looprail", Status: engine.Passed, Loops: 1}, steps)
	s.Changed(engine.Event{Step: "branch", Kind: "shell", Status: engine.Passed, Loops: 1}, steps)
	s.Changed(engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1}, steps)
	s.Changed(engine.Event{Step: "code/review", Kind: "agent-gate", Status: engine.Running, Loops: 1}, nil)

	out.mu.Lock()
	defer out.mu.Unlock()
	var got []string
	for _, line := range out.lines {
		var ev struct{ Step, Status string }
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		got = append(got, ev.Step+" "+ev.Status)
	}
	want := []string{"branch passed", "code passed", "ci pending", "merge pending", "ci running", "code/review running"}
	if !slices.Equal(got, want) {
		t.Fatalf("events %q, want %q", got, want)
	}
}

func TestAStepListedRunningStillSendsItsNextLoopAndTokens(t *testing.T) {
	steps := []engine.StepState{
		{Name: "code", Kind: "agent", Status: engine.Running, Loops: 1},
		{Name: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 10}},
		{Name: "merge", Kind: "shell", Status: engine.Pending},
	}
	listing := []string{"code running 1 -", "ci running 1 10/0", "merge pending 0 -"}
	cases := []struct {
		name string
		next engine.Event
		want []string
	}{
		{"a new loop", engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 2}, []string{"ci running 2 -"}},
		{"new tokens", engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 10, Out: 5}}, []string{"ci running 1 10/5"}},
		{"the same state", engine.Event{Step: "ci", Kind: "shell-gate", Status: engine.Running, Loops: 1, Tokens: &engine.Tokens{In: 10}}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := &lineLog{}
			s := New(strings.NewReader(""), out)
			s.Changed(engine.Event{Step: "code", Kind: "agent", Status: engine.Running, Loops: 1}, steps)
			s.Changed(c.next, steps)

			out.mu.Lock()
			defer out.mu.Unlock()
			var got []string
			for _, line := range out.lines {
				var ev struct {
					Step, Status string
					Loops        int
					Tokens       *struct{ In, Out int }
				}
				if err := json.Unmarshal([]byte(line), &ev); err != nil {
					t.Fatal(err)
				}
				tokens := "-"
				if ev.Tokens != nil {
					tokens = fmt.Sprintf("%d/%d", ev.Tokens.In, ev.Tokens.Out)
				}
				got = append(got, fmt.Sprintf("%s %s %d %s", ev.Step, ev.Status, ev.Loops, tokens))
			}
			if want := append(slices.Clone(listing), c.want...); !slices.Equal(got, want) {
				t.Fatalf("events %q, want %q", got, want)
			}
		})
	}
}

func TestLiveEventsCarryCompleteThoughtLinesAndToolCalls(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	s.Live("code", nil, engine.LiveThought, "Look at the\nfile, then ed")
	s.Live("code", nil, engine.LiveTool, "Read main.go")
	s.Live("code", nil, engine.LiveLog, "shell output is not sent")
	s.Live("code", nil, engine.LiveThought, "it it")
	s.Done(0, "passed")

	out.mu.Lock()
	defer out.mu.Unlock()
	want := []string{
		`{"event":"live","step":"code","kind":"thought","text":"Look at the"}`,
		`{"event":"live","step":"code","kind":"tool","text":"Read main.go"}`,
		`{"event":"live","step":"code","kind":"thought","text":"file, then edit it"}`,
		`{"event":"done","exit":0,"end":"passed"}`,
	}
	if !slices.Equal(out.lines, want) {
		t.Errorf("lines\n%s\nwant\n%s", strings.Join(out.lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestLiveFlushesUnfinishedThoughtWhenStepEnds(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	s.Live("code", nil, engine.LiveThought, "still thinking")
	s.Changed(engine.Event{Step: "code", Status: "passed"}, nil)

	out.mu.Lock()
	defer out.mu.Unlock()
	if len(out.lines) == 0 || out.lines[0] != `{"event":"live","step":"code","kind":"thought","text":"still thinking"}` {
		t.Errorf("lines %q", out.lines)
	}
}
