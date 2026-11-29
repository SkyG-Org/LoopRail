package kinds

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// lockedBuilder is a strings.Builder the harness may write from its own
// goroutine.
type lockedBuilder struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuilder) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuilder) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestAnOutsideSessionHearsEachCompaction starts an outside session whose
// fake agent compacts during its turn and again once the turn ended, and
// finds OnCompaction hears each, as it starts and as it ends, while Stderr
// holds their lines.
func TestAnOutsideSessionHearsEachCompaction(t *testing.T) {
	f := parseFile(t, "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n")
	var mu sync.Mutex
	var heard []string
	lines := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(heard)
	}
	var stderr lockedBuilder
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := acptest.Command(t, "TestFakeAgent", "-reply", "ok",
		"-before", acptest.Script("compact:claude:c1", `compacted:c1:completed:{"trigger":"auto","preTokens":182000,"postTokens":41000,"durationMs":12300}`),
		"-after", acptest.Script("compact:codex:c2", `compacted:c2:completed:{"trigger":"auto","preTokens":90000,"postTokens":20000}`))
	s, err := StartOutside(ctx, OutsideSpec{File: f, Agent: &spec.Agent{Command: cmd}, Name: "operator", Cwd: t.TempDir(), RunDir: t.TempDir(), Stderr: &stderr,
		OnCompaction: func(c harness.Compaction) {
			mu.Lock()
			defer mu.Unlock()
			heard = append(heard, c.Line())
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if turn, err := s.Prompt(ctx, "hello"); err != nil || !strings.Contains(turn.Text, "ok") {
		t.Fatalf("turn %+v, %v", turn, err)
	}
	want := []string{"compaction started", "compaction completed (auto): 182000 to 41000 tokens in 12.3s", "compaction started", "compaction completed (auto): 90000 to 20000 tokens"}
	waitfor.WaitFor(t, "the compaction between turns", func() bool { return len(lines()) >= len(want) })
	if got := lines(); !slices.Equal(got, want) {
		t.Errorf("heard %q, want %q", got, want)
	}
	for _, line := range want {
		if !strings.Contains(stderr.String(), "looprail: "+line+"\n") {
			t.Errorf("stderr %q has no line %q", stderr.String(), line)
		}
	}
}
