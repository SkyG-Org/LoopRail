package std

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

type reader struct {
	t     *testing.T
	lines *bufio.Scanner
}

func pipe(t *testing.T) (*Std, *io.PipeWriter, *reader) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	t.Cleanup(func() { inW.Close() })
	return New(inR, outW), inW, &reader{t: t, lines: bufio.NewScanner(outR)}
}

func (r *reader) next() map[string]any {
	r.t.Helper()
	if !r.lines.Scan() {
		r.t.Fatal("stdout closed")
	}
	var m map[string]any
	if err := json.Unmarshal(r.lines.Bytes(), &m); err != nil {
		r.t.Fatal(err)
	}
	return m
}

// lineLog records each line written.
type lineLog struct {
	mu    sync.Mutex
	lines []string
}

func (w *lineLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lines = append(w.lines, strings.TrimSpace(string(p)))
	return len(p), nil
}

func (w *lineLog) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.lines)
}

func TestProtocolRepliesAreAccepted(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	var in bytes.Buffer
	for _, m := range msgs {
		if m.Direction == "reply" {
			in.WriteString(strings.ReplaceAll(m.Example, "\n", ""))
			in.WriteByte('\n')
		}
	}
	var out bytes.Buffer
	s := New(&in, &out)
	<-s.eof
	if strings.Contains(out.String(), "not a JSON object") || strings.Contains(out.String(), "expected inputs") {
		t.Fatalf("a documented reply was refused:\n%s", out.String())
	}
}

func TestEveryReplyHasAHandler(t *testing.T) {
	var keys []string
	for _, r := range replies {
		keys = append(keys, r.key)
	}
	if want := events.ReplyKeys(); !slices.Equal(keys, want) {
		t.Errorf("handlers for %q, the replies are %q", keys, want)
	}
	var out bytes.Buffer
	s := New(strings.NewReader(`{"nope":1}`+"\n"), &out)
	<-s.eof
	if want := `{"event":"error","error":"bad input","message":"expected inputs, continue, authorize, answer, control, operator, title or signal"}` + "\n"; out.String() != want {
		t.Errorf("got  %s\nwant %s", out.String(), want)
	}
}
