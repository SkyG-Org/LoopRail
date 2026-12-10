package kinds

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// script is a test server that answers the requests in turn: a status and
// a body, or "drop" for no answer. The last answer repeats.
type script struct {
	mu      sync.Mutex
	answers []string
	got     []*http.Request
}

func (s *script) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	n := len(s.got)
	s.got = append(s.got, r)
	a := s.answers[min(n, len(s.answers)-1)]
	s.mu.Unlock()
	switch a {
	case "drop":
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
		return
	}
	// No connection is kept, so the client never sends a request again
	// on a fresh one when a kept one turns out closed.
	w.Header().Set("Connection", "close")
	code, body, _ := strings.Cut(a, " ")
	switch code {
	case "200":
		w.WriteHeader(http.StatusOK)
	case "401":
		w.WriteHeader(http.StatusUnauthorized)
	case "404":
		w.WriteHeader(http.StatusNotFound)
	case "500":
		w.WriteHeader(http.StatusInternalServerError)
	case "503":
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	io.WriteString(w, strings.ReplaceAll(body, "TOKEN", r.Header.Get("Authorization")))
}

func (s *script) requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.got)
}

// pauses is a Wait whose pauses between requests take no time, and the
// pauses it was asked for.
func pauses() (map[string]engine.Runner, func() []time.Duration) {
	var mu sync.Mutex
	var asked []time.Duration
	runners := Runners()
	runners[spec.KindWait] = Wait{pause: func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		asked = append(asked, d)
		mu.Unlock()
		return ctx.Err()
	}}
	return runners, func() []time.Duration {
		mu.Lock()
		defer mu.Unlock()
		return asked
	}
}

const ciWait = `
[[step.ci]]
kind = "wait"
description = "The CI build"
timeout = "90m"
until = {
  api = {
    url = "{{ inputs.base }}/builds/1",
    headers = { Authorization = "Bearer {{ env.CI_TOKEN }}" },
    wait_status = [404, 503],
    fail_status = [401],
    done = { status = [200], json = "build.state", in = ["passed"] },
    fail = { json = "build.state", in = ["failed", "cancelled"] },
  },
}

[step.ci.outputs]
log_url = { description = "Where the log is.", schema = { type = "string" } }
`

// An api wait asks again after poll while the answer is "not yet", passes
// once done holds with the answer's outputs, and hides its token from all
// it writes.
func TestAnAPIWaitPollsUntilDoneHolds(t *testing.T) {
	t.Setenv("CI_TOKEN", secret)
	srv := &script{answers: []string{
		"404 no build yet",
		"503 busy",
		`200 {"build": {"state": "running"}}`,
		`200 {"build": {"state": "passed"}, "log_url": "https://ci/log", "seen": "TOKEN"}`,
	}}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	runners, asked := pauses()
	att := &shower{}
	r := runLooprailWith(t, ciWait, map[string]any{"base": ts.URL}, att, runners)
	ci := r.st.get("ci")
	if r.code != 0 || ci.Status != engine.Passed {
		t.Fatalf("exit %d: %+v\n%s", r.code, ci, r.output)
	}
	if srv.requests() != 4 || srv.got[0].Header.Get("Authorization") != "Bearer "+secret {
		t.Errorf("%d requests, the first with %q", srv.requests(), srv.got[0].Header.Get("Authorization"))
	}
	if got := asked(); len(got) != 3 || got[0] != spec.DefaultPoll {
		t.Errorf("pauses %v, want three of the default poll", got)
	}
	want := map[string]any{"status_code": int64(200), "log_url": "https://ci/log",
		"body": `{"build": {"state": "passed"}, "log_url": "https://ci/log", "seen": "Bearer [env.CI_TOKEN]"}`}
	for k, v := range want {
		if ci.Outputs[k] != v {
			t.Errorf("output %s = %#v, want %#v", k, ci.Outputs[k], v)
		}
	}
	if w := att.waits; len(w) != 1 || w[0].Until != spec.UntilAPI {
		t.Errorf("waits shown %+v", w)
	}
	// Each request and each answer shows the wait anew: the last before the
	// answer that ended it had sent 3 requests, and met a 200 not yet.
	var last engine.Wait
	for _, u := range att.updates {
		if u.API != nil && u.API.NextAt != nil {
			last = u
		}
	}
	if a := last.API; a == nil || a.Requests != 3 || a.Status != 200 || a.Unanswered != 0 || a.MaxUnanswered != 5 {
		t.Errorf("the wait shown last before it ended %+v", a)
	}
	var notYet []bool
	for _, rec := range stepLog(t, r, "ci")[logs.KindResult] {
		if rec.Source == logs.SourceAPI {
			var d logs.APIResultData
			json.Unmarshal(rec.Data, &d)
			notYet = append(notYet, d.NotYet)
		}
	}
	if len(notYet) != 4 || !notYet[0] || !notYet[1] || !notYet[2] || notYet[3] {
		t.Errorf("not yet %v, want the three answers before the last", notYet)
	}
	noSecret(t, r)
}

