package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/nixshell"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

const missingNix = "Missing Nix installation but enable_nix is on"

// nixMCPEnvFile asks TestNixMCPServer to serve and names where it writes its
// environment.
const nixMCPEnvFile = "NIX_MCP_ENV_FILE"

// recordingTool logs each call's arguments, one per line after a "call" line,
// writes NIX_STDERR to stderr and exits with NIX_EXIT.
const recordingTool = `#!/bin/sh
{
  echo call
  for arg in "$@"; do echo "$arg"; done
} >> "$NIX_CALLS"
printf '%s' "${NIX_STDERR:-}" >&2
exit ${NIX_EXIT:-0}
`

// enteringTool logs the call and runs what follows -c as nix develop does. It
// refuses to run inside its own shell, so a run that keeps re-entering fails
// instead of looping.
const enteringTool = `#!/bin/sh
echo call >> "$NIX_CALLS"
if [ -n "${IN_NIX_SHELL+set}" ]; then
  echo "nix ran inside the shell" >&2
  exit 99
fi
while [ "$1" != "-c" ]; do shift; done
shift
IN_NIX_SHELL=impure
export IN_NIX_SHELL
exec "$@"
`

type nixFixture struct {
	dir, bin, file, marker, calls string
}

// newNixFixture also sets this test's environment to that of a looprail
// started outside any Nix shell, with the fixture's tools first on PATH.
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
	t.Setenv("IN_NIX_SHELL", "")
	os.Unsetenv("IN_NIX_SHELL")
	t.Setenv(asCLIEnv, "1")
	t.Setenv("NIX_CALLS", f.calls)
	t.Setenv("PATH", f.bin+":"+os.Getenv("PATH"))
	return f
}

