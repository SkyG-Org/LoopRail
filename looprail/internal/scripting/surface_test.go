package scripting

import (
	"context"
	"os"
	"strings"
	"testing"
)

const surfaceGolden = "testdata/surface.golden"

// The golden is every name a script can reach. A go.starlark.net bump that adds
// a built-in changes what scripts can do, and should fail here.
func TestSurfaceGolden(t *testing.T) {
	got := strings.Join(Surface(), "\n") + "\n"
	if *update {
		if err := os.WriteFile(surfaceGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(surfaceGolden)
	if err != nil {
		t.Fatalf("missing golden (run with -update): %v", err)
	}
	if got != string(want) {
		t.Errorf("Surface() differs from %s (run with -update if intended)\n got:\n%s\nwant:\n%s", surfaceGolden, got, want)
	}
}

// None of the surface reaches a file, a socket or the clock. Each built-in in
// the golden is pure: it computes on its arguments, and print only appends to
// the run's own lines.
func TestNoBuiltinReachesTheOutside(t *testing.T) {
	for _, name := range []string{
		"open", "file", "read", "write", "os", "io", "path", "exec", "eval", "compile",
		"time", "now", "clock", "sleep", "socket", "net", "http", "url", "fetch",
		"json", "math", "struct", "module", "proto", "__import__", "globals", "env",
	} {
		src := "def main(input):\n    return " + name + "\n"
		got := diagnosticsOf(t, Validate("t.star", []byte(src)))
		if len(got) != 1 || got[0].Code != codeUndefined {
			t.Errorf("%s: diagnostics = %+v, want it undefined", name, got)
		}
	}
}

func TestPrintStaysInTheResult(t *testing.T) {
	res, err := compile(t, "def main(input):\n    print(\"to the result\")\n    return None\n").Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Prints) != 1 || res.Prints[0] != "to the result" {
		t.Errorf("prints = %v, want the one line", res.Prints)
	}
}
