package rundir

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// holdRunLock holds RunLock in dir as a runner does, until release.
func holdRunLock(t *testing.T, dir string) (release func()) {
	t.Helper()
	lock, err := Hold(dir, RunLock)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordPID(lock); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Close() })
	return func() { lock.Close() }
}

type readResult struct {
	lines []string
	err   error
}

// readAllEvents reads the events of dir until the reader ends by itself,
// polling when poll is set, as where there is no inotify.
func readAllEvents(ctx context.Context, dir string, poll bool) <-chan readResult {
	out := make(chan readResult, 1)
	r := ReadEvents(dir, func() bool { return Owned(dir) })
	if poll {
		r.wake.close()
		r.wake = pollWaker()
	}
	go func() {
		defer r.Close()
		var res readResult
		for {
			line, err := r.Next(ctx)
			if err != nil {
				if !errors.Is(err, io.EOF) {
					res.err = err
				}
				out <- res
				return
			}
			res.lines = append(res.lines, string(line))
		}
	}()
	return out
}

func event(i int) string { return fmt.Sprintf(`{"n":%d}`, i) }

func writeEvents(t *testing.T, w *EventsWriter, from, to int) []string {
	t.Helper()
	var want []string
	for i := from; i < to; i++ {
		if err := w.Write([]byte(event(i))); err != nil {
			t.Fatal(err)
		}
		want = append(want, event(i))
	}
	return want
}

func TestEventReadersSeeTheSameLinesAcrossFiles(t *testing.T) {
	t.Run("inotify", func(t *testing.T) { testEventReaders(t, false) })
	t.Run("poll", func(t *testing.T) { testEventReaders(t, true) })
}

func testEventReaders(t *testing.T, poll bool) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	release := holdRunLock(t, dir)

	before := readAllEvents(ctx, dir, poll)
	w, err := OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	w.maxLines = 7
	want := writeEvents(t, w, 0, 10)
	during := readAllEvents(ctx, dir, poll)
	want = append(want, writeEvents(t, w, 10, 20)...)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	w, err = OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	if w.n != 3 || w.lines != 6 {
		t.Errorf("the continued writer is at file %d with %d lines, want 3 with 6", w.n, w.lines)
	}
	w.maxLines = 7
	want = append(want, writeEvents(t, w, 20, 30)...)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	release()
	after := readAllEvents(ctx, dir, poll)

	for name, ch := range map[string]<-chan readResult{"before": before, "during": during, "after": after} {
		res := <-ch
		if res.err != nil {
			t.Errorf("the reader started %s the writes: %v", name, res.err)
		}
		if !slices.Equal(res.lines, want) {
			t.Errorf("the reader started %s the writes read %v, want %v", name, res.lines, want)
		}
	}
	for n, lines := range []int{7, 7, 7, 7, 2} {
		b, err := os.ReadFile(filepath.Join(dir, eventsName(n+1)))
		if err != nil || bytes.Count(b, []byte{'\n'}) != lines {
			t.Errorf("%s holds %q %v, want %d lines", eventsName(n+1), b, err, lines)
		}
	}
	if exists(filepath.Join(dir, eventsName(6))) {
		t.Errorf("%s was opened with nothing to write", eventsName(6))
	}
}

