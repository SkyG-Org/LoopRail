package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/tui"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry/telemetrytest"
)

// terminal stands in for the terminal the TUI draws on.
type terminal struct {
	t       *testing.T
	mu      sync.Mutex
	b       bytes.Buffer
	from    int
	changed chan struct{}
}

func (s *terminal) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.Write(p)
	select {
	case s.changed <- struct{}{}:
	default:
	}
	return len(p), nil
}

func (s *terminal) wait(text string) {
	s.t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		s.mu.Lock()
		rest := s.b.String()[s.from:]
		i := strings.Index(rest, text)
		if i >= 0 {
			s.from += i + len(text)
		}
		s.mu.Unlock()
		if i >= 0 {
			return
		}
		select {
		case <-s.changed:
		case <-deadline:
			s.t.Fatalf("the terminal never showed %q; after the last match it shows:\n%s", text, rest)
		}
	}
}

func TestTUIRun(t *testing.T) {
	wf := writeLooprail(t, e2eLooprail)
	work, dir := t.TempDir(), filepath.Join(t.TempDir(), "run")
	inputs, _ := json.Marshal(map[string]any{"work": work})
	inR, inW := io.Pipe()
	t.Cleanup(func() { inW.Close() })
	term := &terminal{t: t, changed: make(chan struct{}, 1)}
	var stderr lockedBuffer
	code := make(chan int, 1)
	go func() {
		code <- runFront(context.Background(), runOptions{path: wf, inputs: string(inputs), dir: dir}, tui.New(inR, term, wf, version), &stderr)
	}()
	answer := func(show, line string) {
		t.Helper()
		term.wait(show)
		if _, err := io.WriteString(inW, line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	answer("title (string, min_length 1, max_length 20): ", "a title that is too long")
	answer("title: \"a title that is too long\" is 24 characters, above max_length 20\nThe title.\ntitle (", "short")
	answer("count (int, min 1, default 2): ", "")
	term.wait("check  accepted ")
	answer("approve asks: Ship short with 1 line?\n> ", "continue")
	term.wait("tag  2/2 items ")
	term.wait("looprail: exit 0, every step passed or was skipped\n")
	if c := <-code; c != 0 {
		t.Fatalf("exit %d\nstderr: %s", c, stderr.String())
	}
	if data, _ := os.ReadFile(filepath.Join(work, "out-2.txt")); string(data) != "short\n" {
		t.Errorf("out-2.txt holds %q", data)
	}
	if strings.Contains(stderr.String(), "noise-on-stderr") {
		t.Errorf("command output went to stderr, under the screen: %s", stderr.String())
	}
}

func TestTUINeedsATerminal(t *testing.T) {
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{"run", "wf.toml"}, strings.NewReader(""), io.Discard, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "pass --std") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

// TestTUIPrintsTheNoticeOnce checks the terminal UI prints the telemetry
// notice to a terminal before its first run, and never again.
func TestTUIPrintsTheNoticeOnce(t *testing.T) {
	telemetryOn(t)
	var stderr lockedBuffer
	telemetrytest.Terminal(t, &stderr)
	wf := writeLooprail(t, tinyLooprail)
	for i := range 2 {
		inR, inW := io.Pipe()
		term := &terminal{t: t, changed: make(chan struct{}, 1)}
		dir := filepath.Join(t.TempDir(), "run")
		code := runFront(context.Background(), runOptions{path: wf, inputs: `{"word":"w"}`, dir: dir}, tui.New(inR, term, wf, version), &stderr)
		inW.Close()
		if code != 0 {
			t.Fatalf("run %d: exit %d\nstderr: %s", i, code, stderr.String())
		}
		got := stderr.String()
		if !strings.HasPrefix(got, telemetry.NoticeText()) || strings.Count(got, telemetry.NoticeText()) != 1 {
			t.Fatalf("after run %d stderr is %q, want the notice once, first", i, got)
		}
	}
}
