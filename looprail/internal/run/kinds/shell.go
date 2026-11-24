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

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// OutputsEnv names the file a shell step's commands write their outputs to,
// as KEY=value lines or one JSON object.
const OutputsEnv = "LOOPRAIL_OUTPUTS"

// CurrentRunDirEnv names the run folder.
const CurrentRunDirEnv = "LOOPRAIL_CURRENT_RUN_DIR"

// StateEnv names the file holding the run's state as one JSON object, and
// StateUpdatesEnv the file a shell step's commands write their changes of
// it to, as KEY=value and KEY+=value lines. A file with no [state] gets
// both, empty. A shell-gate gets no StateUpdatesEnv.
const (
	StateEnv        = "LOOPRAIL_STATE"
	StateUpdatesEnv = "LOOPRAIL_STATE_UPDATES"
)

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
	stateFile, updates, err := stateFiles(t, !gate)
	if err != nil {
		return engine.Result{Err: err}
	}
	env := append(os.Environ(), OutputsEnv+"="+outFile, CurrentRunDirEnv+"="+runDir, StateEnv+"="+stateFile)
	if updates != "" {
		env = append(env, StateUpdatesEnv+"="+updates)
	}
	accept := func(code int) bool {
		if gate {
			return slices.Contains(t.Step.AcceptExit, spec.Int(code))
		}
		return code == 0
	}
	for i, tpl := range t.Step.Commands {
		if slices.Contains(t.Done, i) {
			fmt.Fprintf(t.Output, "looprail: %s run[%d] exited 0 before the checkpoint; not running it again\n", t.Step.Name, i)
			continue
		}
		line, err := tpl.Shell(t.Scope)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("run[%d]: %w", i, err)}
		}
		code, tail, err := command(ctx, t, i, line, env, accept)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("run[%d] (%s): %w", i, t.Step.Run[i], err)}
		}
		if !accept(code) {
			msg := fmt.Sprintf("run[%d] (%s) exited %d", i, t.Step.Run[i], code)
			if gate {
				msg += fmt.Sprintf(", not in accept_exit %v", t.Step.AcceptExit)
			}
			return engine.Result{Err: &engine.CommandError{Msg: msg, Output: tail, Log: t.Log.Dir()}, Rejected: gate}
		}
		if updates != "" && code == 0 {
			if err := applyUpdates(t, updates, stateFile); err != nil {
				return engine.Result{Err: fmt.Errorf("run[%d] (%s): %s: %w", i, t.Step.Run[i], StateUpdatesEnv, err)}
			}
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

// command runs one command and returns its exit code and the end of its
// output. Its output goes to the task's output and to a file in the unit's
// folder, and the task's log gets a call record before it and a result
// record after. When the command fails, by an exit accept refuses, a kill
// or the end of ctx, its whole output goes into the log as one block of
// output records. The file is removed either way.
func command(ctx context.Context, t *engine.Task, i int, line string, env []string, accept func(int) bool) (int, string, error) {
	file, err := os.CreateTemp(t.Dir, "output-*.tmp")
	if err != nil {
		return 0, "", err
	}
	defer func() {
		file.Close()
		os.Remove(file.Name())
	}()
	call := logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: line, Data: logs.ShellCallData{Index: i}}
	t.Log.Write(call)
	t.Hear(call)
	if t.Changed != nil {
		t.Changed(engine.Change{Commands: []string{line}})
	}
	end := &tail{}
	out := io.MultiWriter(file, t.Output, end)
	cmd := exec.CommandContext(ctx, "sh", "-c", line)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = t.Cwd, env, out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killWait
	err = cmd.Run()
	code, text := 0, "exit 0"
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		code, text, err = -1, "timed out", ctx.Err()
	case ctx.Err() != nil:
		code, text, err = -1, "killed", ctx.Err()
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		code, err = exit.ExitCode(), nil
		text = fmt.Sprintf("exit %d", code)
	case errors.As(err, &exit):
		code, text = -1, "killed: "+exit.String()
	case err != nil:
		code, text = -1, "failed: "+err.Error()
	}
	t.Log.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindResult, Text: text, Data: logs.ShellResultData{Index: i, Exit: code}})
	if err == nil && accept(code) {
		return code, "", nil
	}
	if _, serr := file.Seek(0, io.SeekStart); serr != nil {
		fmt.Fprintf(t.Output, "looprail: %v\n", serr)
	} else if lerr := t.Log.Output(logs.Entry{Source: logs.SourceShell, Data: logs.ShellOutputData{Index: i}}, file); lerr != nil {
		fmt.Fprintf(t.Output, "looprail: %v\n", lerr)
	}
	if err != nil {
		return 0, "", err
	}
	return code, end.String(), nil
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

// stateFiles writes the unit's state file, and, when the step may change
// the state, its empty updates file, and returns their absolute paths.
func stateFiles(t *engine.Task, changes bool) (string, string, error) {
	stateFile, err := filepath.Abs(filepath.Join(t.Dir, "state.json"))
	if err != nil {
		return "", "", err
	}
	if err := writeState(t.State, stateFile); err != nil {
		return "", "", err
	}
	if !changes {
		return stateFile, "", nil
	}
	updates, err := filepath.Abs(filepath.Join(t.Dir, "state-updates"))
	if err != nil {
		return "", "", err
	}
	return stateFile, updates, os.WriteFile(updates, nil, 0o644)
}

// writeState writes the state as the unit sees it into path: one JSON
// object, or nothing for a file that declares no state.
func writeState(st *engine.State, path string) error {
	if len(st.Declared()) == 0 {
		return os.WriteFile(path, nil, 0o644)
	}
	b, err := json.Marshal(st.All())
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// applyUpdates applies the lines the commands wrote to the updates file,
// in order, then empties it and writes the state file again, so the
// commands after see the change. A line that fails stops there, naming its
// line, the state and the rule.
func applyUpdates(t *engine.Task, updates, stateFile string) error {
	data, err := os.ReadFile(updates)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := os.WriteFile(updates, nil, 0o644); err != nil {
		return err
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 16<<20)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		if err := applyUpdate(t, line); err != nil {
			if werr := writeState(t.State, stateFile); werr != nil {
				return werr
			}
			return fmt.Errorf("line %d: %w", n, err)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return writeState(t.State, stateFile)
}

// applyUpdate applies one KEY=value or KEY+=value line. A list, and an
// entry appended to one, are JSON; any other value is text, as in
// $LOOPRAIL_OUTPUTS.
func applyUpdate(t *engine.Task, line string) error {
	key, value, ok := strings.Cut(line, "=")
	if !ok {
		return fmt.Errorf("%q is not KEY=value or KEY+=value", line)
	}
	name, add := strings.CutSuffix(key, "+")
	d := t.File.StateDecl(name)
	if d == nil {
		return t.State.Set(name, value)
	}
	if add {
		entry, err := decodeJSON(value)
		if err != nil {
			return fmt.Errorf("state %s: an appended entry is written as JSON: %w", name, err)
		}
		return t.State.Append(name, []any{entry})
	}
	if d.Type == "list" {
		v, err := decodeJSON(value)
		if err != nil {
			return fmt.Errorf("state %s: a list is written as JSON: %w", name, err)
		}
		return t.State.Set(name, v)
	}
	v, err := d.FromText(value)
	if err != nil {
		return fmt.Errorf("state %s: %w", name, err)
	}
	return t.State.Set(name, v)
}

func decodeJSON(text string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("%q holds more than one JSON value", text)
	}
	return spec.Normalize(v), nil
}
