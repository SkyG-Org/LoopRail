package std

import (
	"context"
	"io"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

// A question id always wins over a step of that name, so a producer that
// answers by id, as nbot and the MCP server do, never answers the wrong
// question.
func TestAnIDWinsOverAStepOfThatName(t *testing.T) {
	s, in, out := pipe(t)
	got := map[string]chan string{"q2": make(chan string, 1), "other": make(chan string, 1)}
	ids := map[any]any{}
	for _, step := range []string{"q2", "other"} {
		go func() {
			a, _ := s.Ask(context.Background(), engine.Question{Step: step, Ask: "?"})
			got[step] <- a.Text
		}()
		ev := out.next()
		ids[ev["step"]] = ev["id"]
	}
	if ids["q2"] != "q1" || ids["other"] != "q2" {
		t.Fatalf("ids %v", ids)
	}
	io.WriteString(in, `{"answer":"q2","text":"by id"}`+"\n")
	if a := <-got["other"]; a != "by id" {
		t.Errorf("q2 answered step other with %q", a)
	}
	io.WriteString(in, `{"answer":"q1","text":"step q2"}`+"\n")
	if a := <-got["q2"]; a != "step q2" {
		t.Errorf("step q2 got %q", a)
	}
}
