package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/LoopRail/looprail/internal/nixshell"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/tmpl"
)

const missingNix = "Missing Nix installation but enable_nix is on"

// recordingTool logs each call's arguments, one per line after a "call" line,
// and exits with code.
const recordingTool = `#!/bin/sh
{
  echo call
  for arg in "$@"; do echo "$arg"; done
} >> "$NIX_CALLS"
exit ${NIX_EXIT:-0}
`

// enteringTool logs the call and runs what follows -c as nix develop does.
const enteringTool = `#!/bin/sh
echo call >> "$NIX_CALLS"
while [ "$1" != "-c" ]; do shift; done
shift
IN_NIX_SHELL=impure
export IN_NIX_SHELL
exec "$@"
`

type nixFixture struct {
	dir, bin, file, marker, calls string
}

func newNixFixture(t *testing.T, config string) nixFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := nixFixture{
		dir:    filepath.Join(root, "project"),
		bin:    filepath.Join(root, "bin"),
		marker: filepath.Join(root, "marker"),
		calls:  filepath.Join(root, "calls"),
	}
	f.file = filepath.Join(f.dir, "wf.toml")
	for _, dir := range []string{f.dir, f.bin} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, f.file, f.text(config))
	return f
}

func (f nixFixture) text(config string) string {
	return "name = \"nixed\"\ndescription = \"Marks a file.\"\n" + config + `
[[step.mark]]
kind = "shell"
description = "Runs mark."
run = ["touch ` + f.marker + `"]
`
}

const nixOn = "\n[config]\nenable_nix = true\n"

func (f nixFixture) tool(t *testing.T, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.bin, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (f nixFixture) marked() bool {
	_, err := os.Stat(f.marker)
	return err == nil
}

// process starts the test binary as looprail, outside any Nix shell, with the
// fixture's tools first on PATH.
func (f nixFixture) process(stdin io.Reader, env []string, args ...string) (stdout, stderr string, code int, err error) {
	self, err := os.Executable()
	if err != nil {
		return "", "", 0, err
	}
	cmd := exec.Command(self, args...)
	cmd.Dir = f.dir
	cmd.Stdin = stdin
	cmd.Env = slices.DeleteFunc(os.Environ(), func(pair string) bool {
		return strings.HasPrefix(pair, "IN_NIX_SHELL=")
	})
	cmd.Env = append(cmd.Env, asCLIEnv+"=1", "NIX_CALLS="+f.calls, "PATH="+f.bin+":"+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), errb.String(), exit.ExitCode(), nil
	}
	return out.String(), errb.String(), 0, err
}

func (f nixFixture) recorded(t *testing.T) [][]string {
	t.Helper()
	data, err := os.ReadFile(f.calls)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "call" {
			calls = append(calls, []string{})
			continue
		}
		calls[len(calls)-1] = append(calls[len(calls)-1], line)
	}
	return calls
}

func outsideNixShell(t *testing.T) {
	t.Helper()
	t.Setenv("IN_NIX_SHELL", "")
	os.Unsetenv("IN_NIX_SHELL")
}

func TestRunReentersThroughTheShellTool(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, shellFile, tool string
		want                  func(f nixFixture, argv []string) []string
	}{
		{"flake", "flake.nix", "nix", func(f nixFixture, argv []string) []string {
			return slices.Concat([]string{"develop", f.dir, "-c"}, argv)
		}},
		{"shell.nix", "shell.nix", "nix-shell", func(f nixFixture, argv []string) []string {
			words := make([]string, len(argv))
			for i, word := range argv {
				words[i] = tmpl.Quote(word)
			}
			return []string{filepath.Join(f.dir, "shell.nix"), "--run", strings.Join(words, " ")}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newNixFixture(t, nixOn)
			writeFile(t, filepath.Join(f.dir, tt.shellFile), "")
			f.tool(t, tt.tool, recordingTool)
			args := []string{"run", "--std", "--dir", filepath.Join(f.dir, "rd"), f.file, "{}"}
			stdout, stderr, code, err := f.process(nil, []string{"NIX_EXIT=7"}, args...)
			if err != nil {
				t.Fatal(err)
			}
			if code != 7 {
				t.Errorf("exit %d, want the tool's 7; stderr: %s", code, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q", stdout)
			}
			want := [][]string{tt.want(f, slices.Concat([]string{self}, args))}
			if got := f.recorded(t); !reflect.DeepEqual(got, want) {
				t.Errorf("calls = %q, want %q", got, want)
			}
			if f.marked() {
				t.Error("a step ran outside the shell")
			}
		})
	}
}

