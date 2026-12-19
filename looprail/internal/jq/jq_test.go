package jq

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Compile refuses a filter that does not parse, at its place, and one that
// uses a module or reaches what is unavailable; a function the filter
// defines itself is its own, and a builtin that calls a refused function
// keeps it.
func TestCompile(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"syntax", "{ titles: [.issues[] | select(.state == \"open\" | .title] }", `line 1, column 56: unexpected token "]"`},
		{"syntax on a later line", ".a |\n  .b |\n  (", "line 3, column 4: unexpected EOF"},
		{"import", `import "x" as x; .`, "import and include are unavailable"},
		{"include", `include "x"; .`, "import and include are unavailable"},
		{"env", "env.HOME", "env/0 is refused"},
		{"$ENV", "$ENV.HOME", "$ENV is unavailable"},
		{"{$ENV}", "{$ENV}", "$ENV is unavailable"},
		{"input", "input", "input(s)/0 is not allowed"},
		{"inputs", "[inputs]", "input(s)/0 is not allowed"},
		{"now", "now", "now/0 is refused"},
		{"now in a string", `"at \(now)"`, "now/0 is refused"},
		{"localtime", "0 | localtime", "localtime/0 is refused"},
		{"strflocaltime", `0 | strflocaltime("%H")`, "strflocaltime/1 is refused"},
		{"input_filename", "input_filename", "input_filename/0 is refused"},
		{"own now", "def now: 1; now", ""},
		{"now as a parameter", "def f(now): now; f(2)", ""},
		{"fromdate", `"2026-01-02T03:04:05Z" | fromdate`, ""},
		{"mktime", `"2020-06-01" | strptime("%Y-%m-%d") | mktime`, ""},
		{"strptime with %Z", `"2020-06-01 12:00 JST" | strptime("%Y-%m-%d %H:%M %Z") | todate`, "strptime with %Z is refused: a filter is a function of its input alone"},
		{"strptime with %+", `"Mon Jun  1 12:00:00 JST 2020" | strptime("%+")`, "strptime with %+, which holds %Z, is refused"},
		{"strptime with %%Z", `"2020 %Z" | strptime("%Y %%Z")`, ""},
		{"own strptime", `def strptime(f): 1; strptime("%Z")`, ""},
		{"the builtin strptime by its other name", `_looprail_builtin_strptime("%Z")`, "function not defined"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Compile(c.text)
			if c.want == "" {
				if err != nil {
					t.Errorf("Compile: %v, want it to compile", err)
				}
				return
			}
			var e *Error
			if !errors.As(err, &e) || !strings.Contains(e.Error(), c.want) {
				t.Errorf("Compile: %v, want an *Error holding %q", err, c.want)
			}
		})
	}
}

// Run gives the one value a filter emits, and fails on none, on more than
// one, on an error, on a refused function Compile could not see, and when
// its context ends.
func TestRun(t *testing.T) {
	issues := `{"issues": [{"title": "a", "state": "open"}, {"title": "b", "state": "closed"}], "big": 12345678901234567890}`
	for _, c := range []struct{ name, text, want, fails string }{
		{"one", `{ titles: [.issues[] | select(.state == "open") | .title] }`, `{"titles":["a"]}`, ""},
		{"big number", ".big", "12345678901234567890", ""},
		{"arithmetic", "[(.issues | length), .big + 1]", "[2,12345678901234567891]", ""},
		{"fromdate", `"2026-01-02T03:04:05Z" | fromdate`, "1767323045", ""},
		{"halt after one", "1, halt", "1", ""},
		{"two", ".issues[]", "", "gave 2 values where 1 is needed"},
		{"none", "empty", "", "gave none"},
		{"error", `error("no")`, "", "no"},
		{"now out of its own scope", "(def now: 1; now) as $x | now", "", "now/0 is refused"},
		{"mktime", `"2020-06-01" | strptime("%Y-%m-%d") | mktime`, "1590969600", ""},
		{"strptime with a computed %Z", `"%Z" as $z | "2020 JST" | strptime("%Y " + $z)`, "", "strptime with %Z is refused"},
		{"strptime with a computed format", `"%Y" as $y | "2020" | strptime($y) | mktime`, "1577836800", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, err := Compile(c.text)
			if err != nil {
				t.Fatal(err)
			}
			out, err := f.Run(context.Background(), []byte(issues))
			if c.fails != "" {
				if err == nil || !strings.Contains(err.Error(), c.fails) {
					t.Errorf("Run: %s, %v; want it to fail with %q", out, err, c.fails)
				}
				return
			}
			if err != nil || string(out) != c.want {
				t.Errorf("Run: %s, %v; want %s", out, err, c.want)
			}
		})
	}
}

// A filter that runs on and on stops when its context ends.
func TestRunStopsWithItsContext(t *testing.T) {
	f, err := Compile("[range(1e12)] | length")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := f.Run(ctx, []byte("null")); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run: %v, want the deadline", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %s to stop", took)
	}
}

// A date strptime reads gives the same time whatever the machine's time
// zone, as no format it takes reads a zone's name.
func TestStrptimeReadsNoTimeZone(t *testing.T) {
	f, err := Compile(`"2020-06-01 12:00" | strptime("%Y-%m-%d %H:%M") | todate`)
	if err != nil {
		t.Fatal(err)
	}
	local := time.Local
	t.Cleanup(func() { time.Local = local })
	for _, zone := range []*time.Location{time.UTC, time.FixedZone("JST", 9*60*60)} {
		time.Local = zone
		if out, err := f.Run(context.Background(), []byte("null")); err != nil || string(out) != `"2020-06-01T12:00:00Z"` {
			t.Errorf("in %s: %s, %v; want 2020-06-01T12:00:00Z", zone, out, err)
		}
	}
}
