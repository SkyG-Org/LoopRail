package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// keysProject is a project with one run, x-1, that failed and kept its
// checkpoint, so every action but stop can be taken on it.
func keysProject(t *testing.T) (string, string) {
	t.Helper()
	p := t.TempDir()
	projectRuns(t, p)
	writeRun(t, p, "x-1", `{"loop":"keys","started":"2026-11-09T09:00:00Z","exit":1,"steps":[{"name":"a","status":"failed"}]}`, true)
	return p, filepath.Join(p, ".looprail", "runs", "x-1")
}

func keysView(t *testing.T, project string) runsView {
	t.Helper()
	runs, err := listRuns(project)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs %+v, %v", runs, err)
	}
	m := newRunsView(project, runs, false, noStop)
	if m.Init() != nil {
		t.Error("the runs view starts with a command")
	}
	return m
}

// send hands the view one key, and returns the view and its command.
func send(t *testing.T, m runsView, k tea.KeyMsg) (runsView, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(k)
	return next.(runsView), cmd
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestRunsViewQuitsFromTheList(t *testing.T) {
	p, _ := keysProject(t)
	for _, k := range []tea.KeyMsg{{Type: tea.KeyCtrlC}, keyMsg("q"), keyMsg("esc")} {
		m, cmd := send(t, keysView(t, p), k)
		if !m.done || m.next != runsQuit || !quits(cmd) {
			t.Errorf("%s: done %v next %d quits %v", k, m.done, m.next, quits(cmd))
		}
		if m.View() != "" {
			t.Errorf("%s: the view after quitting:\n%s", k, m.View())
		}
	}
}

func TestRunsViewLeavesToResumeOrWatchTheRun(t *testing.T) {
	p, dir := keysProject(t)
	for _, c := range []struct {
		key  string
		next runsNext
	}{{"r", runsResume}, {"w", runsWatch}} {
		m := typeKeys(keysView(t, p), "enter")
		if !m.open {
			t.Fatalf("enter opened no run:\n%s", m.View())
		}
		m, cmd := send(t, m, keyMsg(c.key))
		if !m.done || m.next != c.next || !quits(cmd) || m.chosen.info.Dir != dir || m.chosen.info.Run != "x-1" {
			t.Errorf("%s: done %v next %d quits %v chosen %+v", c.key, m.done, m.next, quits(cmd), m.chosen.info)
		}
	}
}

func TestRunsViewDeletesOnlyOnYes(t *testing.T) {
	p, dir := keysProject(t)
	m := typeKeys(keysView(t, p), "enter", "d")
	if !m.confirm || !strings.Contains(m.View(), "Delete x-1 and its folder? y/n") {
		t.Fatalf("d asked nothing:\n%s", m.View())
	}
	m = typeKeys(m, "n")
	if m.confirm || m.note != "Not deleted." || !strings.Contains(m.View(), "Not deleted.") {
		t.Errorf("n: confirm %v note %q", m.confirm, m.note)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("n deleted the folder: %v", err)
	}
	m = typeKeys(m, "d", "x")
	if m.confirm || m.note != "Not deleted." {
		t.Errorf("x: confirm %v note %q", m.confirm, m.note)
	}

	for _, yes := range []string{"y", "Y"} {
		p, dir := keysProject(t)
		m := typeKeys(keysView(t, p), "enter", "d", yes)
		if m.open || m.confirm || m.note != "Deleted x-1." || len(m.all) != 0 {
			t.Errorf("%s: open %v confirm %v note %q runs %v", yes, m.open, m.confirm, m.note, ids(m.all))
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s kept the folder: %v", yes, err)
		}
	}
}

// A run that went live while the delete asked is not deleted.
func TestRunsViewKeepsARunThatIsLive(t *testing.T) {
	p := t.TempDir()
	projectRuns(t, p)
	writeRun(t, p, "x-1", `{"loop":"keys","started":"2026-11-09T09:00:00Z","steps":[]}`, true)
	dir := filepath.Join(p, ".looprail", "runs", "x-1")
	m := typeKeys(keysView(t, p), "enter", "d")
	if !m.confirm {
		t.Fatalf("d asked nothing:\n%s", m.View())
	}
	lock, err := rundir.Hold(dir, rundir.RunLock)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	m = typeKeys(m, "y")
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("a live run was deleted: %v", err)
	}
	if !m.open || m.confirm || !m.detail.live || !strings.Contains(m.View(), "A live run cannot be deleted: stop it first.") {
		t.Errorf("open %v confirm %v live %v, view:\n%s", m.open, m.confirm, m.detail.live, m.View())
	}
}

func TestFollowRunQuitsOrShowsTheEndedRun(t *testing.T) {
	p, _ := keysProject(t)
	var out, errb bytes.Buffer
	m, _ := send(t, keysView(t, p), keyMsg("q"))
	if code := followRun(t.Context(), environ{}, m, p, strings.NewReader(""), &out, &errb); code != 0 || out.Len() != 0 || errb.Len() != 0 {
		t.Errorf("quit: exit %d, stdout %q, stderr %q", code, out.String(), errb.String())
	}

	m = typeKeys(keysView(t, p), "enter", "w")
	if code := followRun(t.Context(), environ{}, m, p, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("watch: exit %d, stderr %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "keys: finished, exit 1") {
		t.Errorf("watch an ended run printed:\n%s", out.String())
	}
}

func TestBrowseRunsQuitsOnQ(t *testing.T) {
	p, _ := keysProject(t)
	runs, err := listRuns(p)
	if err != nil {
		t.Fatal(err)
	}
	term := newTerminal(t)
	screen, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		out.Close()
		screen.Close()
	})
	copied := make(chan struct{})
	go func() {
		io.Copy(term, screen)
		close(copied)
	}()
	var errb lockedBuffer
	code := make(chan int, 1)
	go func() { code <- browseRuns(t.Context(), environ{}, p, runs, term.in, out, &errb) }()
	term.press("x-1", "q")
	select {
	case c := <-code:
		if c != 0 {
			t.Errorf("exit %d, stderr %s", c, errb.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("the runs view never quit\nterminal: %s", term.shown())
	}
	out.Close()
	<-copied
}