func TestEventsWriterClosesAFileAtItsSize(t *testing.T) {
	dir := t.TempDir()
	w, err := OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	w.maxBytes = 20
	writeEvents(t, w, 0, 5)
	if err := w.Write([]byte("{\"a\":\n1}")); err == nil {
		t.Error("an event over two lines was written")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for n, want := range []string{"{\"n\":0}\n{\"n\":1}\n", "{\"n\":2}\n{\"n\":3}\n", "{\"n\":4}\n"} {
		if b, err := os.ReadFile(filepath.Join(dir, eventsName(n+1))); err != nil || string(b) != want {
			t.Errorf("%s holds %q %v, want %q", eventsName(n+1), b, err, want)
		}
	}
}

func TestEventsReaderNeverReturnsHalfALine(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	release := holdRunLock(t, dir)
	path := filepath.Join(dir, EventsFile)
	appendRaw := func(s string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	appendRaw(event(0) + "\n" + `{"n":`)

	r := ReadEvents(dir, func() bool { return Owned(dir) })
	defer r.Close()
	if line, err := r.Next(ctx); err != nil || string(line) != event(0) {
		t.Fatalf("first line %q %v", line, err)
	}
	appendRaw("1}\n")
	if line, err := r.Next(ctx); err != nil || string(line) != event(1) {
		t.Fatalf("the line written in two parts read as %q %v", line, err)
	}
	appendRaw(`{"n":2`)
	release()
	if line, err := r.Next(ctx); !errors.Is(err, io.EOF) {
		t.Fatalf("with the runner gone and a half line left the reader gave %q %v, want the end", line, err)
	}

	w, err := OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeEvents(t, w, 3, 4)
	w.Close()
	res := <-readAllEvents(ctx, dir, false)
	if want := []string{event(0), event(1), event(3)}; res.err != nil || !slices.Equal(res.lines, want) {
		t.Errorf("after the run continued the events read %v %v, want %v", res.lines, res.err, want)
	}
}

func TestAppendedRepliesNeverInterleave(t *testing.T) {
	dir := t.TempDir()
	holdRunLock(t, dir)
	var cmds []*exec.Cmd
	for range 2 {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), appendRepliesEnv+"="+dir)
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
	}
	next := map[int]int{}
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("an appender failed: %v", err)
		}
		next[cmd.Process.Pid] = 0
	}
	b, err := os.ReadFile(filepath.Join(dir, RepliesFile))
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range bytes.Split(bytes.TrimSuffix(b, []byte{'\n'}), []byte{'\n'}) {
		var r struct {
			N    int  `json:"n"`
			From From `json:"from"`
		}
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("line %d is not one reply: %v", i+1, err)
		}
		want, ok := next[r.From.PID]
		if !ok || r.From.Mode != "test" || r.N != want {
			t.Fatalf("line %d is reply %d from %+v, want reply %d of an appender", i+1, r.N, r.From, want)
		}
		next[r.From.PID]++
	}
	for pid, n := range next {
		if n != appendedReplies {
			t.Errorf("process %d appended %d replies, want %d", pid, n, appendedReplies)
		}
	}
}

func TestAppendReplyNeedsARunner(t *testing.T) {
	dir := t.TempDir()
	if err := AppendReply(dir, "test", []byte(`{"answer":"1-1"}`)); err == nil {
		t.Error("a reply was appended with no runner")
	}
	if exists(filepath.Join(dir, RepliesFile)) {
		t.Errorf("%s was written with no runner", RepliesFile)
	}
	holdRunLock(t, dir)
	for _, bad := range []string{`[]`, `null`, `{"a":1} {"b":2}`, `{"from":{}}`} {
		if err := AppendReply(dir, "test", []byte(bad)); err == nil {
			t.Errorf("the reply %s was appended", bad)
		}
	}
	if err := AppendReply(dir, "web", []byte("{\n}")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, RepliesFile))
	if want := fmt.Sprintf("{\"from\":{\"pid\":%d,\"mode\":\"web\"}}\n", os.Getpid()); string(b) != want {
		t.Errorf("the reply was written as %q, want %q", b, want)
	}
}

