package ui

import (
	"bytes"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

func env(vars ...string) func(string) string {
	return func(key string) string {
		for _, kv := range vars {
			if k, v, _ := strings.Cut(kv, "="); k == key {
				return v
			}
		}
		return ""
	}
}

func TestDecide(t *testing.T) {
	cases := []struct {
		name     string
		terminal bool
		env      []string
		want     Decision
	}{
		{"not a terminal", false, nil, Decision{}},
		{"plain terminal", true, []string{"TERM=xterm-256color"}, Decision{Color: true, Live: true}},
		{"NO_COLOR", true, []string{"NO_COLOR=1"}, Decision{Live: true}},
		{"NO_COLOR over FORCE_COLOR", true, []string{"NO_COLOR=1", "FORCE_COLOR=1"}, Decision{Live: true}},
		{"NO_COLOR off a terminal", false, []string{"NO_COLOR=1"}, Decision{}},
		{"CLICOLOR=0", true, []string{"CLICOLOR=0"}, Decision{Live: true}},
		{"CLICOLOR=1", true, []string{"CLICOLOR=1"}, Decision{Color: true, Live: true}},
		{"FORCE_COLOR off a terminal", false, []string{"FORCE_COLOR=1"}, Decision{Color: true}},
		{"FORCE_COLOR over CLICOLOR=0", true, []string{"FORCE_COLOR=1", "CLICOLOR=0"}, Decision{Color: true, Live: true}},
		{"FORCE_COLOR=0", true, []string{"FORCE_COLOR=0"}, Decision{Live: true}},
		{"TERM=dumb", true, []string{"TERM=dumb"}, Decision{}},
		{"FORCE_COLOR with TERM=dumb", true, []string{"TERM=dumb", "FORCE_COLOR=1"}, Decision{Color: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Decide(c.terminal, env(c.env...)); got != c.want {
				t.Errorf("Decide = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestNewOffATerminal(t *testing.T) {
	var buf bytes.Buffer
	o := New(&buf, env("COLUMNS=100"))
	if o.Terminal || o.Color || o.Live || o.Width != 100 || o.Rows != 0 {
		t.Errorf("New on a buffer = %+v", *o)
	}
	if o := New(&buf, env()); o.Width != 80 {
		t.Errorf("width with no COLUMNS = %d, want 80", o.Width)
	}
}

func TestMessagesOffATerminal(t *testing.T) {
	path := "/nix/store/0123456789abcdfghijklmnpqrsvwxyz-looprail-2026.12.6/share/looprail/checks.toml"
	for _, color := range []bool{false, true} {
		var buf bytes.Buffer
		o := &Out{W: &buf, Color: color, Width: 60}
		o.Error("open " + path + ": no such file or directory")
		o.Warning("the global install is older than this looprail, and its 3 files differ")
		o.Usage("looprail run [flags] [looprail] [inputs-json]")
		o.Error("two lines\nof a message")
		want := "looprail: open " + path + ": no such file or directory\n" +
			"looprail: warning: the global install is older than this looprail, and its 3 files differ\n" +
			"looprail: usage: looprail run [flags] [looprail] [inputs-json]\n" +
			"looprail: two lines\n" +
			"          of a message\n"
		if got := strip(buf.String()); got != want {
			t.Errorf("color=%v: messages off a terminal =\n%s\nwant\n%s", color, got, want)
		}
	}
}

func TestRegionPlainLive(t *testing.T) {
	var buf bytes.Buffer
	o := &Out{W: &buf, Live: true, Width: 80}
	r := o.Region()
	r.Draw([]string{"checking"})
	r.Done([]string{"ok  claude"})
	got := buf.String()
	if !strings.Contains(got, "\x1b[?25l") || !strings.Contains(got, "\x1b[1F") || !strings.HasSuffix(got, "ok  claude\n\x1b[?25h") {
		t.Errorf("a plain live region = %q, want it to hide, climb and show", got)
	}
	if strings.Contains(got, reset) || strings.Contains(got, Bad.sgr()) {
		t.Errorf("a plain live region holds a colour escape: %q", got)
	}
}

func TestRegionFitsTheScreen(t *testing.T) {
	var lines []string
	for i := range 10 {
		lines = append(lines, "line "+strconv.Itoa(i))
	}
	for _, color := range []bool{false, true} {
		var buf bytes.Buffer
		o := &Out{W: &buf, Color: color, Live: true, Width: 80, Rows: 6}
		r := o.Region()
		r.Draw(lines)
		r.Draw(lines)
		o.Region().Screen(lines)
		got := buf.String()
		if strings.Count(got, "\n") != 15 {
			t.Errorf("color=%v: wrote %d rows, want 5 a frame: %q", color, strings.Count(got, "\n"), got)
		}
		if !strings.Contains(got, "\x1b[5F") || strings.Contains(got, "line 4") {
			t.Errorf("color=%v: the frame is not cut to 5 rows: %q", color, got)
		}
		if !strings.Contains(strip(got), "line 3\n") || !strings.Contains(strip(got), " 6 more lines\n") {
			t.Errorf("color=%v: no note of the cut lines: %q", color, got)
		}
	}
}

// scene draws helpers, and lists the words, flags and commands that must
// stay whole on one line.
type scene struct {
	draw  func(o *Out)
	whole []string
}

var scenes = map[string]scene{
	"title": {draw: func(o *Out) {
		o.Title("doctor", "/home/you/src/looprail-example, with 3 harnesses and 2 MCP servers")
		o.Title("status", "")
	}},
	"text": {draw: func(o *Out) {
		o.Heading("Following a run")
		o.Text(2, "--web, --web2, --tui, --std and --detach pick how to follow the run, at most one. Run `looprail help run` for every flag, and `looprail status --watch --dir .looprail/runs` to follow a run that is already going.\n\nWith --unattended, an input it was not given exits 2.")
	}, whole: []string{"--web,", "--web2,", "--detach", "--unattended,", "looprail help run", "looprail status --watch --dir .looprail/runs"}},
	"keyvalues": {draw: func(o *Out) {
		o.Heading("Settings")
		o.KeyValues(
			KV{"run.dir", "/home/you/.local/state/looprail/runs"},
			KV{"update.check", "on, from the default; set it with looprail config set update.check off"},
			KV{"notify", ""},
			KV{"telemetry.endpoint", "https://telemetry.example.invalid/v1/events"},
		)
	}, whole: []string{"/home/you/.local/state/looprail/runs", "https://telemetry.example.invalid/v1/events"}},
	"terms": {draw: func(o *Out) {
		o.Heading("Flags")
		o.Terms(
			KV{o.Command("--stop-with-parent") + o.Faint("[=duration]"), "with --std, stop the run when the process that started it ends, and wait this long for it to stop " + o.Faint("(default 30s)")},
			KV{o.Command("--dir") + " " + o.Faint("folder"), "the run folder"},
			KV{o.Command("--yes"), ""},
		)
		o.Terms(KV{o.Command("--a-flag-name-far-too-long-to-leave-room-beside-it"), "so its text goes under it"})
	}, whole: []string{"--stop-with-parent[=duration]", "--dir folder"}},
	"table": {draw: func(o *Out) {
		o.Table(Table{
			Columns: []Column{{Name: "run"}, {Name: "state"}, {Name: "took", Right: true}, {Name: "started", Drop: 2}, {Name: "looprail", Drop: 1}, {Name: "dir", Drop: 3}},
			Rows: [][]string{
				{"20261206-101500-a1b2", o.Paint(Good, "passed"), "4m12s", "2026-12-06 10:15", "checks", "/home/you/src/looprail-example"},
				{"20261206-093000-c3d4", o.Paint(Bad, "failed: step test"), "58s", "2026-12-06 09:30", "code", "/home/you/src/other"},
				{"20261205-170000-e5f6", "running", "1h02m", "2026-12-05 17:00", "single_ticket_wave", "/home/you"},
			},
		})
	}},
	"checks": {draw: func(o *Out) {
		o.Heading("Harnesses")
		o.Checks(
			Check{OK, "go toolchain", "go1.27.0 at /nix/store/abc-go-1.27.0/bin/go"},
			Check{Failed, "claude", "not on PATH: install it, then run `looprail doctor --harness claude` to check it again"},
			Check{Skipped, "codex", "not asked for"},
			Check{Outdated, "global", "/home/you: 3 files differ; run `looprail install --global` to update them"},
		)
	}, whole: []string{"looprail doctor --harness claude", "looprail install --global"}},
	"hints": {draw: func(o *Out) {
		o.Hints(
			Hint{"looprail install --global", "update the 3 files that differ from this release"},
			Hint{"looprail doctor --verbose", "see every probe's output, with the --harness flags it ran"},
		)
	}, whole: []string{"looprail install --global", "looprail doctor --verbose", "--harness"}},
	"messages": {draw: func(o *Out) {
		o.Error("open checks.toml: no such file or directory")
		o.Warning("the global install is older than this looprail")
		o.Usage("looprail run [flags] [looprail] [inputs-json]")
	}, whole: []string{"looprail run [flags] [looprail] [inputs-json]"}},
	"symbols": {draw: func(o *Out) {
		var names []string
		for _, s := range []Symbol{Pass, Fail, Skip, Newer, Arrow, Dot} {
			names = append(names, o.Sym(s))
		}
		o.Line(strings.Join(names, " "))
		o.Line(o.Bold("bold") + " " + o.Faint("faint") + " " + o.Command("command") + " " + o.Paint(News, "news") + " " + o.Paint(Warn, "warning:"))
	}},
	"region": {draw: func(o *Out) {
		r := o.Region()
		r.Draw([]string{o.Bold("looprail 2026.12.6") + o.Faint(" · checking 2 harnesses"), "", "  " + o.Command("⠋") + " claude  " + o.Faint("starting…")})
		r.Draw([]string{o.Bold("looprail 2026.12.6") + o.Faint(" · checking 2 harnesses"), ""})
		final := []string{o.Bold("looprail 2026.12.6"), ""}
		final = append(final, o.CheckLines(Check{OK, "claude", "answered in 1.2s"}, 6)...)
		final = append(final, o.CheckLines(Check{Failed, "codex", "not on PATH"}, 6)...)
		r.Done(final)
		o.Region().Screen([]string{"a frame of status --watch"})
	}},
}

func TestHelpersGolden(t *testing.T) {
	for name, s := range scenes {
		t.Run(name, func(t *testing.T) {
			var golden strings.Builder
			for _, color := range []bool{false, true} {
				for _, width := range []int{60, 80, 120} {
					var buf bytes.Buffer
					s.draw(&Out{W: &buf, Terminal: true, Color: color, Live: color, Width: width})
					got := buf.String()
					checkDrawn(t, got, color, width, s.whole)
					mode := "plain"
					if color {
						mode = "color"
					}
					fmt.Fprintf(&golden, "== %s %d ==\n%s", mode, width, strings.ReplaceAll(got, "\x1b", `\e`))
				}
			}
			path := filepath.Join("testdata", name+".golden")
			if *update {
				if err := os.MkdirAll("testdata", 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(golden.String()), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v; run the test with -update to write it", err)
			}
			if golden.String() != string(want) {
				t.Errorf("%s differs; run the test with -update and read the diff:\n%s", path, golden.String())
			}
		})
	}
}

func checkDrawn(t *testing.T, got string, color bool, width int, whole []string) {
	t.Helper()
	label := fmt.Sprintf("plain at %d", width)
	if color {
		label = fmt.Sprintf("colour at %d", width)
	}
	if !color {
		for i := 0; i < len(got); i++ {
			if got[i] == 0x1b || got[i] >= 0x80 {
				t.Errorf("%s holds byte %#x at %d:\n%s", label, got[i], i, got)
				break
			}
		}
	}
	lines := strings.Split(strip(got), "\n")
	for _, l := range lines {
		if n := Width(l); n > width {
			t.Errorf("%s: line of %d columns: %q", label, n, l)
		}
	}
	for _, w := range whole {
		found := false
		for _, l := range lines {
			found = found || strings.Contains(l, w)
		}
		if !found {
			t.Errorf("%s: %q is broken across lines:\n%s", label, w, strip(got))
		}
	}
}

func TestWrapKeepsWords(t *testing.T) {
	got := Wrap("use --dry-run-and-more with --x", 10)
	want := []string{"use", "--dry-run-and-more", "with --x"}
	if strconv.Quote(strings.Join(got, "|")) != strconv.Quote(strings.Join(want, "|")) {
		t.Errorf("Wrap = %q, want %q", got, want)
	}
}

func TestCutKeepsStyle(t *testing.T) {
	o := &Out{Color: true}
	if got := o.Cut(o.Bold("abcdef"), 4); got != bold+"abc"+reset+"…" {
		t.Errorf("Cut = %q", got)
	}
	o.Color = false
	if got := o.Cut("abcdef", 5); got != "ab..." {
		t.Errorf("plain Cut = %q", got)
	}
}

func TestImportsNoCaller(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	const mod = "github.com/SkyG-Org/Looprail/looprail/internal/"
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			rest, ok := strings.CutPrefix(path, mod)
			if !ok {
				continue
			}
			for _, banned := range []string{"cli", "run", "front/tui"} {
				if rest == banned || strings.HasPrefix(rest, banned+"/") {
					t.Errorf("%s imports %s", f, path)
				}
			}
		}
	}
}
