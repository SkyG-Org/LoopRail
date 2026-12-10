package std

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// A wait step's wait goes out as a question that waits on its condition,
// with no ask or choices; an answer to it is refused, and an answer by its
// step's name reaches the step's question for a person instead. Ending it
// sends it as closed, and each update sends it again under its id.
func TestAWaitIsSentAsWaitingAndTakesNoAnswer(t *testing.T) {
	s, in, out := pipe(t)
	since := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	ended := make(chan engine.WaitShown, 1)
	go func() {
		ended <- s.ShowWait(engine.Wait{Step: "devqueue", Description: "Waiting for the device test", Until: "file", Since: since})
	}()
	want := `{"event":"question","id":"q1","step":"devqueue","ask":"","waiting_on":"wait","description":"Waiting for the device test","until":"file","since":"2026-12-09T10:00:00Z"}`
	if g := asJSON(t, out.next()); g != asJSON(t, decode(t, want)) {
		t.Fatalf("question\ngot  %s\nwant %s", g, want)
	}
	io.WriteString(in, `{"answer":"q1","text":"done"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["id"] != "q1" || ev["field"] != "answer" {
		t.Errorf("an answer to the wait: %v", ev)
	}
	answers := make(chan string, 1)
	go func() {
		a, _ := s.Ask(context.Background(), engine.Question{Step: "devqueue", Ask: "?"})
		answers <- a.Text
	}()
	if ev := out.next(); ev["id"] != "q2" || ev["waiting_on"] != "human" {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"answer":"devqueue","text":"yes"}`+"\n")
	if a := <-answers; a != "yes" {
		t.Errorf("the answer by step reached %q", a)
	}
	shown := <-ended
	go shown.Update(engine.Wait{Step: "devqueue", Description: "Waiting for the device test", Until: "api", Since: since, Attempt: 2, Attempts: 3,
		API: &engine.WaitAPI{Requests: 4, Status: 503, Unanswered: 0, MaxUnanswered: 5}})
	want = `{"event":"question","id":"q1","step":"devqueue","ask":"","waiting_on":"wait","description":"Waiting for the device test","until":"api","since":"2026-12-09T10:00:00Z","attempt":2,"attempts":3,"api":{"requests":4,"status":503,"unanswered":0,"max_unanswered":5}}`
	if g := asJSON(t, out.next()); g != asJSON(t, decode(t, want)) {
		t.Fatalf("the wait sent again\ngot  %s\nwant %s", g, want)
	}
	go shown.End()
	go shown.End()
	if ev := out.next(); ev["event"] != "closed" || ev["id"] != "q1" || ev["reply"] != nil {
		t.Errorf("event %v, want q1 closed once", ev)
	}
}