func TestRunInsideTheEnteredShellSendsStdEvents(t *testing.T) {
	f := newNixFixture(t, nixOn)
	writeFile(t, filepath.Join(f.dir, "flake.nix"), "")
	f.tool(t, "nix", enteringTool)
	stdout, stderr, code, err := f.process(nil, nil, "run", "--std", "--dir", filepath.Join(f.dir, "rd"), f.file, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("exit %d; stderr: %s", code, stderr)
	}
	if got := len(f.recorded(t)); got != 1 {
		t.Errorf("nix ran %d times, want once", got)
	}
	if !f.marked() {
		t.Error("the step did not run")
	}
	var last map[string]any
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		last = nil
		if err := json.Unmarshal([]byte(line), &last); err != nil || last["event"] == nil {
			t.Fatalf("stdout line %q is not an event: %v", line, err)
		}
	}
	if last["event"] != "done" {
		t.Errorf("last event = %v, want done", last)
	}
}

func TestRunWithNixOnStopsOnAResolverError(t *testing.T) {
	loop := func(t *testing.T, f nixFixture) {
		t.Helper()
		if err := os.Symlink("flake.nix", filepath.Join(f.dir, "flake.nix")); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		name  string
		setup func(*testing.T, nixFixture)
		want  func(nixFixture) string
	}{
		{"flake without nix", func(t *testing.T, f nixFixture) { writeFile(t, filepath.Join(f.dir, "flake.nix"), "") },
			func(nixFixture) string { return missingNix }},
		{"shell.nix without nix-shell", func(t *testing.T, f nixFixture) { writeFile(t, filepath.Join(f.dir, "shell.nix"), "") },
			func(nixFixture) string { return missingNix }},
		{"no shell file", func(*testing.T, nixFixture) {},
			func(f nixFixture) string {
				return "enable_nix is on but " + f.dir + " has neither a flake.nix nor a shell.nix"
			}},
		{"shell file that cannot be checked", loop,
			func(f nixFixture) string {
				return "enable_nix is on but " + f.dir + " could not be checked for a Nix shell: stat " + filepath.Join(f.dir, "flake.nix") + ": too many levels of symbolic links"
			}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newNixFixture(t, nixOn)
			tt.setup(t, f)
			outsideNixShell(t)
			t.Setenv("PATH", f.bin)
			t.Chdir(f.dir)
			var stdout, stderr bytes.Buffer
			code := Run(t.Context(), []string{"run", "--std", "--dir", filepath.Join(f.dir, "rd"), f.file, "{}"}, strings.NewReader(""), &stdout, &stderr)
			if code == 0 {
				t.Error("exit 0")
			}
			if got, want := stderr.String(), tt.want(f)+"\n"; got != want {
				t.Errorf("stderr = %q, want %q", got, want)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q", stdout.String())
			}
			if f.marked() {
				t.Error("a step ran")
			}
		})
	}
}

