package web

import (
	"bufio"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/web/simple"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func getPath(w *Web, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test/"+path, nil)
	req.Host = "127.0.0.1:1"
	w.Handler().ServeHTTP(rec, req)
	return rec
}

func feedQuestion(t *testing.T, a *attached) {
	t.Helper()
	started := time.Now()
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Controls: true},
		events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "build", Kind: "shell", Description: "Builds it."},
			{Step: "ask", Kind: "agent", Description: "Asks a person.", Needs: []string{"build"}}}},
		events.Step{Event: "step", Step: "build", Status: "passed", Loops: 1, Started: &started, Finished: &started},
		events.Step{Event: "step", Step: "ask", Status: "running", Loops: 1, Started: &started},
		events.Question{Event: "question", ID: "q1", Step: "ask", Ask: "Go on?", Choices: []string{"yes", "no"}})
}

// The page's address serves the Simple page, drawn whole on the server,
// or with ExpertFirst the Expert page; each has its own address too,
// simple and expert, whatever comes first.
func TestThePageAddressServesTheFirstPage(t *testing.T) {
	const simple, expert = "<b>ask</b> <span>is asking you</span>", `data-el="run-bar"`
	a := attachTo(t, t.TempDir())
	feedQuestion(t, a)
	if err := a.w.Begin(Page{}); err != nil {
		t.Fatal(err)
	}
	page := getPath(a.w, "")
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, simple) || !strings.Contains(body, `<section id="requests"`) || strings.Contains(body, `data-id="q1"`) ||
		!strings.Contains(page.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("the Simple page: %d %.400s", page.Code, body)
	}
	for at, want := range map[string]string{"simple": simple, "expert": expert, "simple?pin=x": simple, "?open=now": simple} {
		if got := getPath(a.w, at); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), want) {
			t.Errorf("%s: %d, without %s", at, got.Code, want)
		}
	}
	// The answer goes through the reply route, which the Expert page's
	// scripts post to on either page.
	got := a.post("answer", `{"id":"q1","action":"no"}`, nil)
	r := a.reply(t, 1)
	a.feed(t, events.Closed{Event: "closed", ID: "q1", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusOK || r["action"] != "no" {
		t.Errorf("the answer: %d %v, reply %v", p.code, p.body, r)
	}

	first := attachTo(t, t.TempDir())
	feedQuestion(t, first)
	if err := first.w.Begin(Page{ExpertFirst: true}); err != nil {
		t.Fatal(err)
	}
	for at, want := range map[string]string{"": expert, "expert": expert, "simple": simple} {
		if got := getPath(first.w, at); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), want) {
			t.Errorf("with the Expert page first, %q: %d, without %s", at, got.Code, want)
		}
	}
	if code := getPath(first.w, "nowhere").Code; code != http.StatusNotFound {
		t.Errorf("an unknown address answers %d", code)
	}
}

// Each page's selector of the views links to the other page's own
// address, once, before the Theme button, which it reaches from every
// address the page has, whichever page comes first.
func TestEachPageSwitchesToTheOther(t *testing.T) {
	links := map[string]string{"expert": `<a href="simple" data-to="simple"`, "simple": `<a href="expert#overview~line" data-to="expert"`}
	for _, expertFirst := range []bool{false, true} {
		a := attachTo(t, t.TempDir())
		feedQuestion(t, a)
		if err := a.w.Begin(Page{ExpertFirst: expertFirst}); err != nil {
			t.Fatal(err)
		}
		shown := map[string]string{"": "simple", "simple": "simple", "simple?pin=x": "simple", "expert": "expert", "expert?node=x": "expert"}
		if expertFirst {
			shown[""] = "expert"
		}
		for at, page := range shown {
			body := getPath(a.w, at).Body.String()
			link := links[page]
			if n := strings.Count(body, link); n != 1 {
				t.Fatalf("expert first %v: %q has %d links to the other page", expertFirst, at, n)
			}
			if button := strings.Index(body, `id="theme-open"`); button < 0 || strings.Index(body, link) > button {
				t.Errorf("expert first %v: on %q the selector comes after the Theme button", expertFirst, at)
			}
			other := map[string]string{"simple": "expert", "expert": "simple"}[page]
			from, err := url.Parse("/test/" + at)
			if err != nil {
				t.Fatal(err)
			}
			to := from.ResolveReference(&url.URL{Path: other}).Path
			if to != "/test/"+other {
				t.Errorf("expert first %v: the selector on %q goes to %s", expertFirst, at, to)
			}
		}
	}
}

