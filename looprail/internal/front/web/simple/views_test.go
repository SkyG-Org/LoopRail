package simple

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The views part is the selector of the run's views, Simple marked, then
// Expert, which opens the Expert page's Line, and Setup; State only once
// the run's design says the run, or a looprail it runs, keeps state, also
// when the design comes after the page drew, with the count of the
// changes of every state the run keeps.
func TestTheViewsPartOffersStateOnceTheRunKeepsIt(t *testing.T) {
	r := replayRun(t, "single_ticket", atLine(smoothAt))
	views := func() string {
		t.Helper()
		return partsOf(t, r)["views"]
	}
	got := views()
	for _, want := range []string{
		`<nav class="pageswitch" data-el="view-selector" aria-label="Views of the run" data-view="overview">`,
		`<a href="simple" data-to="simple" aria-current="page" title="The Simple page of this run">Simple</a>`,
		`<a href="expert#overview~line" data-to="expert"`, `>Expert</a>`,
		`<a href="expert#overview~setup" data-to="setup"`, `>Setup</a></nav>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the views part has no %s: %s", want, got)
		}
	}
	if strings.Contains(got, `data-to="state"`) || strings.Contains(got, ">Line<") {
		t.Errorf("a run that keeps no state has a State entry, or one named Line: %s", got)
	}

	d := *r.run.Design
	d.State = []events.DesignState{{Name: "phase", Default: "plan"}}
	r.run.Apply(&d)
	const state = `<a href="expert#overview~state" data-to="state" aria-label="State, 0 changes"`
	if got := views(); !strings.Contains(got, state) || !strings.Contains(got, `State<span class="stcount">0</span></a></nav>`) {
		t.Errorf("a design that comes late with state draws no State entry: %s", got)
	}
	r.run.Apply(&events.State{Event: "state", Values: map[string]any{"phase": "plan"}})
	for i, phase := range []string{"build", "merge"} {
		r.run.Apply(&events.State{Event: "state", Values: map[string]any{"phase": phase}, Change: &events.StateChange{Step: "plan", Loop: 1, Op: "set", Name: "phase", At: r.now}})
		r.run.Apply(&events.State{Event: "state", Run: "ticket/", LoopPath: "ticket@1", Values: map[string]any{"n": i}, Change: &events.StateChange{Step: "ticket/work", Loop: 1, Op: "set", Name: "n", At: r.now}})
	}
	if got := views(); !strings.Contains(got, `aria-label="State, 4 changes"`) || !strings.Contains(got, `<span class="stcount">4</span>`) {
		t.Errorf("four changes across two states count as: %s", got)
	}

	d = *r.run.Design
	d.State = nil
	d.Steps = append([]events.DesignStep{{Step: "ticket", Runs: &events.DesignRuns{Looprail: "ticket", Path: "ticket.toml", State: []events.DesignState{{Name: "n"}}}}}, d.Steps...)
	r.run.Apply(&d)
	if got := views(); !strings.Contains(got, `data-to="state"`) {
		t.Errorf("a run whose looprail step's looprail keeps state has no State entry: %s", got)
	}
}

// From the Simple page, one press on Setup, or on State, opens the Expert
// page at that view, whose selector shows the same entries, as the Simple
// page's changes draw them, with that one marked, and whose tab names the
// view. The two pages are served under one address, as run --web serves
// them, and the Expert page's run is faked by render's live-prelude.js.
func TestSetupAndStateFromTheSimplePageOpenTheExpertPage(t *testing.T) {
	browsertest.Chromium(t)
	r := replayRun(t, "single_ticket", atLine(smoothAt))
	d := *r.run.Design
	d.State = []events.DesignState{{Name: "phase", Default: "plan"}}
	r.run.Apply(&d)
	v := r.view(Input{Gen: true})
	simple, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	u, err := UpdateOf(v)
	if err != nil {
		t.Fatal(err)
	}
	expert, err := render.LiveServed("")
	if err != nil {
		t.Fatal(err)
	}
	prelude, err := os.ReadFile(filepath.Join("..", "..", "render", "testdata", "live-prelude.js"))
	if err != nil {
		t.Fatal(err)
	}
	design, err := json.Marshal(r.run.Design)
	if err != nil {
		t.Fatal(err)
	}
	views, err := json.Marshal(u.Parts["views"])
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ to, title string }{{"setup", "Setup"}, {"state", "State"}} {
		t.Run(c.to, func(t *testing.T) {
			press := `<script>window.EventSource = class { constructor(u) { this.url = u; } close() {} };
document.addEventListener('DOMContentLoaded', function () { setTimeout(function () {
  document.querySelector('header.top .pageswitch a[data-to="` + c.to + `"]').click();
}, 50); });</script>`
			check := `<script>window.testDesign = ` + string(design) + `; window.testBriefs = {};</script><script>` + string(prelude) + `</script><script>
document.addEventListener('DOMContentLoaded', async function () {
  await until(() => document.body.dataset.mode === '` + c.to + `', 'the ` + c.title + ` view, not ' + document.body.dataset.mode);
  check(location.pathname === '/run/expert' && location.hash === '#overview~` + c.to + `', 'the press opened ' + location.href);
  await sendParts({ views: ` + string(views) + ` });
  const nav = $('header.top .pageswitch');
  check($$('a', nav).map(a => a.firstChild.textContent).join() === 'Gen,Simple,Expert,Setup,State', 'the selector is ' + nav.outerHTML);
  check($$('a[aria-current]', nav).map(a => a.dataset.to).join() === '` + c.to + `', 'the selector marks ' + nav.outerHTML);
  check(document.title.startsWith('` + c.title + ` - '), 'the tab says ' + document.title);
  pass();
});</script>`
			mux := http.NewServeMux()
			serve := func(page []byte, head string) http.HandlerFunc {
				return func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.Write([]byte(strings.Replace(string(page), "<head>", "<head>"+head, 1)))
				}
			}
			// The pages load in a frame of a page that waits for the Expert
			// page's checks, since a tab that loads another page stops the
			// virtual time the checks run in.
			frame := []byte(`<!DOCTYPE html><html><head></head><body><iframe src="simple" width="1180" height="880"></iframe><script>
setInterval(function () {
  var b = document.querySelector('iframe').contentDocument.body;
  if (b && b.dataset.failure) document.body.dataset.failure = b.dataset.failure;
  else if (b && b.dataset.test) document.body.dataset.test = b.dataset.test;
}, 20);</script></body></html>`)
			mux.Handle("/run/", serve(frame, ""))
			mux.Handle("/run/simple", serve(simple, press))
			mux.Handle("/run/expert", serve(expert, check))
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			browsertest.Browse(t, 6*time.Second, "1200,900", srv.URL+"/run/")
		})
	}
}