func TestRunWithNixOnRefusesStdinOutsideTheShell(t *testing.T) {
	f := newNixFixture(t, nixOn)
	writeFile(t, filepath.Join(f.dir, "flake.nix"), "")
	f.tool(t, "nix", recordingTool)
	_, stderr, code, err := f.process(strings.NewReader(f.text(nixOn)), nil, "run", "--std", "--dir", filepath.Join(f.dir, "rd"), "{}")
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || !strings.Contains(stderr, "cannot be read again inside the Nix shell") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if calls := f.recorded(t); calls != nil {
		t.Errorf("nix ran: %q", calls)
	}
	if f.marked() {
		t.Error("a step ran")
	}
}

func TestRunWithNixOnStaysPutInsideAShell(t *testing.T) {
	f := newNixFixture(t, nixOn)
	t.Setenv("IN_NIX_SHELL", "impure")
	t.Setenv("PATH", f.bin+":"+os.Getenv("PATH"))
	t.Chdir(f.dir)
	var stdout, stderr bytes.Buffer
	code := Run(t.Context(), []string{"run", "--std", "--dir", filepath.Join(f.dir, "rd"), "{}"}, strings.NewReader(f.text(nixOn)), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d; stderr: %s", code, stderr.String())
	}
	if !f.marked() {
		t.Error("the step did not run from the looprail on stdin")
	}
}

func TestRunWithNixOffNeverLooksForNix(t *testing.T) {
	f := newNixFixture(t, "")
	f.tool(t, "nix", recordingTool)
	writeFile(t, filepath.Join(f.dir, "flake.nix"), "")
	outsideNixShell(t)
	t.Setenv("NIX_CALLS", f.calls)
	t.Setenv("PATH", f.bin+":"+os.Getenv("PATH"))
	t.Chdir(f.dir)
	var stdout, stderr bytes.Buffer
	code := Run(t.Context(), []string{"run", "--std", "--dir", filepath.Join(f.dir, "rd"), f.file, "{}"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d; stderr: %s", code, stderr.String())
	}
	if !f.marked() {
		t.Error("the step did not run")
	}
	if calls := f.recorded(t); calls != nil {
		t.Errorf("nix ran: %q", calls)
	}
}

func TestRunReadsAPipedLooprailOnce(t *testing.T) {
	f := newNixFixture(t, "")
	pipe := filepath.Join(f.dir, "piped.toml")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	wrote := make(chan error, 1)
	go func() { wrote <- os.WriteFile(pipe, []byte(f.text("")), 0o600) }()
	t.Chdir(f.dir)
	var stdout, stderr bytes.Buffer
	code := Run(t.Context(), []string{"run", "--std", "--dir", filepath.Join(f.dir, "rd"), pipe, "{}"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d; stderr: %s", code, stderr.String())
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	if !f.marked() {
		t.Error("the step did not run")
	}
}

func TestWithPickedReplacesOnlyTheLooprailArgument(t *testing.T) {
	file := filepath.Join(".agents", "looprails", "checks.toml")
	args := []string{"--dir", "checks", "--web", "checks", `{"a":1}`}
	got := withPicked(args, runOptions{picked: "checks", path: file})
	want := []string{"--dir", "checks", "--web", file, `{"a":1}`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := withPicked(args, runOptions{path: file}); !reflect.DeepEqual(got, args) {
		t.Errorf("with nothing picked: %q", got)
	}
}

func TestDocsQuoteTheNixErrors(t *testing.T) {
	const dir = "<dir>"
	messages := []string{
		(&nixshell.MissingNixError{Tool: "nix"}).Error(),
		(&nixshell.NoShellFileError{Dir: dir}).Error(),
		(&nixshell.InspectError{Dir: dir, Err: errors.New("<reason>")}).Error(),
		errNixStdin.Error(),
	}
	for _, doc := range []string{filepath.Join("..", "..", "..", "README.md"), filepath.Join("..", "..", specdoc.Dir, "file.md")} {
		data, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range messages {
			if !strings.Contains(string(data), "`"+message+"`") {
				t.Errorf("%s does not quote %q", doc, message)
			}
		}
	}
}