// The view stream sends every part first, then the parts a change
// redraws, as HTML the server rendered.
func TestTheViewStreamSendsTheRedrawnParts(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.w.flushWait = 0
	if err := a.w.Begin(Page{}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.w.Handler())
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/test/view", nil)
	req.Host = "127.0.0.1:1"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	updates := make(chan simple.Update, 10)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var u simple.Update
				if json.Unmarshal([]byte(data), &u) == nil {
					updates <- u
				}
			}
		}
		close(updates)
	}()
	next := func(what string) simple.Update {
		t.Helper()
		select {
		case u, ok := <-updates:
			if !ok {
				t.Fatalf("the stream ended before %s", what)
			}
			return u
		case <-time.After(30 * time.Second):
			t.Fatalf("no update with %s", what)
		}
		return simple.Update{}
	}
	if first := next("every part"); len(first.Parts) != len(simple.Parts) {
		t.Errorf("the first update has %d parts", len(first.Parts))
	}
	feedQuestion(t, a)
	for {
		u := next("the question")
		if u.Needs == 1 {
			if u.Title != "Needs you · demo" || !strings.Contains(u.Parts["now"], "is asking you") || u.Asking == "" {
				t.Errorf("the update %+v", u)
			}
			break
		}
	}
}

// A page that names the parts it draws, as the Expert page draws the
// header's inputs and status bar, gets only those.
func TestTheViewStreamSendsOnlyThePartsNamed(t *testing.T) {
	a := attachTo(t, t.TempDir())
	feedQuestion(t, a)
	if err := a.w.Begin(Page{ExpertFirst: true}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.w.Handler())
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/test/view?parts=inputs,now", nil)
	req.Host = "127.0.0.1:1"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var u simple.Update
		if err := json.Unmarshal([]byte(data), &u); err != nil {
			t.Fatal(err)
		}
		if len(u.Parts) != 2 || !strings.Contains(u.Parts["now"], "is asking you") {
			t.Errorf("the first update has the parts %v", slices.Collect(maps.Keys(u.Parts)))
		}
		return
	}
	t.Fatalf("the stream sent nothing: %v", sc.Err())
}

// The Gen view, simple?view=gen, is offered and served only for a run
// with an operator while the flag features.gen is on, live and once it
// ended, as runs status --web opens it. With the flag off, or for a run
// with no operator, no page names it, even for a run that recorded a
// report, and its address sends the browser to the Simple page, keeping
// open.
func TestGenIsServedOnlyForARunWithAnOperatorAndTheFlag(t *testing.T) {
	for _, flag := range []bool{true, false} {
		for _, op := range []bool{true, false} {
			for _, ended := range []bool{false, true} {
				a := attachTo(t, t.TempDir())
				started := time.Now()
				a.feed(t, events.Run{Event: "run", State: events.RunRunning, Controls: true, Operator: op},
					events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "build", Kind: "shell"}}},
					events.Step{Event: "step", Step: "build", Status: "running", Loops: 1, Started: &started})
				if op {
					a.feed(t, events.Operator{Event: "operator", Kind: "report", Text: "Working", Report: json.RawMessage(`{"v":1,"title":"Working","body":[]}`)})
				}
				if ended {
					a.feed(t, events.Step{Event: "step", Step: "build", Status: "passed", Loops: 1, Started: &started, Finished: &started},
						events.Run{Event: "run", State: events.RunDone}, events.Done{Event: "done", Exit: 0})
				}
				if err := a.w.Begin(Page{Gen: flag}); err != nil {
					t.Fatal(err)
				}
				gen := getPath(a.w, simple.GenURL+"&open=now")
				body := getPath(a.w, "simple").Body.String()
				offered := strings.Contains(body, `data-to="gen"`)
				want := op && flag
				switch {
				case want && (gen.Code != http.StatusOK || !strings.Contains(gen.Body.String(), `data-view="gen"`) || !strings.Contains(gen.Body.String(), `aria-current="page" title="The operator's progress report on this run">Gen</a>`)):
					t.Errorf("flag %v, operator, ended %v: the Gen view answers %d %.300s", flag, ended, gen.Code, gen.Body.String())
				case want && !offered:
					t.Errorf("flag %v, operator, ended %v: the Simple page offers no Gen", flag, ended)
				case !want && (gen.Code != http.StatusFound || !strings.HasSuffix(gen.Header().Get("Location"), "/simple?open=now")):
					t.Errorf("flag %v, operator %v, ended %v: the Gen view answers %d to %q", flag, op, ended, gen.Code, gen.Header().Get("Location"))
				case !want && offered:
					t.Errorf("flag %v, operator %v, ended %v: the Simple page offers Gen", flag, op, ended)
				}
			}
		}
	}
}
