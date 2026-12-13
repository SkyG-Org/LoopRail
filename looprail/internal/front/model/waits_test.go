package model

import (
	"slices"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// A wait sent again under its id shows what it met since, and its facts
// say the attempt, the time left of its timeout and what its condition
// met, the same on every front end.
func TestAWaitSentAgainShowsWhatItMet(t *testing.T) {
	m, _ := replay(t, `{"event":"design","looprail":"w","steps":[{"step":"ci","kind":"wait"}]}`,
		`{"event":"run","state":"running"}`,
		`{"event":"step","step":"ci","status":"running","loops":1,"started_at":`+at(0)+`}`,
		`{"event":"question","id":"q1","step":"ci","ask":"","waiting_on":"wait","description":"The CI build","until":"api","since":`+at(0)+`,"attempt":1,"attempts":3,"api":{"requests":1,"unanswered":0,"max_unanswered":5}}`,
	)
	since := *m.WaitOf("ci", nil).Since
	timeoutAt, next := since.Add(90*time.Minute), since.Add(40*time.Minute+30*time.Second)
	m.Apply(&events.Question{Event: "question", ID: "q1", Step: "ci", WaitingOn: events.WaitingOnWait, Description: "The CI build", Until: "api",
		Since: &since, Attempt: 2, Attempts: 3, Timeout: "90m", TimeoutAt: &timeoutAt, API: &events.WaitAPI{Requests: 80, Status: 503, Unanswered: 3, MaxUnanswered: 5, NextAt: &next}})
	if len(m.Waits) != 1 {
		t.Fatalf("%d waits, want the one sent again", len(m.Waits))
	}
	w := m.WaitOf("ci", nil)
	want := []string{"attempt 2 of 3", "50m left of its timeout of 90m", "80 requests sent", "last status 503", "3 of 5 unanswered in a row", "next request in 30s"}
	if got := w.Facts(since.Add(40 * time.Minute)); !slices.Equal(got, want) {
		t.Errorf("facts %q, want %q", got, want)
	}
	if w.Signalled() {
		t.Error("an api wait can be ended by hand")
	}
	w = &Wait{Until: "signal", TakesSignal: true}
	if !w.Signalled() || !slices.Equal(w.Facts(since), []string{"takes a signal: release or fail"}) {
		t.Errorf("signal wait: signalled %v, facts %q", w.Signalled(), w.Facts(since))
	}
}

// The last run event of a stopped run names the steps that keep a signal
// sent now, each with what it keeps, and the text every front end shows
// says so.
func TestAStoppedRunSaysWhichStepsKeepASignal(t *testing.T) {
	m, _ := replay(t, `{"event":"run","state":"done","resume":"looprail runs resume w","signals":[{"step":"go"},{"step":"each","item":1,"kept":{"fail":true,"message":"bad batch"}}]}`)
	want := "A signal sent now is kept for go, each[1] (a failure kept: bad batch), and applied once the run resumes."
	if got := m.KeptSignalsText(); got != want {
		t.Errorf("kept %q, want %q", got, want)
	}
	m.Apply(&events.Run{Event: "run", State: events.RunDone})
	if got := m.KeptSignalsText(); got != "" {
		t.Errorf("kept %q once the run event names none", got)
	}
}

// Each way a wait settles has one wording, the one every front end shows,
// and its settings one list of rows, each named as the file names it.
func TestAWaitThatSettledSaysHowItEnded(t *testing.T) {
	for _, tt := range []struct{ status, outcome, err, want string }{
		{Passed, "", "", "its condition held"},
		{Failed, OutcomeTimedOut, "timed out after 90m", "it timed out"},
		{Failed, "", "until.api: answered 401\nmore", "its condition failed: until.api: answered 401"},
		{Failed, "", "", "its condition failed"},
		{Failed, "limited", "a limit", ""},
		{Running, "", "", ""},
	} {
		if got := WaitEnd(tt.status, tt.outcome, tt.err); got != tt.want {
			t.Errorf("WaitEnd(%q, %q, %q) = %q, want %q", tt.status, tt.outcome, tt.err, got, tt.want)
		}
	}
	got := WaitSettings(&events.DesignWait{Until: "command", Timeout: "10m", Command: []string{"make check", "test -f ok"},
		API: &events.DesignWaitAPI{URL: "https://ci.example/{{ env.BUILD }}", Method: "GET", WaitStatus: []int{404, 503}, MaxUnanswered: 5}})
	want := [][2]string{{"until", "command"}, {"timeout", "10m"}, {"command", "make check\ntest -f ok"},
		{"api.url", "https://ci.example/{{ env.BUILD }}"}, {"api.method", "GET"}, {"api.wait_status", "404, 503"}, {"api.max_unanswered", "5"}}
	if !slices.Equal(got, want) {
		t.Errorf("settings %q, want %q", got, want)
	}
	if WaitSettings(nil) != nil {
		t.Error("a step with no wait has settings")
	}
}