func (f nixFixture) text(config string) string {
	return "[metadata]\nspec_version = \"1.0.0\"\nname = \"nixed\"\ndescription = \"Marks a file.\"\n" + config + `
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

// process starts the test binary as looprail, in the project, with this
// test's environment.
func (f nixFixture) process(stdin io.Reader, args ...string) (stdout, stderr string, code int, err error) {
	self, err := os.Executable()
	if err != nil {
		return "", "", 0, err
	}
	cmd := exec.Command(self, args...)
	cmd.Dir = f.dir
	cmd.Stdin = stdin
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), errb.String(), exit.ExitCode(), nil
	}
	return out.String(), errb.String(), 0, err
}

func (f nixFixture) runArgs(rest ...string) []string {
	return slices.Concat([]string{"run", "--std", "--dir", filepath.Join(f.dir, "rd")}, rest)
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

func TestRunReentersThroughTheShellTool(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	flake := func(f nixFixture, argv []string) []string {
		return slices.Concat([]string{"develop", f.dir, "-c"}, argv)
	}
	for _, tt := range []struct {
		name       string
		shellFiles []string
		want       func(f nixFixture, argv []string) []string
	}{
		{"flake", []string{"flake.nix"}, flake},
		{"shell.nix", []string{"shell.nix"}, func(f nixFixture, argv []string) []string {
			words := make([]string, len(argv))
			for i, word := range argv {
				words[i] = tmpl.Quote(word)
			}
			return []string{filepath.Join(f.dir, "shell.nix"), "--run", strings.Join(words, " ")}
		}},
		{"flake wins over shell.nix", []string{"flake.nix", "shell.nix"}, flake},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newNixFixture(t, nixOn)
			for _, name := range tt.shellFiles {
				writeFile(t, filepath.Join(f.dir, name), "")
			}
			f.tool(t, "nix", recordingTool)
			f.tool(t, "nix-shell", recordingTool)
			t.Setenv("NIX_EXIT", "7")
			t.Setenv("NIX_STDERR", "the tool failed\n")
			args := f.runArgs(f.file, "{}")
			stdout, stderr, code, err := f.process(nil, args...)
			if err != nil {
				t.Fatal(err)
			}
			if code != 7 {
				t.Errorf("exit %d, want the tool's 7", code)
			}
			if stderr != "the tool failed\n" {
				t.Errorf("stderr = %q, want the tool's", stderr)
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
	stdout, stderr, code, err := f.process(nil, f.runArgs(f.file, "{}")...)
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

// A run served in a browser re-enters with its flag, so the run inside the
// shell serves the same page, and refuses a looprail from stdin as --std does.
func TestRunServedInABrowserReentersWithItsFlag(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const flag = "--web"
	f := newNixFixture(t, nixOn)
	writeFile(t, filepath.Join(f.dir, "flake.nix"), "")
	f.tool(t, "nix", recordingTool)
	args := []string{"run", flag, "--dir", filepath.Join(f.dir, "rd"), f.file, "{}"}
	if _, stderr, code, err := f.process(nil, args...); err != nil || code != 0 {
		t.Fatalf("exit %d, %v; stderr: %s", code, err, stderr)
	}
	want := [][]string{slices.Concat([]string{"develop", f.dir, "-c", self}, args)}
	if got := f.recorded(t); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	if f.marked() {
		t.Error("a step ran outside the shell")
	}
	os.Remove(f.calls)
	_, stderr, code, err := f.process(strings.NewReader(f.text(nixOn)), "run", flag, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || !strings.Contains(stderr, "cannot be read again inside the Nix shell") {
		t.Errorf("a looprail from stdin: exit %d, stderr %q", code, stderr)
	}
	if calls := f.recorded(t); calls != nil {
		t.Errorf("nix ran for a looprail from stdin: %q", calls)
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
			t.Setenv("PATH", f.bin)
			stdout, stderr, code, err := f.process(nil, f.runArgs(f.file, "{}")...)
			if err != nil {
				t.Fatal(err)
			}
			if code == 0 {
				t.Error("exit 0")
			}
			if want := "looprail: " + tt.want(f) + "\n"; stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
			if stdout != "" {
				t.Errorf("stdout = %q", stdout)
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
	_, stderr, code, err := f.process(strings.NewReader(f.text(nixOn)), f.runArgs("{}")...)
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

// A --set-file that is a pipe is read once, so the run refuses to enter the
// shell, as it does for a looprail from stdin.
func TestRunWithNixOnRefusesAPipedSetFile(t *testing.T) {
	f := newNixFixture(t, nixOn)
	writeFile(t, filepath.Join(f.dir, "flake.nix"), "")
	f.tool(t, "nix", recordingTool)
	pipe := filepath.Join(f.dir, "sets.json")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	wrote := make(chan error, 1)
	go func() { wrote <- os.WriteFile(pipe, []byte(`{"*": ["env.TOKEN=x"]}`), 0o600) }()
	_, stderr, code, err := f.process(nil, f.runArgs("--set-file", pipe, f.file, "{}")...)
	if err != nil {
		t.Fatal(err)
	}
	awaitPipeWriter(t, wrote)
	if code != 2 || !strings.Contains(stderr, errNixSetFile(pipe).Error()) {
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
	for _, tt := range []struct {
		name  string
		stdin bool
	}{
		{"looprail in a file", false},
		{"looprail on stdin", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newNixFixture(t, nixOn)
			writeFile(t, filepath.Join(f.dir, "flake.nix"), "")
			f.tool(t, "nix", recordingTool)
			t.Setenv("IN_NIX_SHELL", "impure")
			var stdin io.Reader
			args := f.runArgs(f.file, "{}")
			if tt.stdin {
				stdin = strings.NewReader(f.text(nixOn))
				args = f.runArgs("{}")
			}
			_, stderr, code, err := f.process(stdin, args...)
			if err != nil {
				t.Fatal(err)
			}
			if code != 0 {
				t.Fatalf("exit %d; stderr: %s", code, stderr)
			}
			if !f.marked() {
				t.Error("the step did not run")
			}
			if calls := f.recorded(t); calls != nil {
				t.Errorf("nix ran: %q", calls)
			}
		})
	}
}

func TestRunWithNixOffNeverLooksForNix(t *testing.T) {
	f := newNixFixture(t, "")
	f.tool(t, "nix", recordingTool)
	writeFile(t, filepath.Join(f.dir, "flake.nix"), "")
	_, stderr, code, err := f.process(nil, f.runArgs(f.file, "{}")...)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("exit %d; stderr: %s", code, stderr)
	}
	if !f.marked() {
		t.Error("the step did not run")
	}
	if calls := f.recorded(t); calls != nil {
		t.Errorf("nix ran: %q", calls)
	}
}

// TestNixMCPServer is the stdio server of
// TestEveryStepKindRunsInsideTheEnteredShell, which starts this test binary
// again.
func TestNixMCPServer(t *testing.T) {
	file := os.Getenv(nixMCPEnvFile)
	if file == "" {
		t.Skip("run by TestEveryStepKindRunsInsideTheEnteredShell")
	}
	if err := os.WriteFile(file, []byte(strings.Join(os.Environ(), "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "nix-env", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "ping"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil, nil
	})
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		t.Fatal(err)
	}
}

// TestEveryStepKindRunsInsideTheEnteredShell also runs as an MCP server's
// run, so it checks LOOPRAIL_VIA survives the re-execution into the shell
// and reaches no step.
func TestEveryStepKindRunsInsideTheEnteredShell(t *testing.T) {
	telemetryOn(t)
	t.Setenv(telemetry.EnvVia, string(telemetry.ViaMCP))
	f := newNixFixture(t, nixOn)
	writeFile(t, filepath.Join(f.dir, "flake.nix"), "")
	writeFile(t, filepath.Join(f.dir, "brief.md"), "Say done.\n")
	// The shell sets its own TMPDIR, as nix develop does; the run's declared
	// one must win over it. Looprail binds sockets in it, so its path is
	// short, as the shell's is, not under the test's long folder.
	shellTmp, err := os.MkdirTemp("", "nix-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(shellTmp) })
	f.tool(t, "nix", strings.Replace(enteringTool, "export IN_NIX_SHELL\n", "export IN_NIX_SHELL\nTMPDIR="+shellTmp+"\nexport TMPDIR\n", 1))
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	envFiles := map[string]string{}
	for _, step := range []string{"shell", "agent", "mcp"} {
		envFiles[step] = filepath.Join(f.dir, step+".env")
	}
	// The children are this test binary too, and must not start as looprail.
	writeFile(t, f.file, fmt.Sprintf(`[metadata]
spec_version = "1.0.0"
name = "nixed"
description = "Records what each kind of step sees."
%s
[config.tmpdirs]
TMPDIR = {}

[[step.shell]]
kind = "shell"
description = "Records its environment."
run = ["env > %s"]

[[step.agent]]
kind = "agent"
description = "Records its environment."
agent = { name = "recorder" }
env = { %s = "" }
brief = "brief.md"

[step.agent.outputs]
message = { description = "The message.", schema = { type = "string" } }

[[step.mcp]]
kind = "mcp"
description = "Records its environment."
command = [%q, "-test.run=^TestNixMCPServer$"]
env = { %s = "", %s = %q }
tool = "ping"
%s
`, nixOn, envFiles["shell"], asCLIEnv, self, asCLIEnv, nixMCPEnvFile, envFiles["mcp"], namedAgent("recorder", agentVector(t, "-reply", `{"message":"done"}`, "-env-file", envFiles["agent"]), "")))
	_, stderr, code, err := f.process(nil, f.runArgs(f.file, "{}")...)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("exit %d; stderr: %s", code, stderr)
	}
	if got := len(f.recorded(t)); got != 1 {
		t.Errorf("nix ran %d times, want once", got)
	}
	for step, file := range envFiles {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("%s step: %v", step, err)
			continue
		}
		if !slices.Contains(strings.Split(string(data), "\n"), "IN_NIX_SHELL=impure") {
			t.Errorf("%s step did not see IN_NIX_SHELL=impure:\n%s", step, data)
		}
		if bytes.Contains(data, []byte(telemetry.EnvVia+"=")) {
			t.Errorf("%s step saw %s:\n%s", step, telemetry.EnvVia, data)
		}
		var tmp string
		for line := range strings.Lines(string(data)) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "TMPDIR="); ok {
				tmp = v
			}
		}
		if tmp == shellTmp || !strings.HasPrefix(filepath.Base(filepath.Dir(tmp)), "lr-") {
			t.Errorf("%s step saw TMPDIR=%q, want the run's folder over the Nix shell's %s", step, tmp, shellTmp)
		}
	}
	wantFields(t, runEnd(t), map[string]any{"via": "mcp", "outcome": "passed"})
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
	awaitPipeWriter(t, wrote)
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
		errNixSetFile("<file>").Error(),
	}
	doc := filepath.Join("..", "..", "..", "docs", "guide", "nix-shell.md")
	data, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		// The run prints each with its looprail: prefix, which the doc may quote.
		if !strings.Contains(string(data), "`"+message+"`") && !strings.Contains(string(data), "`looprail: "+message+"`") {
			t.Errorf("%s does not quote %q", doc, message)
		}
	}
}

// TestTheEnteredShellKeepsTheSessionBus checks a run inside the Nix shell
// keeps DBUS_SESSION_BUS_ADDRESS, so its notifier finds the desktop.
func TestTheEnteredShellKeepsTheSessionBus(t *testing.T) {
	f := newNixFixture(t, nixOn)
	bus := filepath.Join(t.TempDir(), "bus")
	writeFile(t, f.file, "[metadata]\nspec_version = \"1.0.0\"\nname = \"nixed\"\ndescription = \"Writes the bus.\"\n"+nixOn+`
[[step.bus]]
kind = "shell"
description = "Writes the session bus's address."
run = ["printenv DBUS_SESSION_BUS_ADDRESS > `+bus+`"]
`)
	writeFile(t, filepath.Join(f.dir, "flake.nix"), "")
	f.tool(t, "nix", enteringTool)
	const addr = "unix:path=/run/user/1000/bus"
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	_, stderr, code, err := f.process(nil, f.runArgs(f.file, "{}")...)
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v; stderr: %s", code, err, stderr)
	}
	if len(f.recorded(t)) != 1 {
		t.Fatal("the run did not enter the shell")
	}
	got, err := os.ReadFile(bus)
	if err != nil || strings.TrimSpace(string(got)) != addr {
		t.Errorf("inside the shell DBUS_SESSION_BUS_ADDRESS is %q, %v; want %q", got, err, addr)
	}
}

// awaitPipeWriter waits for the goroutine that writes a FIFO to say how it
// ended, and fails the test if it does not within a time bound: a writer
// blocks until something opens the FIFO and reads it all.
func awaitPipeWriter(t *testing.T, wrote <-chan error) {
	t.Helper()
	select {
	case err := <-wrote:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the FIFO writer did not finish within 30s: nothing read the pipe to its end")
	}
}