// An answer fails the wait at once when fail holds, its status is in
// fail_status, or neither status list names it; with no done, the first
// 2xx answer ends it.
func TestAnAPIWaitEndsOnTheFirstAnswerThatDecides(t *testing.T) {
	noDone := strings.Replace(strings.Replace(ciWait, `    done = { status = [200], json = "build.state", in = ["passed"] },
`, "", 1), "\n[step.ci.outputs]\nlog_url = { description = \"Where the log is.\", schema = { type = \"string\" } }\n", "", 1)
	for _, tt := range []struct {
		name, file string
		answers    []string
		requests   int
		err        string
	}{
		{"fail holds", ciWait, []string{"404", `200 {"build": {"state": "failed"}}`}, 2, `answered 200 OK, and fail holds: build.state is "failed"`},
		{"fail_status", ciWait, []string{"401 bad token"}, 1, "answered 401 Unauthorized, which fail_status names: bad token"},
		{"unexpected", ciWait, []string{"503", "500 oops"}, 2, "answered 500 Internal Server Error, a status the step does not expect"},
		{"no done", noDone, []string{"503", "404", "200 up"}, 3, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CI_TOKEN", secret)
			srv := &script{answers: tt.answers}
			ts := httptest.NewServer(srv)
			defer ts.Close()
			runners, _ := pauses()
			r := runLooprailWith(t, tt.file, map[string]any{"base": ts.URL}, &shower{}, runners)
			ci := r.st.get("ci")
			if srv.requests() != tt.requests {
				t.Errorf("%d requests, want %d", srv.requests(), tt.requests)
			}
			if tt.err == "" {
				if ci.Status != engine.Passed || ci.Outputs["body"] != "up" {
					t.Errorf("%+v, want passed on the 2xx", ci)
				}
				return
			}
			if ci.Status != engine.Failed || !strings.Contains(ci.Error, tt.err) || len(ci.Outputs) != 0 {
				t.Errorf("%+v, want failed with %q and no outputs", ci, tt.err)
			}
		})
	}
}

// Requests with no answer keep the wait going until max_unanswered of them
// come in a row, 5 unless set; an answer between sets the count to zero.
func TestAnAPIWaitFailsAfterTooManyUnansweredRequests(t *testing.T) {
	five := strings.Repeat("drop,", 5)
	for _, tt := range []struct {
		name, set string
		answers   string
		requests  int
	}{
		{"the default", "", "drop,drop,drop,drop,404," + five, 10},
		{"max_unanswered", "max_unanswered = 2,", "drop,404,drop,drop", 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CI_TOKEN", secret)
			srv := &script{answers: strings.Split(strings.TrimSuffix(tt.answers, ","), ",")}
			ts := httptest.NewServer(srv)
			defer ts.Close()
			runners, _ := pauses()
			r := runLooprailWith(t, `
[[step.ci]]
kind = "wait"
description = "The deploy"
until = { api = { url = "{{ inputs.base }}/{{ env.CI_TOKEN }}", wait_status = [404], fail_status = [], `+tt.set+` } }
`, map[string]any{"base": ts.URL}, &shower{}, runners)
			ci := r.st.get("ci")
			if ci.Status != engine.Failed || !strings.Contains(ci.Error, "gave no answer to") || srv.requests() != tt.requests {
				t.Errorf("%d requests: %+v; want failed after %d", srv.requests(), ci, tt.requests)
			}
			noSecret(t, r)
		})
	}
}

// slowServer answers every request with 200 and "up" once after has gone
// by, or gives up as the request's context ends.
type slowServer struct{ after time.Duration }

func (s slowServer) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case <-time.After(s.after):
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{},
		Body: io.NopCloser(strings.NewReader("up")), Request: r}, nil
}

// A request has no time limit of its own: an endpoint that answers after
// 90 seconds, a long poll or a slow CI server, ends the wait with that
// answer, and only the step's timeout would end the request. The bubble's
// fake clock lets the 90 seconds go by at once.
func TestAnAPIWaitTakesAnAnswerThatComesLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"

