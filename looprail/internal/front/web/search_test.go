package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// recordText is the text of the i-th of the records loggedRun writes: every
// fifth a command of the code step, the rest lines of the run itself.
func recordText(i int) string {
	if i%5 == 0 {
		return fmt.Sprintf("cmd %d", i)
	}
	return fmt.Sprintf("line %d", i)
}

// loggedRun is a Web attached to a run folder that holds n records, which
// it read from the folder's logs.
func loggedRun(t *testing.T, n int) *Web {
	t.Helper()
	dir := t.TempDir()
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	run, code := l.Run(nil), l.Step("code", 0, nil, nil)
	for i := range n {
		if i%5 == 0 {
			code.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: recordText(i)})
			continue
		}
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStep, Step: "plan", Text: recordText(i)})
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	a := attachTo(t, dir)
	a.w.Sync()
	return a.w
}

// get is the answer to GET path, under the token, on w.
func get(w *Web, path, host string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test/"+path, nil)
	req.Host = host
	w.Handler().ServeHTTP(rec, req)
	return rec
}

func search(t *testing.T, w *Web, query url.Values) searchPage {
	t.Helper()
	rec := get(w, "content?of=search&"+query.Encode(), "127.0.0.1:1")
	if rec.Code != http.StatusOK {
		t.Fatalf("search %v: %d %s", query, rec.Code, rec.Body)
	}
	var page searchPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func texts(recs []record) []string {
	var out []string
	for _, r := range recs {
		out = append(out, r.Text)
	}
	return out
}

// newestFirst is the texts of the records loggedRun wrote that keep picks,
// newest first.
func newestFirst(n int, keep func(i int) bool) []string {
	var out []string
	for i := n - 1; i >= 0; i-- {
		if keep(i) {
			out = append(out, recordText(i))
		}
	}
	return out
}

func TestSearchPagesThroughTheRunFolderNewestFirst(t *testing.T) {
	w := loggedRun(t, 25)
	first := search(t, w, url.Values{"limit": {"10"}})
	if want := newestFirst(25, func(i int) bool { return i >= 15 }); !slices.Equal(texts(first.Records), want) || first.Before == "" {
		t.Fatalf("first page %v before %q, want %v", texts(first.Records), first.Before, want)
	}
	var all []record
	query := url.Values{"limit": {"10"}}
	for {
		page := search(t, w, query)
		all = append(all, page.Records...)
		if page.Before == "" {
			break
		}
		query.Set("before", page.Before)
	}
	if want := newestFirst(25, func(int) bool { return true }); !slices.Equal(texts(all), want) {
		t.Fatalf("paged %v, want %v", texts(all), want)
	}
	if oldest := all[len(all)-1]; oldest.Text != recordText(0) {
		t.Errorf("the oldest record %q is not found", oldest.Text)
	}
}

func TestSearchFiltersOnTextStepSourceAndKind(t *testing.T) {
	w := loggedRun(t, 25)
	cmd := func(i int) bool { return i%5 == 0 }
	for _, c := range []struct {
		query url.Values
		want  []string
	}{
		{url.Values{"q": {"CMD"}}, newestFirst(25, cmd)},
		{url.Values{"q": {"line 1"}}, newestFirst(25, func(i int) bool { return !cmd(i) && (i == 1 || i/10 == 1) })},
		{url.Values{"step": {"code"}}, newestFirst(25, cmd)},
		{url.Values{"step": {"plan"}}, newestFirst(25, func(i int) bool { return !cmd(i) })},
		{url.Values{"source": {logs.SourceShell}}, newestFirst(25, cmd)},
		{url.Values{"kind": {logs.KindStep}}, newestFirst(25, func(i int) bool { return !cmd(i) })},
		{url.Values{"kind": {logs.KindStep}, "q": {"line 2"}}, newestFirst(25, func(i int) bool { return !cmd(i) && (i == 2 || i/10 == 2) })},
		{url.Values{"step": {"nothing"}}, nil},
		{url.Values{"source": {"shell,looprail"}}, newestFirst(25, func(int) bool { return true })},
		{url.Values{"source": {"!shell"}}, newestFirst(25, func(i int) bool { return !cmd(i) })},
		{url.Values{"kind": {"!step"}}, newestFirst(25, cmd)},
		{url.Values{"kind": {"!step,call"}}, nil},
		{url.Values{"kind": {"!step"}, "source": {"agent,shell"}, "q": {"cmd 2"}}, newestFirst(25, func(i int) bool { return i == 20 })},
		{url.Values{"loop": {"0"}, "step": {"code"}}, newestFirst(25, cmd)},
		{url.Values{"loop": {"1"}}, nil},
		{url.Values{"item": {"0"}}, nil},
	} {
		if got := texts(search(t, w, c.query).Records); !slices.Equal(got, c.want) {
			t.Errorf("%v: %v, want %v", c.query, got, c.want)
		}
	}
}

func TestSearchRefusesABadParameter(t *testing.T) {
	w := loggedRun(t, 3)
	page := search(t, w, url.Values{})
	newest, oldest := url.QueryEscape(page.Records[0].ID), url.QueryEscape(page.Records[2].ID)
	for _, q := range []string{
		"limit=0", "limit=x", "limit=100000", "before=nonsense!", "after=nonsense!", "around=nonsense!",
		"item=x", "loop=1.5", "count=yes", "before=" + newest + "&after=" + oldest, "around=" + newest + "&before=" + oldest,
	} {
		if rec := get(w, "content?of=search&"+q, "127.0.0.1:1"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
}

func TestSearchBeforeThePageAttachedIsEmpty(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	rec := get(w, "content?of=search", "127.0.0.1:1")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"records":[],"before":"","after":""}` {
		t.Fatalf("search: %d %s", rec.Code, rec.Body)
	}
}

func TestContentRefusesAWrongTokenAndAForeignHost(t *testing.T) {
	w := loggedRun(t, 3)
	path := "content?of=search"
	if rec := get(w, path, "evil.example:1"); rec.Code != http.StatusMisdirectedRequest {
		t.Errorf("%s from a foreign host: %d", path, rec.Code)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/0123456789abcdef/"+path, nil)
	req.Host = "127.0.0.1:1"
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("%s with a wrong token: %d", path, rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/test/"+path, nil)
	req.Host = "127.0.0.1:1"
	rec = httptest.NewRecorder()
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST %s: %d", path, rec.Code)
	}
	if rec := get(w, "content?of=nothing", "127.0.0.1:1"); rec.Code != http.StatusBadRequest {
		t.Errorf("content of nothing: %d", rec.Code)
	}
}

// The server answers the page, its events, reply and content, and no
// other route: those of an older page give 404.
func TestTheServerAnswersOnlyItsFourRoutes(t *testing.T) {
	w := loggedRun(t, 1)
	for _, gone := range []string{"answer", "control", "search", "search/events", "ask", "reflect", "note", "stop", "turn"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(method, "/test/"+gone, strings.NewReader("{}"))
			req.Host = "127.0.0.1:1"
			req.Header.Set("Content-Type", "application/json")
			w.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d, want 404", method, gone, rec.Code)
			}
		}
	}
	for path, method := range map[string]string{"reply": http.MethodGet, "content": http.MethodPost, "events": http.MethodPost, "": http.MethodPost} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/test/"+path, nil)
		req.Host = "127.0.0.1:1"
		w.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %q: %d, want 405", method, path, rec.Code)
		}
	}
}

// Every record the logs gain reaches the pages, which follow a search by
// the records they hear.
func TestEveryNewRecordReachesThePages(t *testing.T) {
	a := attachTo(t, t.TempDir())
	page := a.page()
	w := a.w
	w.mu.Lock()
	w.hearRecord(logs.Record{V: 1, Seq: 1, Source: logs.SourceShell, Kind: logs.KindCall, Step: "plan", Text: "it failed"})
	w.hearRecord(logs.Record{V: 1, Seq: 2, Source: logs.SourceShell, Kind: logs.KindResult, Step: "code", Text: "FAILED: exit 1"})
	w.mu.Unlock()
	var seqs []uint64
	for _, m := range heard(t, page) {
		if m.Type == "record" && m.Record != nil && m.Record.ID != "" {
			seqs = append(seqs, m.Record.Seq)
		}
	}
	if !slices.Equal(seqs, []uint64{1, 2}) {
		t.Errorf("the page heard the records %v", seqs)
	}
}

func TestSearchPagesBothWaysAroundARecordAndCounts(t *testing.T) {
	w := loggedRun(t, 25)
	all := search(t, w, url.Values{"limit": {"1000"}}).Records
	walked := []record{all[len(all)-1]}
	query := url.Values{"limit": {"7"}, "after": {walked[0].ID}}
	for range 100 {
		page := search(t, w, query)
		walked = append(page.Records, walked...)
		if page.After == "" {
			break
		}
		query.Set("after", page.After)
	}
	if want := newestFirst(25, func(int) bool { return true }); !slices.Equal(texts(walked), want) {
		t.Fatalf("walked newer %v, want %v", texts(walked), want)
	}

	around := search(t, w, url.Values{"limit": {"4"}, "around": {all[12].ID}})
	if want := []string{recordText(14), recordText(13), recordText(12), recordText(11)}; !slices.Equal(texts(around.Records), want) {
		t.Errorf("around %s: %v, want %v", all[12].Text, texts(around.Records), want)
	}
	if around.Before != around.Records[3].ID || around.After != around.Records[0].ID {
		t.Errorf("around: before %q, after %q", around.Before, around.After)
	}
	if around.Count != nil || around.Capped != nil {
		t.Errorf("a count it did not ask for: %v", around.Count)
	}

	counted := search(t, w, url.Values{"limit": {"2"}, "source": {logs.SourceShell}, "count": {"1"}, "before": {all[0].ID}})
	if counted.Count == nil || *counted.Count != 5 || counted.Capped == nil || *counted.Capped || len(counted.Records) != 2 {
		t.Errorf("counted %+v", counted)
	}
}

// TestARecordHasOneIDOnEveryRoute writes a run with two loops of a looprail
// step and a for_each item, and checks that the page's events, its
// snapshot, a search and a Follower of the folder name each record alike.
func TestARecordHasOneIDOnEveryRoute(t *testing.T) {
	dir := t.TempDir()
	write := func(sub, step string, item *int) {
		l, err := logs.Open(filepath.Join(dir, filepath.FromSlash(sub)), nil)
		if err != nil {
			t.Fatal(err)
		}
		l.Run(nil).Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStep, Text: sub + " run"})
		l.Step(step, 0, item, nil).Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: sub + " " + step})
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// The page connects before the logs are written: the tailer polls once
	// as it starts, and what it reads before the page connects the page
	// never hears.
	a := attachTo(t, dir)
	w := a.w
	events := a.page()
	three := 3
	write("", "code", nil)
	write("steps/sub/0/run", "inner", nil)
	write("steps/sub/1/run", "inner", nil)
	write("steps/each/0/items/2/run", "probe", &three)
	w.Sync()
	routes := map[string]map[string]string{"snapshot": {}, "event": {}, "search": {}, "follower": {}}
	w.mu.Lock()
	snap := w.snapshot()
	w.mu.Unlock()
	for _, r := range snap.Records {
		routes["snapshot"][r.Text] = r.ID
	}
	// The snapshot holds the last ten; these are fewer.
	for _, m := range heard(t, events) {
		if m.Type == "record" {
			routes["event"][m.Record.Text] = m.Record.ID
		}
	}
	page := search(t, w, url.Values{"limit": {"1000"}})
	for _, r := range page.Records {
		routes["search"][r.Text] = r.ID
	}
	recs, err := logs.NewFollower(dir).Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		routes["follower"][r.Text] = logs.ID(r)
	}
	if len(page.Records) != 8 {
		t.Fatalf("search found %v", texts(page.Records))
	}
	for name, ids := range routes {
		if !maps.Equal(ids, routes["search"]) {
			t.Errorf("the ids of the %s route %v, of a search %v", name, ids, routes["search"])
		}
	}

	var loops []record
	for _, r := range page.Records {
		if r.Step == "sub/inner" {
			loops = append(loops, r)
		}
	}
	if len(loops) != 2 || loops[0].Seq != loops[1].Seq || loops[0].ID == loops[1].ID {
		t.Errorf("the records of two loops %+v", loops)
	}
	if got := texts(search(t, w, url.Values{"item": {"3"}}).Records); !slices.Equal(got, []string{"steps/each/0/items/2/run probe"}) {
		t.Errorf("item 3: %v", got)
	}

	var files []string
	err = filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if strings.HasSuffix(p, ".jsonl") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for line := range bytes.Lines(data) {
			var keys map[string]any
			if err := json.Unmarshal(line, &keys); err != nil {
				t.Fatal(err)
			}
			if _, ok := keys["id"]; ok {
				t.Errorf("%s has a line with an id: %s", f, line)
			}
			lines++
		}
	}
	if lines != 8 {
		t.Errorf("read %d lines from %v", lines, files)
	}
}
