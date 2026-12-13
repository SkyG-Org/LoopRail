package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// passingLooprail has one shell step, which passes.
const passingLooprail = `
[metadata]
spec_version = "1.0.0"
name = "passes"

[[step.first]]
kind = "shell"
description = "Passes."
run = ["true"]
`

// devNullTerminal is /dev/null, which the prompt takes for a terminal for
// the test, as it takes any file: reading it ends at once.
func devNullTerminal(t *testing.T) *os.File {
	t.Helper()
	real := promptTerminals
	promptTerminals = func(stdin io.Reader, stdout io.Writer) bool {
		_, in := stdin.(*os.File)
		_, out := stdout.(*os.File)
		return in && out
	}
	t.Cleanup(func() { promptTerminals = real })
	f, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// noCI clears CI, which turns the prompt off, for the test.
func noCI(t *testing.T) {
	t.Helper()
	t.Setenv("CI", "")
}

func TestAskModeTakesEachChoice(t *testing.T) {
	for answer, want := range map[string]string{"\n": modeWeb, "1\n": modeWeb, " 2 \n": modeTUI, "3\n": modeDetach, "3": modeDetach} {
		var opts runOptions
		var out bytes.Buffer
		if err := askMode(t.Context(), &opts, strings.NewReader(answer), &out); err != nil {
			t.Errorf("%q: %v", answer, err)
			continue
		}
		got := map[string]bool{modeWeb: opts.web, modeTUI: opts.tui, modeDetach: opts.detach}
		if opts.chosen != want || !got[want] || opts.std {
			t.Errorf("%q: chose %q, web %v, tui %v, detach %v; want %s", answer, opts.chosen, opts.web, opts.tui, opts.detach, want)
		}
		lines := strings.Split(out.String(), "\n")
		if !strings.HasPrefix(lines[0], " 1  web") || !strings.HasPrefix(lines[1], " 2  terminal UI") || !strings.HasPrefix(lines[2], " 3  detach") ||
			len(lines) != 4 || !strings.Contains(lines[3], "Follow the run how [1-3, Enter for web]? ") {
			t.Errorf("%q: prompt %q", answer, out.String())
		}
	}
}

func TestAskModeRefusesWhatIsNoChoice(t *testing.T) {
	for answer, want := range map[string]string{
		"4\n":   `"4" is not a number from 1 to 3`,
		"0\n":   `"0" is not a number from 1 to 3`,
		"web\n": `"web" is not a number from 1 to 3`,
		"":      "no mode picked: stdin ended",
	} {
		var opts runOptions
		err := askMode(t.Context(), &opts, strings.NewReader(answer), io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "pass --web, --tui or --detach") {
			t.Errorf("%q: %v, want %q", answer, err, want)
		}
		if opts.web || opts.tui || opts.detach || opts.chosen != "" {
			t.Errorf("%q picked a mode: %+v", answer, opts)
		}
	}
}

func TestAskModeStopsOnCtrlC(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var opts runOptions
	err := askMode(ctx, &opts, r, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "no mode picked: interrupted") || opts.chosen != "" {
		t.Errorf("%v, chose %q", err, opts.chosen)
	}
}

func TestPickModeAsksOnlyAtATerminal(t *testing.T) {
	noCI(t)
	tty := devNullTerminal(t)
	t.Run("at a terminal", func(t *testing.T) {
		opts := runOptions{path: "wf.toml"}
		if err := pickMode(t.Context(), &opts, tty, tty); err == nil || !strings.Contains(err.Error(), "no mode picked") {
			t.Errorf("did not ask: %v", err)
		}
	})
	t.Run("not a terminal", func(t *testing.T) {
		for name, out := range map[string]io.Writer{"pipes": &bytes.Buffer{}, "stdout a pipe": &bytes.Buffer{}, "stdin a pipe": tty} {
			in := io.Reader(strings.NewReader("2\n"))
			if name == "stdout a pipe" {
				in = tty
			}
			opts := runOptions{path: "wf.toml"}
			if err := pickMode(t.Context(), &opts, in, out); err != nil || opts.chosen != "" {
				t.Errorf("%s: %v, chose %q", name, err, opts.chosen)
			}
			if b, ok := out.(*bytes.Buffer); ok && b.Len() > 0 {
				t.Errorf("%s: printed %q", name, b.String())
			}
			if r, ok := in.(*strings.Reader); ok && r.Len() != 2 {
				t.Errorf("%s: read stdin", name)
			}
		}
	})
	t.Run("CI", func(t *testing.T) {
		t.Setenv("CI", "true")
		opts := runOptions{path: "wf.toml"}
		if err := pickMode(t.Context(), &opts, tty, tty); err != nil || opts.chosen != "" {
			t.Errorf("%v, chose %q", err, opts.chosen)
		}
	})
	t.Run("a mode flag", func(t *testing.T) {
		for _, flag := range []string{"--web", "--tui", "--std", "--detach"} {
			opts, err := parseRunArgs([]string{flag, "wf.toml"}, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if err := pickMode(t.Context(), &opts, tty, tty); err != nil || opts.chosen != "" {
				t.Errorf("%s: %v, chose %q", flag, err, opts.chosen)
			}
		}
	})
	t.Run("the looprail from stdin", func(t *testing.T) {
		for _, path := range []string{"", "-"} {
			opts := runOptions{path: path}
			if err := pickMode(t.Context(), &opts, tty, tty); err != nil || opts.chosen != "" {
				t.Errorf("%q: %v, chose %q", path, err, opts.chosen)
			}
		}
	})
}

// TestPickModeLeavesDevNullAlone checks a run started with /dev/null on
// stdin and stdout, a character device and no terminal, is not asked.
func TestPickModeLeavesDevNullAlone(t *testing.T) {
	noCI(t)
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	opts := runOptions{path: "wf.toml"}
	if err := pickMode(t.Context(), &opts, null, null); err != nil || opts.chosen != "" {
		t.Errorf("%v, chose %q", err, opts.chosen)
	}
}

func TestRunTakesOneModeFlag(t *testing.T) {
	flags := []string{"--web", "--tui", "--std", "--detach"}
	for i, a := range flags {
		if _, err := parseRunArgs([]string{a, "wf.toml"}, io.Discard); err != nil {
			t.Errorf("%s: %v", a, err)
		}
		for _, b := range flags[i+1:] {
			if _, err := parseRunArgs([]string{a, b, "wf.toml"}, io.Discard); !errors.Is(err, errModeConflict) {
				t.Errorf("%s %s: %v", a, b, err)
			}
		}
	}
	if _, err := parseRunArgs([]string{"--tui", "--addr", "8080", "wf.toml"}, io.Discard); err == nil || err.Error() != "--addr goes with --web" {
		t.Errorf("--addr without --web: %v", err)
	}
	if err := errModeConflict.Error(); strings.Contains(err, "--web2") {
		t.Errorf("the conflict names --web2: %s", err)
	}
}

// --web2, the old name of --web, still runs as --web does, with --web too
// and with --addr, and warns that it is deprecated; it conflicts with the
// other modes as --web does.
func TestWeb2IsADeprecatedNameOfWeb(t *testing.T) {
	for _, args := range [][]string{{"--web2", "wf.toml"}, {"--web2", "--addr", "8080", "wf.toml"}, {"--web", "--web2", "wf.toml"}} {
		var stderr bytes.Buffer
		if opts, err := parseRunArgs(args, &stderr); err != nil || !opts.web {
			t.Errorf("%v: web %v, %v", args, opts.web, err)
		}
		if !strings.Contains(stderr.String(), "warning: --web2 is deprecated: use --web") {
			t.Errorf("%v: stderr %q", args, stderr.String())
		}
	}
	if _, err := parseRunArgs([]string{"--web2", "--tui", "wf.toml"}, io.Discard); !errors.Is(err, errModeConflict) {
		t.Errorf("--web2 --tui: %v", err)
	}
	if !slices.Contains(commandNode("run").deprecated, "web2") || !slices.Contains(commandNode("runs resume").deprecated, "web2") || !slices.Contains(commandNode("runs status").deprecated, "web2") {
		t.Error("--web2 is not marked deprecated on run, runs resume and runs status")
	}
}

// TestRunAsksForAModeBeforeAnyRunner runs run, run --continue and run
// --fresh at a terminal that ends at once: each asks, and exits 2 without
// a run folder.
func TestRunAsksForAModeBeforeAnyRunner(t *testing.T) {
	noCI(t)
	wf := writeLooprail(t, passingLooprail)
	for _, extra := range [][]string{nil, {"--continue"}, {"--fresh"}} {
		tty := devNullTerminal(t)
		dir := filepath.Join(t.TempDir(), "run")
		var stderr bytes.Buffer
		code := Run(t.Context(), slices.Concat([]string{"run", "--dir", dir}, extra, []string{wf, "{}"}), tty, tty, &stderr)
		if code != 2 || !strings.Contains(stderr.String(), "looprail: no mode picked: stdin ended") {
			t.Errorf("%v: exit %d, stderr %q", extra, code, stderr.String())
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%v: a runner started: %v", extra, err)
		}
	}
}

// TestThePickedModeRuns runs each mode the prompt offers: web as run --web,
// with the URL printed when no browser opens, the terminal UI as run with
// no flag, and detach as run --detach.
func TestThePickedModeRuns(t *testing.T) {
	pick := func(t *testing.T, answer string, args ...string) runOptions {
		t.Helper()
		opts, err := parseRunArgs(args, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if err := askMode(t.Context(), &opts, strings.NewReader(answer), io.Discard); err != nil {
			t.Fatal(err)
		}
		return opts
	}
	t.Run("web", func(t *testing.T) {
		wf := writeLooprail(t, passingLooprail)
		opts := pick(t, "\n", "--yes", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}")
		served := make(chan string, 1)
		h := webHooks{open: func(string) error { return errors.New("no display") }, serving: func(u string) { served <- u }}
		var stderr lockedBuffer
		if code := runMode(t.Context(), opts, strings.NewReader(""), io.Discard, &stderr, h); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		url := <-served
		if !strings.Contains(stderr.String(), "following the run at "+url) || !strings.Contains(stderr.String(), "could not open a browser: no display\nlooprail: open "+url) {
			t.Errorf("stderr %q", stderr.String())
		}
	})
	t.Run("web opens the Simple page first", func(t *testing.T) {
		wf := writeLooprail(t, passingLooprail)
		opts := pick(t, "1\n", "--yes", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}")
		page := make(chan string, 1)
		h := webHooks{open: func(string) error { return errors.New("no display") }, serving: func(u string) {
			_, body := fetch(t, u)
			page <- body
		}}
		var stderr lockedBuffer
		if code := runMode(t.Context(), opts, strings.NewReader(""), io.Discard, &stderr, h); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		if body := <-page; !strings.Contains(body, `data-part="now"`) || !strings.Contains(body, `href="expert#overview~line"`) {
			t.Errorf("web served no Simple page first: %.400s", body)
		}
	})
	t.Run("terminal UI", func(t *testing.T) {
		opts := pick(t, "2\n", "wf.toml")
		var stderr bytes.Buffer
		if code := runMode(t.Context(), opts, strings.NewReader(""), io.Discard, &stderr, webHooks{}); code != 2 || !strings.Contains(stderr.String(), "stdin and stdout are not a terminal") {
			t.Errorf("exit %d, stderr %q", code, stderr.String())
		}
	})
	t.Run("detach", func(t *testing.T) {
		wf := writeLooprail(t, `
[metadata]
spec_version = "1.0.0"
name = "needs"

[inputs.static.slug]
description = "A slug."
schema = { type = "string" }

[[step.write]]
kind = "shell"
description = "Writes."
run = ["echo {{ inputs.slug }}"]
`)
		opts := pick(t, "3\n", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}")
		var stdout, stderr lockedBuffer
		if code := runMode(t.Context(), opts, strings.NewReader(""), &stdout, &stderr, webHooks{}); code != 2 || !strings.Contains(stderr.String(), "with --detach nothing can give them") {
			t.Errorf("exit %d, stderr %q", code, stderr.String())
		}
	})
}

func TestWithModePutsThePickFirst(t *testing.T) {
	file := filepath.Join(".agents", "looprails", "checks.toml")
	args := []string{"--dir", "d", "checks", "--", `{"a":1}`}
	opts := runOptions{picked: "checks", path: file, chosen: modeDetach}
	got := withMode(withPicked(args, opts), opts)
	want := []string{"--detach", "--dir", "d", file, "--", `{"a":1}`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	parsed, err := parseRunArgs(got, io.Discard)
	if err != nil || !parsed.detach || parsed.path != file {
		t.Errorf("the run started again: %+v, %v", parsed, err)
	}
	if got := withMode(args, runOptions{}); !reflect.DeepEqual(got, args) {
		t.Errorf("with nothing picked: %q", got)
	}
}

// resumableRun writes a project with one run that has a checkpoint, and
// returns the project and the run's name.
func resumableRun(t *testing.T) (string, string) {
	t.Helper()
	p := t.TempDir()
	projectRuns(t, p)
	t.Chdir(p)
	writeFile(t, filepath.Join(p, "x.toml"), passingLooprail)
	writeRun(t, p, "x-run", `{"loop":"x","file":"x.toml","started":"2026-11-09T10:00:00Z","exit":1,"steps":[]}`, true)
	return p, "x-run"
}

func TestRunsResumePassesTheModeFlags(t *testing.T) {
	for _, flag := range []string{"", "--web", "--tui", "--std", "--detach"} {
		p, name := resumableRun(t)
		args := []string{"--dir", p, name}
		if flag != "" {
			args = append([]string{flag}, args...)
		}
		var got []string
		start := func(_ context.Context, a []string, _ io.Reader, _, _ io.Writer) int {
			got = a
			return 0
		}
		var stderr bytes.Buffer
		if code := resumeWith(t.Context(), args, strings.NewReader(""), io.Discard, &stderr, start); code != 0 {
			t.Fatalf("%q: exit %d: %s", flag, code, stderr.String())
		}
		opts, err := parseRunArgs(got, io.Discard)
		if err != nil {
			t.Fatalf("%q: %q: %v", flag, got, err)
		}
		modes := map[string]bool{"--web": opts.web, "--tui": opts.tui, "--std": opts.std, "--detach": opts.detach}
		for f, set := range modes {
			if set != (f == flag) {
				t.Errorf("%q: run %q sets %s %v", flag, got, f, set)
			}
		}
	}
	var stderr bytes.Buffer
	if code := resumeWith(t.Context(), []string{"--web", "--detach", "x"}, strings.NewReader(""), io.Discard, &stderr, runCmd); code != 2 || !strings.Contains(stderr.String(), errModeConflict.Error()) {
		t.Errorf("two modes: exit %d, stderr %q", code, stderr.String())
	}
}

func TestRunsResumeAsksForAMode(t *testing.T) {
	noCI(t)
	p, name := resumableRun(t)
	tty := devNullTerminal(t)
	var stderr bytes.Buffer
	if code := resumeWith(t.Context(), []string{"--dir", p, name}, tty, tty, &stderr, runCmd); code != 2 || !strings.Contains(stderr.String(), "no mode picked") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}