func TestRepliesFollowerSkipsWhatWasThere(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	holdRunLock(t, dir)
	reply := func(s string) {
		t.Helper()
		if err := AppendReply(dir, "test", []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	from := fmt.Sprintf(`,"from":{"pid":%d,"mode":"test"}}`, os.Getpid())

	fresh, err := FollowReplies(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	reply(`{"id":"a"}`)
	reply(`{"id":"b"}`)
	if line, err := fresh.Next(ctx); err != nil || string(line) != `{"id":"a"`+from {
		t.Errorf("a follower started before the file read %q %v", line, err)
	}

	f, err := FollowReplies(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reply(`{"id":"c"}`)
	if line, err := f.Next(ctx); err != nil || string(line) != `{"id":"c"`+from {
		t.Errorf("the follower gave %q %v, want reply c, the first after it started", line, err)
	}
	done, stop := context.WithCancel(ctx)
	stop()
	if line, err := f.Next(done); !errors.Is(err, context.Canceled) {
		t.Errorf("the follower gave %q %v once every reply was taken", line, err)
	}
	reply(`{"id":"d"}`)
	if line, err := f.Next(ctx); err != nil || string(line) != `{"id":"d"`+from {
		t.Errorf("the follower gave %q %v, want reply d", line, err)
	}
}

// A pasted address goes to the redirect address of the form it answers,
// and to no other address, and no reply reaches the runner: the form it
// ended has no answer to take, and the address holds a code (LRP-0046).
func TestAPastedAddressGoesToItsRedirectAndNotToTheReplies(t *testing.T) {
	dir := t.TempDir()
	holdRunLock(t, dir)
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got.Store(r.URL.RawQuery) }))
	defer srv.Close()
	paste := func(form, url string) string {
		return `{"authorize":{"form":"` + form + `","action":"paste","url":"` + url + `"}}`
	}
	if err := AppendReply(dir, "test", []byte(paste("authorize-1", srv.URL+"/callback?code=c0de&state=s1"))); err == nil {
		t.Error("a paste for a form the run never showed was appended")
	}
	form, _ := json.Marshal(events.Authorize{Event: "authorize", ID: "authorize-1", Redirect: srv.URL + "/callback"})
	if err := os.WriteFile(filepath.Join(dir, EventsFile), append(form, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{srv.URL + "/other?code=c0de", "http://127.0.0.1:9/callback?code=c0de"} {
		if err := AppendReply(dir, "test", []byte(paste("authorize-1", other))); err == nil {
			t.Errorf("a paste to %s was appended", other)
		}
	}
	if q, _ := got.Load().(string); q != "" {
		t.Errorf("an address that is not the form's was asked %q", q)
	}
	reply := paste("authorize-1", srv.URL+"/callback?code=c0de&state=s1")
	if err := AppendReply(dir, "test", []byte(reply)); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, RepliesFile))
	if q, _ := got.Load().(string); q != "code=c0de&state=s1" || len(b) != 0 {
		t.Errorf("the redirect got %q, and the replies hold %s", q, b)
	}
	for _, action := range []string{events.AuthorizeCancel, events.AuthorizeRetry} {
		other := `{"authorize":{"form":"authorize-1","action":"` + action + `","url":"` + srv.URL + `/callback?code=c1de&state=s1"}}`
		if err := AppendReply(dir, "test", []byte(other)); err == nil {
			t.Errorf("a %s that carries an address was taken", action)
		}
	}
	b, _ = os.ReadFile(filepath.Join(dir, RepliesFile))
	if q, _ := got.Load().(string); q != "code=c0de&state=s1" || len(b) != 0 {
		t.Errorf("a cancel or retry with an address reached the redirect with %q, or the replies with %s", q, b)
	}
	srv.Close()
	if err := AppendReply(dir, "test", []byte(reply)); err == nil {
		t.Error("a paste nobody took was appended")
	}
}

// On a form of harnesses, a paste and an input go to the form's intake and
// no reply reaches the runner, an input on a form of servers or with
// another action is refused, and a skip is a reply like any other.
func TestAnInputGoesToTheIntakeAndNotToTheReplies(t *testing.T) {
	dir := t.TempDir()
	holdRunLock(t, dir)
	var got atomic.Value
	intake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c events.AuthorizeChoice
		json.NewDecoder(r.Body).Decode(&c)
		got.Store(c.Action + " " + c.Text + c.URL)
	}))
	defer intake.Close()
	forms := []events.Authorize{
		{Event: "authorize", ID: "authorize-1", Redirect: "http://127.0.0.1:9/callback"},
		{Event: "authorize", ID: "authorize-harness-2", Intake: intake.URL, Harnesses: []events.AuthorizeHarness{{Name: "pi", State: events.AuthorizeOpen}}},
	}
	var lines []byte
	for _, f := range forms {
		b, _ := json.Marshal(f)
		lines = append(append(lines, b...), '\n')
	}
	if err := os.WriteFile(filepath.Join(dir, EventsFile), lines, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"authorize":{"form":"authorize-1","action":"input","text":"CODE-1"}}`,
		`{"authorize":{"form":"authorize-harness-2","action":"retry","text":"CODE-1"}}`,
	} {
		if err := AppendReply(dir, "test", []byte(bad)); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	if err := AppendReply(dir, "test", []byte(`{"authorize":{"form":"authorize-harness-2","action":"input","text":"CODE-1"}}`)); err != nil {
		t.Fatal(err)
	}
	if g, _ := got.Load().(string); g != "input CODE-1" {
		t.Errorf("the intake got %q", g)
	}
	if err := AppendReply(dir, "test", []byte(`{"authorize":{"form":"authorize-harness-2","action":"skip"}}`)); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, RepliesFile))
	if bytes.Contains(b, []byte("CODE-1")) || !bytes.Contains(b, []byte(`"skip"`)) {
		t.Errorf("the replies hold %s", b)
	}
}
