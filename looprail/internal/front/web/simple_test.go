package web

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web2"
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

// With Simple, the page's address serves the simple page, drawn whole on
// the server, with the page of --web beside it at expert; without, the
// routes are --web's alone.
func TestTheSimplePageIsServedBesideTheExpertOne(t *testing.T) {
	a := attachTo(t, t.TempDir())
	feedQuestion(t, a)
	if err := a.w.Begin(Page{Simple: true}); err != nil {
		t.Fatal(err)
	}
	page := getPath(a.w, "")
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, "<b>ask</b> <span>is asking you</span>") || !strings.Contains(body, `data-id="q1"`) ||
		!strings.Contains(page.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("the simple page: %d %.400s", page.Code, body)
	}
	if expert := getPath(a.w, "expert"); expert.Code != http.StatusOK || !strings.Contains(expert.Body.String(), `data-el="run-bar"`) {
		t.Errorf("the expert page: %d", expert.Code)
	}
	if pinned := getPath(a.w, "?pin=x&q=q1"); pinned.Code != http.StatusOK {
		t.Errorf("a pinned page: %d", pinned.Code)
	}
	// The answer goes through the reply route, as the expert page's does.
	got := a.post("answer", `{"id":"q1","action":"no"}`, nil)
	r := a.reply(t, 1)
	a.feed(t, events.Closed{Event: "closed", ID: "q1", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusOK || r["action"] != "no" {
		t.Errorf("the answer: %d %v, reply %v", p.code, p.body, r)
	}

	plain := attachTo(t, t.TempDir())
	if err := plain.w.Begin(Page{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(getPath(plain.w, "").Body.String(), `data-el="run-bar"`) {
		t.Error("without Simple, the page is not the --web one")
	}
	for _, sub := range []string{"expert", "view"} {
		if code := getPath(plain.w, sub).Code; code != http.StatusNotFound {
			t.Errorf("without Simple, %s answers %d", sub, code)
		}
	}
}

// Under Simple, the expert page's header links back to the simple page
// once, before the theme toggle, from expert and from a node of it; the
// --web page has no such link.
func TestTheExpertPageSwitchesBackToTheSimpleOne(t *testing.T) {
	const link = `<a class="simple-switch" data-el="simple-switch" href="./"`
	a := attachTo(t, t.TempDir())
	feedQuestion(t, a)
	if err := a.w.Begin(Page{Simple: true}); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"expert", "expert?node=x"} {
		body := getPath(a.w, at).Body.String()
		if n := strings.Count(body, `data-el="simple-switch"`); n != 1 || !strings.Contains(body, link) {
			t.Fatalf("%s has %d switches to the simple page", at, n)
		}
		if strings.Index(body, link) > strings.Index(body, `id="theme-toggle"`) {
			t.Errorf("on %s the switch comes after the theme toggle", at)
		}
		from, err := url.Parse("/test/" + at)
		if err != nil {
			t.Fatal(err)
		}
		to := from.ResolveReference(&url.URL{Path: "./"}).Path
		if got := getPath(a.w, strings.TrimPrefix(to, "/test/")).Body.String(); to != "/test/" || !strings.Contains(got, "<b>ask</b> <span>is asking you</span>") {
			t.Errorf("following the switch from %s goes to %s, not the simple page", at, to)
		}
	}

	plain := attachTo(t, t.TempDir())
	if err := plain.w.Begin(Page{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(getPath(plain.w, "").Body.String(), "simple-switch") {
		t.Error("the --web page links to a simple page")
	}
}

// The view stream sends every part first, then the parts a change
// redraws, as HTML the server rendered.
func TestTheViewStreamSendsTheRedrawnParts(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.w.flushWait = 0
	if err := a.w.Begin(Page{Simple: true}); err != nil {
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
	updates := make(chan web2.Update, 10)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var u web2.Update
				if json.Unmarshal([]byte(data), &u) == nil {
					updates <- u
				}
			}
		}
		close(updates)
	}()
	next := func(what string) web2.Update {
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
		return web2.Update{}
	}
	if first := next("every part"); len(first.Parts) != len(web2.Parts) {
		t.Errorf("the first update has %d parts", len(first.Parts))
	}
	feedQuestion(t, a)
	for {
		u := next("the question")
		if strings.Contains(u.Parts["ask"], `data-id="q1"`) {
			if u.Needs != 1 || u.Title != "Needs you · demo" || !strings.Contains(u.Parts["now"], "is asking you") {
				t.Errorf("the update %+v", u)
			}
			break
		}
	}
}