[[step.ci]]
kind = "wait"
description = "The long poll"
timeout = "10m"
until = { api = { url = "http://ci.invalid/poll", wait_status = [], fail_status = [], max_unanswered = 1 } }
`), spec.Source{Dir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		task := &engine.Task{Step: f.Steps[0], File: f, Dir: t.TempDir(), RunDir: t.TempDir(), Cwd: t.TempDir(),
			Output: io.Discard, Loop: 1, Attention: &shower{}}
		start := time.Now()
		res := Wait{transport: slowServer{after: 90 * time.Second}}.Run(context.Background(), task)
		if res.Err != nil || res.Outputs["body"] != "up" {
			t.Fatalf("%+v, want passed on the answer that came after 90s", res)
		}
		if took := time.Since(start); took != 90*time.Second {
			t.Errorf("the wait took %s, want the 90s the answer took", took)
		}
	})
}

// An answer that ends the wait but lacks a declared output fails the step
// with no retry, as on an api step: a later attempt would end on it too.
func TestAnAPIWaitMissingAnOutputIsNotRetried(t *testing.T) {
	t.Setenv("CI_TOKEN", secret)
	srv := &script{answers: []string{`200 {"build": {"state": "passed"}}`}}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	runners, _ := pauses()
	file := strings.Replace(ciWait, `timeout = "90m"`, "timeout = \"90m\"\nretries = 2", 1)
	r := runLooprailWith(t, file, map[string]any{"base": ts.URL}, &shower{}, runners)
	ci := r.st.get("ci")
	if ci.Status != engine.Failed || !strings.Contains(ci.Error, "log_url") || srv.requests() != 1 {
		t.Errorf("%d requests: %+v; want failed on the first, naming log_url", srv.requests(), ci)
	}
}

// An api wait fails as timed out at its timeout, and holds no api slot
// while it waits: the one slot goes to the api step that makes the
// answer change.
func TestAnAPIWaitHoldsNoSlotAndTimesOut(t *testing.T) {
	var mu sync.Mutex
	ready := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/go":
			ready = true
		case !ready:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()
	f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"

[[step.w]]
kind = "wait"
description = "The server to be ready"
timeout = "30s"
until = { api = { url = "`+ts.URL+`/state", wait_status = [404], fail_status = [] } }

[[step.go]]
kind = "api"
description = "Makes the server ready."
url = "`+ts.URL+`/go"
`), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	limits := map[string]int{}
	for _, k := range spec.KindLimitKeys {
		limits[k] = 1
	}
	runners := Runners()
	runners[spec.KindWait] = Wait{pause: func(ctx context.Context, _ time.Duration) error { return sleep(ctx, time.Millisecond) }}
	st := &states{}
	e := &engine.Engine{File: f, Runners: runners, Observer: st, Attention: &shower{}, RunDir: t.TempDir(), Output: io.Discard,
		KindSlots: &engine.KindSlots{Dir: t.TempDir(), Limits: limits}}
	if code := e.Run(context.Background()); code != 0 || st.get("w").Status != engine.Passed {
		t.Fatalf("exit %d: %+v %+v", code, st.get("w"), st.get("go"))
	}

	// The timeout runs out in the third pause.
	var timeUp context.CancelCauseFunc
	paused := 0
	runners[spec.KindWait] = Wait{
		pause: func(ctx context.Context, _ time.Duration) error {
			if paused++; paused == 3 {
				timeUp(errTimedOut)
			}
			return ctx.Err()
		},
		within: func(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
			ctx, timeUp = context.WithCancelCause(ctx)
			return ctx, func() { timeUp(context.Canceled) }
		},
	}
	mu.Lock()
	ready = false
	mu.Unlock()
	r := runLooprailWith(t, `
[[step.w]]
kind = "wait"
description = "The server to be ready"
timeout = "90m"
until = { api = { url = "{{ inputs.base }}/state", wait_status = [404], fail_status = [] } }
`, map[string]any{"base": ts.URL}, &shower{}, runners)
	w := r.st.get("w")
	if w.Status != engine.Failed || !strings.Contains(w.Error, "the last answer was 404 Not Found; timed out after 90m") {
		t.Errorf("%+v, want timed out", w)
	}
}

// A json part follows a dotted path, a whole number picking a list entry,
// and holds for a value of the same type and value; a body that is not
// JSON or a path that leads nowhere makes it not hold.
func TestAJSONTestFollowsItsPath(t *testing.T) {
	body := `{"checks": [{"status": "ok", "n": 1, "done": true}], "1": "key"}`
	for _, tt := range []struct {
		text, path string
		in         []any
		holds      bool
	}{
		{body, "checks.0.status", []any{"ok"}, true},
		{body, "checks.0.n", []any{int64(1)}, true},
		{body, "checks.0.n", []any{1.0}, true},
		{body, "checks.0.n", []any{"1"}, false},
		{body, "checks.0.done", []any{true}, true},
		{body, "checks.1.status", []any{"ok"}, false},
		{body, "checks.x", []any{"ok"}, false},
		{body, "1", []any{"key"}, true},
		{"not json", "state", []any{"ok"}, false},
		{`{"state": "ok"} garbage`, "state", []any{"ok"}, false},
		{`{"state": "ok"}{"state": "ok"}`, "state", []any{"ok"}, false},
		{"{\"state\": \"ok\"}\n", "state", []any{"ok"}, true},
	} {
		_, got := testHolds(&spec.WaitTest{JSON: tt.path, In: tt.in}, &reply{code: 200, text: tt.text})
		if got != tt.holds {
			t.Errorf("%s in %v of %s: holds %v, want %v", tt.path, tt.in, tt.text, got, tt.holds)
		}
	}
}
