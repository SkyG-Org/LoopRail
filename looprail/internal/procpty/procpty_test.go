package procpty

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// A command in the terminal shows its lines stripped of escapes, the line
// it asks on before it ends, and what is typed into it as *** even where
// the terminal echoes it.
func TestATerminalSignIn(t *testing.T) {
	script := `printf '\033[1mSign in\033[0m at \033]8;;https://example.test/a\033\\here\033]8;;\033\\\n'; printf 'progress 1\rprogress 2\n'; printf 'Code: '; read code; echo "took $code"`
	p, err := Start([]string{"sh", "-c", script}, os.Environ(), t.TempDir())
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	t.Cleanup(p.Kill)
	waitfor.WaitFor(t, "the prompt", func() bool { return slices.Contains(p.Tail(10), "Code: ") })
	if got := p.Tail(10); !slices.Equal(got[:2], []string{"Sign in at here", "progress 2"}) {
		t.Errorf("lines %q", got)
	}
	if got := p.Links(); !slices.Equal(got, []string{"https://example.test/a"}) {
		t.Errorf("links %q", got)
	}
	if err := p.WriteLine("S3CRET\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the command did not end")
	}
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	tail := strings.Join(p.Tail(10), "\n")
	if strings.Contains(tail, "S3CRET") || !strings.Contains(tail, "took ***") {
		t.Errorf("tail %q", tail)
	}
}

func TestStrip(t *testing.T) {
	if got := Strip("\x1b[31mred\x1b[0m \x1b(Bplain"); got != "red plain" {
		t.Errorf("%q", got)
	}
}
