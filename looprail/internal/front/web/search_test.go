package web

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
)

// recordText is the text of the i-th of the records loggedRun writes: every
// fifth a command of the code step, the rest lines of the run itself.
func recordText(i int) string {
	if i%5 == 0 {
		return fmt.Sprintf("cmd %d", i)
	}
	return fmt.Sprintf("line %d", i)
}

// loggedRun is a Web whose run folder holds n records, each of which the
// log handed to Record as it wrote it, as the run does.
func loggedRun(t *testing.T, n int) *Web {
	t.Helper()
	dir := t.TempDir()
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	w.Located(dir)
	l, err := logs.Open(dir, w.Record)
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
	return w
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
	rec := get(w, "search?"+query.Encode(), "127.0.0.1:1")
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
		if rec := get(w, "search?"+q, "127.0.0.1:1"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
	for _, q := range []string{"item=x", "loop=y"} {
		if rec := get(w, "search/events?"+q, "127.0.0.1:1"); rec.Code != http.StatusBadRequest {
			t.Errorf("search/events?%s: %d %s", q, rec.Code, rec.Body)
		}
	}
}

func TestSearchBeforeTheRunFolderIsKnownIsEmpty(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	rec := get(w, "search", "127.0.0.1:1")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"records":[],"before":"","after":""}` {
		t.Fatalf("search: %d %s", rec.Code, rec.Body)
	}
}

func TestSearchRefusesAWrongTokenAndAForeignHost(t *testing.T) {
	w := loggedRun(t, 3)
	for _, path := range []string{"search", "search/events"} {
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
	}
}

func TestAFollowedSearchGetsTheNewRecordsItMatches(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	w := New(render.Classic, ln.Addr().String(), "test", nil)
	srv := httptest.NewUnstartedServer(w.Handler())
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/test/search/events?" + url.Values{"step": {"code"}, "q": {"fail"}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("follow: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	w.Record(logs.Record{V: 1, Seq: 1, Source: logs.SourceShell, Kind: logs.KindCall, Step: "plan", Text: "it failed"})
	w.Record(logs.Record{V: 1, Seq: 2, Source: logs.SourceShell, Kind: logs.KindCall, Step: "code", Text: "all good"})
	w.Record(logs.Record{V: 1, Seq: 3, Source: logs.SourceShell, Kind: logs.KindResult, Step: "code", Text: "FAILED: exit 1"})
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var m message
		if err := json.Unmarshal([]byte(data), &m); err != nil {
			t.Fatal(err)
		}
		if m.Type != "record" || m.Record == nil || m.Record.Seq != 3 || m.Record.ID == "" {
			t.Fatalf("the first event the search got: %s", data)
		}
		return
	}
	t.Fatalf("the stream ended: %v", sc.Err())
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
// step and a for_each item, and hands each record to one Web as the run
// does, through the looprail step's prefix, and to another as status --web2
// does, from a Follower.
func TestARecordHasOneIDOnEveryRoute(t *testing.T) {
	dir := t.TempDir()
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	w.Located(dir)
	events := &client{ch: make(chan []byte, 100)}
	w.clients[events] = true
	prefixed := func(prefix string) func(logs.Record) {
		return func(r logs.Record) {
			if r.Step == "" {
				r.Step = strings.TrimSuffix(prefix, "/")
			} else {
				r.Step = prefix + r.Step
			}
			w.Record(r)
		}
	}
	write := func(sub, prefix, step string, item *int) {
		observe := w.Record
		if prefix != "" {
			observe = prefixed(prefix)
		}
		l, err := logs.Open(filepath.Join(dir, filepath.FromSlash(sub)), observe)
		if err != nil {
			t.Fatal(err)
		}
		l.Run(nil).Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStep, Text: sub + " run"})
		l.Step(step, 0, item, nil).Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: sub + " " + step})
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	three := 3
	write("", "", "code", nil)
	write("steps/sub/0/run", "sub/", "inner", nil)
	write("steps/sub/1/run", "sub/", "inner", nil)
	write("steps/each/0/items/2/run", "each[2]/", "probe", &three)

	routes := map[string]map[string]string{"snapshot": {}, "event": {}, "search": {}, "follower": {}}
	for _, r := range w.snapshot().Records {
		routes["snapshot"][r.Text] = r.ID
	}
	for len(events.ch) > 0 {
		var m message
		if err := json.Unmarshal(<-events.ch, &m); err != nil {
			t.Fatal(err)
		}
		routes["event"][m.Record.Text] = m.Record.ID
	}
	page := search(t, w, url.Values{"limit": {"1000"}})
	for _, r := range page.Records {
		routes["search"][r.Text] = r.ID
	}
	recs, err := logs.NewFollower(dir).Read()
	if err != nil {
		t.Fatal(err)
	}
	fw := New(render.Classic, "127.0.0.1:1", "test", nil)
	for _, r := range recs {
		fw.Record(r)
	}
	for _, r := range fw.snapshot().Records {
		routes["follower"][r.Text] = r.ID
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
