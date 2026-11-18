// Package kinds holds the runners for each step kind.
package kinds

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// OutputsEnv names the file a shell step's commands write their outputs to,
// as KEY=value lines or one JSON object.
const OutputsEnv = "NBOT_LR_OUTPUTS"

// RunDirEnv names the run folder.
const RunDirEnv = "NBOT_LR_RUN_DIR"

const killWait = 5 * time.Second

// Shell runs shell and shell-gate steps: each command in order through
// sh -c, stopping at the first that fails.
type Shell struct{}

func (Shell) Run(ctx context.Context, t *engine.Task) engine.Result {
	gate := t.Step.Kind == spec.KindShellGate
	outFile, err := filepath.Abs(filepath.Join(t.Dir, "outputs"))
	if err != nil {
		return engine.Result{Err: err}
	}
	if err := os.WriteFile(outFile, []byte(t.Prefill), 0o644); err != nil {
		return engine.Result{Err: err}
	}
	runDir, err := filepath.Abs(t.RunDir)
	if err != nil {
		return engine.Result{Err: err}
	}
	env := append(append(os.Environ(), spec.EnvPair(OutputsEnv, outFile)...), spec.EnvPair(RunDirEnv, runDir)...)
	for i, tpl := range t.Step.Commands {
		if slices.Contains(t.Done, i) {
			fmt.Fprintf(t.Output, "looprail: %s run[%d] exited 0 before the checkpoint; not running it again\n", t.Step.Name, i)
			continue
		}
		line, err := tpl.Shell(t.Scope)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("run[%d]: %w", i, err)}
		}
		code, tail, err := command(ctx, t, i, line, env)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("run[%d] (%s): %w", i, t.Step.Run[i], err)}
		}
		failed := func(msg string) error {
			return &engine.CommandError{Msg: msg, Output: tail, Log: logPath(t, i)}
		}
		switch {
		case gate && !slices.Contains(t.Step.AcceptExit, spec.Int(code)):
			return engine.Result{Err: failed(fmt.Sprintf("run[%d] (%s) exited %d, not in accept_exit %v", i, t.Step.Run[i], code, t.Step.AcceptExit)), Rejected: true}
		case !gate && code != 0:
			return engine.Result{Err: failed(fmt.Sprintf("run[%d] (%s) exited %d", i, t.Step.Run[i], code))}
		}
		if t.CommandDone != nil && code == 0 {
			written, err := os.ReadFile(outFile)
			if err != nil {
				return engine.Result{Err: err}
			}
			t.CommandDone(i, string(written))
		}
	}
	outputs, err := readOutputs(outFile, t.Step.Out)
	if err != nil {
		return engine.Result{Err: err}
	}
	return engine.Result{Outputs: outputs, Accepted: gate}
}

// The end of a failed command's output its error carries.
const (
	tailLines = 80
	tailBytes = 8 << 10
)

func logPath(t *engine.Task, i int) string {
	p := filepath.Join(t.Dir, fmt.Sprintf("run-%d.log", i))
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// tail keeps the end of what is written to it.
type tail struct{ buf []byte }

func (w *tail) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	if len(w.buf) > 2*tailBytes {
		// One byte over tailBytes, so String still sees that the start was cut.
		w.buf = append(w.buf[:0], w.buf[len(w.buf)-tailBytes-1:]...)
	}
	return len(p), nil
}

// String is the last tailLines lines, in at most tailBytes, without a line
// cut short at the start.
func (w *tail) String() string {
	b := w.buf
	if len(b) > tailBytes {
		b = b[len(b)-tailBytes:]
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > tailLines {
		lines = lines[len(lines)-tailLines:]
	}
	return strings.Join(lines, "\n")
}

// command runs one command, with its output going to a log in the unit's
// folder and to the task's output, and returns its exit code and the end of
// its output.
func command(ctx context.Context, t *engine.Task, i int, line string, env []string) (int, string, error) {
	log, err := os.Create(filepath.Join(t.Dir, fmt.Sprintf("run-%d.log", i)))
	if err != nil {
		return 0, "", err
	}
	defer log.Close()
	fmt.Fprintf(log, "$ %s\n", line)
	if t.Command != nil {
		t.Command(line)
	}
	if t.Changed != nil {
		t.Changed(engine.Change{Commands: []string{line}})
	}
	end := &tail{}
	out := io.MultiWriter(log, t.Output, end)
	cmd := exec.CommandContext(ctx, "sh", "-c", line)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = t.Cwd, env, out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killWait
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return 0, "", ctx.Err()
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		fmt.Fprintf(log, "exit %d\n", exit.ExitCode())
		return exit.ExitCode(), end.String(), nil
	case err != nil:
		return 0, "", err
	}
	fmt.Fprintln(log, "exit 0")
	return 0, "", nil
}

func readOutputs(path string, decls map[string]*spec.Decl) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	values, err := parseOutputs(data, decls)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", OutputsEnv, err)
	}
	if len(decls) == 0 && len(values) == 0 {
		return nil, nil
	}
	return spec.CheckOutputs(decls, values)
}

func parseOutputs(data []byte, decls map[string]*spec.Decl) (map[string]any, error) {
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		values := map[string]any{}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&values); err != nil {
			return nil, fmt.Errorf("not a JSON object: %w", err)
		}
		return values, nil
	}
	values := map[string]any{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 16<<20)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d is not KEY=value", n)
		}
		d, ok := decls[key]
		if !ok {
			return nil, fmt.Errorf("output %s is not declared", key)
		}
		v, err := d.FromText(value)
		if err != nil {
			return nil, fmt.Errorf("output %s: %w", key, err)
		}
		values[key] = v
	}
	return values, sc.Err()
}
