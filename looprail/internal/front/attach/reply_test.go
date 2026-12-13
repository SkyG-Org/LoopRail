package attach

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// TestWaitingIsTheLatestSessionsQuestions reads the questions of a run
// whose first session ended with one waiting, and whose second asks again
// from q1, and finds only those of the second that wait, and no wait
// step's wait, which takes no answer.
func TestWaitingIsTheLatestSessionsQuestions(t *testing.T) {
	dir := t.TempDir()
	lines := []string{
		`{"event":"run","state":"starting"}`,
		`{"event":"question","id":"q1","step":"a","ask":"?"}`,
		`{"event":"question","id":"q2","step":"b","ask":"?"}`,
		`{"event":"closed","id":"q1"}`,
		`{"event":"run","state":"starting"}`,
		`{"event":"run","state":"starting","dir":"/r"}`,
		`{"event":"question","id":"q1","step":"c","ask":"?"}`,
		`{"event":"question","id":"q2","step":"d","ask":"?"}`,
		`{"event":"question","id":"q3","step":"e","waiting_on":"wait","description":"a file","until":"file","since":"2026-11-09T10:00:00Z","ask":""}`,
		`{"event":"run","state":"running"}`,
		`{"event":"question","id":"q1","step":"c","ask":"revised","choices":["x"]}`,
		`{"event":"closed","id":"q2"}`,
	}
	if err := os.WriteFile(filepath.Join(dir, rundir.EventsFile), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waiting, err := Waiting(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(waiting) != 1 || waiting[0].ID != "q1" || waiting[0].Step != "c" || waiting[0].Ask != "revised" {
		t.Errorf("waiting %+v", waiting)
	}
}

// TestAwaitEndsAtTheReplysOutcome appends a reply while a runner holds the
// folder, and finds the event that names it, then ErrGone for a reply no
// event names once the runner is gone, which it goes as the first event is
// read.
func TestAwaitEndsAtTheReplysOutcome(t *testing.T) {
	dir := t.TempDir()
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := rundir.OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write([]byte(`{"event":"closed","id":"q1","reply":"other"}`)); err != nil {
		t.Fatal(err)
	}
	id := NewID()
	if id == NewID() {
		t.Error("two ids are the same")
	}
	if err := w.Write([]byte(`{"event":"error","error":"not waiting","id":"q1","reply":"` + id + `"}`)); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	err = Await(t.Context(), dir, "test", []byte(`{"id":"`+id+`","answer":"q1","text":"ok"}`), func(l events.Line) (bool, error) {
		e, ok := l.Value.(*events.Error)
		return ok && e.Reply == id, refused
	})
	if !errors.Is(err, refused) {
		t.Errorf("Await of a refused reply: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, rundir.RepliesFile))
	if err != nil || !strings.Contains(string(b), id) {
		t.Errorf("replies %s, %v", b, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err = Await(ctx, dir, "test", []byte(`{"id":"r-none","control":"pause"}`), func(events.Line) (bool, error) {
		w.Close()
		claim.Release()
		return false, nil
	})
	if !errors.Is(err, ErrGone) {
		t.Errorf("Await once the runner is gone: %v", err)
	}
}
