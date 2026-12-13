package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// attached is a Web attached to the run folder dir as attach attaches it:
// the test feeds it the run's events, and keeps the replies it appends.
type attached struct {
	w   *Web
	dir string

	mu      sync.Mutex
	replies []map[string]any
	// refuse, when set, is what appending a reply fails with.
	refuse error
}

func attachTo(t *testing.T, dir string) *attached {
	t.Helper()
	w := New("127.0.0.1:1", "test", nil)
	// The logs are read by Sync alone, so a test says when.
	w.tailEvery = time.Hour
	a := &attached{w: w, dir: dir}
	w.Attached(func(b []byte) error {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.refuse != nil {
			return a.refuse
		}
		var r map[string]any
		if err := json.Unmarshal(b, &r); err != nil {
			t.Errorf("a reply that is not JSON: %s", b)
		}
		a.replies = append(a.replies, r)
		return nil
	}, content.Open(dir))
	t.Cleanup(func() {
		w.flushWait = 0
		w.Left("the test ended")
	})
	return a
}

// feed hands the Web each event, as attach hands it a line of events.jsonl.
func (a *attached) feed(t *testing.T, evs ...any) {
	t.Helper()
	for _, ev := range evs {
		raw, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		line, err := events.Decode(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		a.w.Event(raw, line, nil)
	}
}

// reply waits for the n-th reply the Web appended, from 1.
func (a *attached) reply(t *testing.T, n int) map[string]any {
	t.Helper()
	var r map[string]any
	waitfor.WaitFor(t, "the page's reply", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		if len(a.replies) >= n {
			r = a.replies[n-1]
			return true
		}
		return false
	})
	return r
}

func (a *attached) replied() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.replies)
}

// page is a page following the Web's events, as serveEvents adds one.
func (a *attached) page() *client {
	c := &client{ch: make(chan []byte, 1000)}
	a.w.mu.Lock()
	a.w.clients[c] = true
	a.w.mu.Unlock()
	return c
}

// heard is every message the page got so far.
func heard(t *testing.T, c *client) []message {
	t.Helper()
	var out []message
	for {
		select {
		case b := <-c.ch:
			var m message
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			out = append(out, m)
		default:
			return out
		}
	}
}

// snapshot is the snapshot a page that connects now gets, as JSON.
func (a *attached) snapshot(t *testing.T) map[string]any {
	t.Helper()
	a.w.mu.Lock()
	b := marshal(a.w.snapshot())
	a.w.mu.Unlock()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// steps are the snapshot's steps by name.
func steps(snap map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	list, _ := snap["steps"].([]any)
	for _, s := range list {
		s := s.(map[string]any)
		out[s["name"].(string)] = s
	}
	return out
}

// posted is the answer to a post to sub of the page's own origin.
type posted struct {
	code int
	body map[string]any
}

// post posts the reply kind, with the fields of body, to reply as the page
// does, and returns at once: the channel carries the answer once the Web
// gives it. kind is answer, control, signal, title, or what an operator reply asks: ask,
// reflect or stop.
func (a *attached) post(kind, body string, edit func(*http.Request)) <-chan posted {
	out := make(chan posted, 1)
	go func() {
		rec := postTo(a.w, "reply", replyBody(kind, body), edit)
		var m map[string]any
		json.Unmarshal(rec.Body.Bytes(), &m)
		out <- posted{rec.Code, m}
	}()
	return out
}

// replyBody is body, a JSON object, with the fields that name the reply
// kind.
func replyBody(kind, body string) string {
	named := `"reply":"` + kind + `"`
	if kind != replyAnswer && kind != replyControl && kind != replyTitle && kind != replySignal {
		named = `"reply":"operator","operator":"` + kind + `"`
	}
	if rest := strings.TrimPrefix(strings.TrimSpace(body), "{"); strings.TrimSpace(rest) != "}" {
		return "{" + named + "," + rest
	}
	return "{" + named + "}"
}

func postTo(w *Web, sub, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/test/"+sub, strings.NewReader(body))
	req.Host = "127.0.0.1:1"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:1")
	if edit != nil {
		edit(req)
	}
	w.Handler().ServeHTTP(rec, req)
	return rec
}

// answer waits for the answer a post gets.
func answer(t *testing.T, ch <-chan posted) posted {
	t.Helper()
	select {
	case p := <-ch:
		return p
	case <-time.After(30 * time.Second):
		t.Fatal("the post got no answer")
		return posted{}
	}
}

func ptr[T any](v T) *T { return &v }
