package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// servedPage is the Expert page w serves after Begin.
func servedPage(t *testing.T, w *Web) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test/expert", nil)
	req.Host = "127.0.0.1:1"
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET the page: %d %s", rec.Code, rec.Body)
	}
	page, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// The Expert page is drawn with no looprail file: its scripts draw the
// looprail from the design event.
func TestWebServesTheLivePage(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	if err := w.Begin(Page{}); err != nil {
		t.Fatal(err)
	}
	page := servedPage(t, w)
	want, err := render.LiveServed("")
	if err != nil || !bytes.Equal(page, withTheme(want, defaultTheme)) {
		t.Fatalf("served page differs from live render, with the default look on <html>: %v", err)
	}
	for _, want := range []string{"Served by looprail run --web", `id="runbar"`, "EventSource"} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("the page has no %q", want)
		}
	}
}

// The design event reaches the page as it came, in the snapshot and as a
// design message, with the home's kind limits.
func TestThePageGetsTheDesign(t *testing.T) {
	a := attachTo(t, t.TempDir())
	if err := a.w.Begin(Page{Kinds: map[string]int{"agent": 3}}); err != nil {
		t.Fatal(err)
	}
	page := a.page()
	design := events.Design{Event: "design", Looprail: "ship", Path: "/w/ship.toml", Steps: []events.DesignStep{
		{Step: "code", Kind: "agent", Brief: "/w/briefs/code.md"}, {Step: "docs", Kind: "looprail", Needs: []string{"code"}, Runs: &events.DesignRuns{Looprail: "docs", Path: "/w/docs.toml"}},
		{Step: "docs/write", Kind: "shell"},
	}}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning}, design)
	var got *events.Design
	for _, m := range heard(t, page) {
		if m.Type == "design" {
			got = m.Design
		}
	}
	if got == nil || got.Looprail != "ship" || len(got.Steps) != 3 || got.Steps[1].Runs.Path != "/w/docs.toml" {
		t.Fatalf("the design message %+v", got)
	}
	snap := a.snapshot(t)
	d, _ := snap["design"].(map[string]any)
	if d == nil || d["looprail"] != "ship" || len(d["steps"].([]any)) != 3 {
		t.Errorf("the snapshot's design %v", snap["design"])
	}
	if k, _ := snap["kinds"].(map[string]any); k["agent"] != float64(3) {
		t.Errorf("the snapshot's kind limits %v", snap["kinds"])
	}
	if run := snap["run"].(map[string]any); run["loop"] != "ship" {
		t.Errorf("the run is not named by its design: %v", run)
	}
}

// The page takes the run's root from the Project the run's record names,
// not the folder this process is in, once the record is written.
func TestThePageTakesItsRootFromTheRecord(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	if err := a.w.Begin(Page{}); err != nil {
		t.Fatal(err)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir})
	if run := a.snapshot(t)["run"].(map[string]any); run["root"] != nil {
		t.Errorf("a run with no record yet has the root %v", run["root"])
	}
	project := filepath.Join(t.TempDir(), "elsewhere")
	rec, err := json.Marshal(rundir.State{Looprail: "ship", Project: project, Started: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), rec, 0o644); err != nil {
		t.Fatal(err)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir})
	if run := a.snapshot(t)["run"].(map[string]any); run["root"] != project {
		t.Errorf("the run's root is %v, not the Project its record names, %s", run["root"], project)
	}
}

// A brief the design names is read from content, and any other file is
// refused.
func TestContentReadsABriefTheDesignNames(t *testing.T) {
	dir := t.TempDir()
	brief := filepath.Join(dir, "code.md")
	if err := os.WriteFile(brief, []byte("Write {{ inputs.task }}.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "secret.md")
	if err := os.WriteFile(other, []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := attachTo(t, dir)
	a.feed(t, events.Design{Event: "design", Looprail: "ship", Path: filepath.Join(dir, "ship.toml"), Steps: []events.DesignStep{{Step: "code", Kind: "agent", Brief: brief}}})
	rec := get(a.w, "content?of=brief&path="+brief, "127.0.0.1:1")
	var r contentReply
	json.Unmarshal(rec.Body.Bytes(), &r)
	if rec.Code != http.StatusOK || r.Brief == nil || *r.Brief != "Write {{ inputs.task }}.\n" {
		t.Errorf("the brief: %d %s", rec.Code, rec.Body)
	}
	if rec := get(a.w, "content?of=brief&path="+other, "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Errorf("a file the design names as no brief: %d %s", rec.Code, rec.Body)
	}
}

// A shell step's output.log is read whole from content, once its step
// passed as while it runs.
func TestContentReadsAStepsOutput(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "steps", "lint", "1")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "output.log"), []byte("lint ok\nno findings\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := attachTo(t, dir)
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir},
		events.Step{Event: "step", Step: "lint", Status: "passed", Loops: 1, OutputLog: "steps/lint/1/output.log"})
	rec := get(a.w, "content?of=output&step=lint", "127.0.0.1:1")
	var r contentReply
	json.Unmarshal(rec.Body.Bytes(), &r)
	if rec.Code != http.StatusOK || r.Output != "lint ok\nno findings\n" {
		t.Errorf("the output: %d %s", rec.Code, rec.Body)
	}
	if rec := get(a.w, "content?of=output&step=vet", "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Errorf("a step with no output.log: %d", rec.Code)
	}
}
