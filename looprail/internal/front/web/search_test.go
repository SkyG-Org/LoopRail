package web

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func texts(recs []logs.Record) []string {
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
	var all []logs.Record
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
	} {
		if got := texts(search(t, w, c.query).Records); !slices.Equal(got, c.want) {
			t.Errorf("%v: %v, want %v", c.query, got, c.want)
		}
	}
}

func TestSearchRefusesABadLimitOrCursor(t *testing.T) {
	w := loggedRun(t, 3)
	for _, q := range []string{"limit=0", "limit=x", "limit=100000", "before=nonsense!"} {
		if rec := get(w, "search?"+q, "127.0.0.1:1"); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
}

func TestSearchBeforeTheRunFolderIsKnownIsEmpty(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	rec := get(w, "search", "127.0.0.1:1")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"records":[],"before":""}` {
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
		if m.Type != "record" || m.Record == nil || m.Record.Seq != 3 {
			t.Fatalf("the first event the search got: %s", data)
		}
		return
	}
	t.Fatalf("the stream ended: %v", sc.Err())
}
