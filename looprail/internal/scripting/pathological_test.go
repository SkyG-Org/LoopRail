package scripting

import (
	"strings"
	"testing"
	"time"
)

func timeValidate(t *testing.T, name string, src []byte) {
	t.Helper()
	start := time.Now()
	verr := Validate(name, src)
	elapsed := time.Since(start)
	// Ten seconds, or the race detector's slowdown of it, is ample for a
	// linear pass on a loaded runner and still far too little for a
	// quadratic one.
	if budget := raceSlowdown * 10 * time.Second; elapsed > budget {
		t.Errorf("%s: %d bytes took %s, want well under %s", name, len(src), elapsed, budget)
	}
	t.Logf("%s: %d bytes in %s (err=%v)", name, len(src), elapsed, verr != nil)
}

func TestPathologicalSources(t *testing.T) {
	const max = MaxSourceBytes
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"reassign", strings.Repeat("x = 1\n", max/6)},
		{"undefined", strings.Repeat("foo\n", max/4)},
		{"nested", "def main(input):\n    return " + strings.Repeat("(", 30000) + "1" + strings.Repeat(")", 30000) + "\n"},
		{"longline", "def main(input):\n    return " + strings.Repeat("a", max-40) + "\n"},
		{"funcs", strings.Repeat("def f(input):\n    return input\n", max/29)},
	} {
		src := tc.src
		if len(src) > max {
			src = src[:max]
		}
		timeValidate(t, tc.name, []byte(src))
	}
}
