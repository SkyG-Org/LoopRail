package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/procgroup"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Script runs script steps (LRP-0047). Script saves the script under
// ScriptDir of the step's folder. A step on a builtin runtime runs
// in-process, as builtinRun says, with its runner in builtinRuntimes. For
// a step whose runtime is a [runtimes.<name>] of the file, Script runs the
// runtime's command with the saved script's path as its last argument and
// the rendered input as one JSON value on its stdin, and reads its stdout,
// up to maxStdout, as one JSON value, the result. The command's stderr goes
// to the step's output.log, and so does the start of its stdout when the
// result is rejected. Each attempt runs the command again, as a shell
// step's retry runs its commands.
type Script struct {
	// grace is how long a timed-out command's process group has between
	// SIGTERM and SIGKILL. Zero is termGrace.
	grace time.Duration
	// within makes each attempt's context under its timeout. Nil is
	// withTimeLimit.
	within timeLimit
	// maxSteps is the step budget of an attempt on the starlark runtime.
	// Zero is StarlarkMaxSteps.
	maxSteps uint64
}

// ScriptDir is the folder of a script step's folder that holds the script
// it runs, so that no name of a script file meets a file of the step's
// folder, and ScriptFile the script's name there when it is written inline.
const (
	ScriptDir  = "script"
	ScriptFile = "script"
)

// maxStdout is how much of an external runtime's standard output an attempt
// reads, and shownStdout how much of it output.log keeps when the result is
// rejected.
const (
	maxStdout   = 16 << 20
	shownStdout = 64 << 10
)

func (sc Script) Run(ctx context.Context, t *engine.Task) engine.Result {
	s := t.Step
	var compile func(Script, *spec.Step, string, []byte) (builtinScript, error)
	if s.ExternalRuntime == nil {
		compile = builtinRuntimes[s.Runtime]
	}
	if compile == nil && (s.ExternalRuntime == nil || len(s.ExternalRuntime.Command) == 0) {
		return engine.Result{Err: fmt.Errorf("runtime %q: looprail provides no builtin runtime of that name", s.Runtime)}
	}
	input, err := spec.RenderValue(s.ScriptInputValue(), t.Scope)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("input: %w", err)}
	}
	stdin, err := json.Marshal(input)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("input: %w", err)}
	}
	name := ScriptFile
	if s.ScriptPath != "" {
		// The file keeps its name, so a runtime that goes by its extension
		// still knows it.
		name = filepath.Base(s.ScriptPath)
	}
	path, err := filepath.Abs(filepath.Join(t.Dir, ScriptDir, name))
	if err != nil {
		return engine.Result{Err: err}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return engine.Result{Err: err}
	}
	if err := os.WriteFile(path, []byte(s.ScriptText), 0o644); err != nil {
		return engine.Result{Err: err}
	}
	log, err := os.OpenFile(filepath.Join(t.Dir, OutputLog), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return engine.Result{Err: err}
	}
	defer log.Close()
	if compile != nil {
		return sc.builtinRun(ctx, t, stdin, log, compile)
	}
	runDir, err := filepath.Abs(t.RunDir)
	if err != nil {
		return engine.Result{Err: err}
	}
	grace := sc.grace
	if grace == 0 {
		grace = termGrace
	}
	r := &scriptRun{
		t: t, argv: append(append([]string{}, s.ExternalRuntime.Command...), path), stdin: stdin,
		env: harness.MergeEnv(RunEnv(runDir), t.Tmpdirs.Env()), log: log, grace: grace,
	}
	return attempts(ctx, t, sc.timeLimit(), r.attempt)
}

// timeLimit is how an attempt is put under the step's timeout.
func (sc Script) timeLimit() timeLimit {
	if sc.within == nil {
		return withTimeLimit
	}
	return sc.within
}

// scriptRun is what every attempt of a script step shares.
type scriptRun struct {
	t     *engine.Task
	argv  []string
	stdin []byte
	env   []string
	log   *os.File
	grace time.Duration
}

// attempt runs the runtime's command once and reads its result. Any way it
// fails may pass next time, so each is retried.
func (r *scriptRun) attempt(ctx context.Context, a attempt) (engine.Result, bool) {
	t := r.t
	if a.of > 1 {
		fmt.Fprintf(r.log, "looprail: attempt %d of %d\n", a.n, a.of)
	}
	line := strings.Join(r.argv, " ")
	group, err := procgroup.New()
	if err != nil {
		return engine.Result{Err: err}, false
	}
	call := logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: line, Data: logs.ShellCallData{Attempt: a.logged()}}
	block := t.Log.Start(call)
	t.Hear(call)
	if t.Changed != nil {
		t.Changed(engine.Change{Commands: []string{line}})
	}
	fmt.Fprintf(r.log, "$ %s\n", line)
	start, err := r.log.Seek(0, io.SeekEnd)
	if err != nil {
		group.Release()
		return engine.Result{Err: err}, false
	}
	end := &tail{}
	stdout := &capped{max: maxStdout}
	cmd := exec.CommandContext(ctx, r.argv[0], r.argv[1:]...)
	cmd.Dir, cmd.Env = t.Cwd, r.env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(r.stdin), stdout, io.MultiWriter(r.log, t.Output, end)
	group.Join(cmd)
	var grace time.Duration
	if a.timeout != "" {
		grace = r.grace
	}
	stop := stopGroup(ctx, cmd, group, grace, a.stopped)
	err = cmd.Run()
	stop.ended()
	group.Release()
	code, failure, text := r.ended(ctx, a, stop, err)
	t.Log.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindResult, Block: block, Text: text, Data: logs.ShellResultData{Exit: code, Attempt: a.logged()}})
	if failure != "" {
		r.keepOutput(start, a)
		return engine.Result{Err: &engine.CommandError{Msg: failure, Output: end.String(), Log: t.Log.Dir()}}, true
	}
	var value any
	if stdout.over {
		err = fmt.Errorf("printed more than %d MiB; a script prints one JSON value, its result", maxStdout>>20)
	} else if value, err = scriptResult(stdout.buf.Bytes()); err == nil {
		var outputs map[string]any
		if outputs, err = scriptOutputs(t.Step, value, "printed"); err == nil {
			return engine.Result{Outputs: outputs}, false
		}
	}
	r.showStdout(stdout.buf.Bytes())
	fmt.Fprintf(r.log, "looprail: %v\n", err)
	r.keepOutput(start, a)
	return engine.Result{Err: &engine.CommandError{Msg: fmt.Sprintf("the runtime's command (%s) %v", line, err), Output: end.String(), Log: t.Log.Dir()}}, true
}

// ended says how the command ended: its exit code, what failed, "" when it
// exited 0, and the text of its result record.
func (r *scriptRun) ended(ctx context.Context, a attempt, stop *stopper, err error) (int, string, string) {
	line := strings.Join(r.argv, " ")
	var exit *exec.ExitError
	switch {
	case timedOut(ctx):
		text := "timed out after " + a.timeout
		if stop.killed == killedAfterGrace {
			text += fmt.Sprintf("; SIGKILL after %s, as SIGTERM did not stop it", r.grace)
		}
		return -1, fmt.Sprintf("the runtime's command (%s) %s", line, text), text
	case ctx.Err() != nil:
		return -1, fmt.Sprintf("the runtime's command (%s) was stopped: %v", line, ctx.Err()), "killed"
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		if exit.ExitCode() == 0 {
			return 0, "", "exit 0"
		}
		text := fmt.Sprintf("exit %d", exit.ExitCode())
		return exit.ExitCode(), fmt.Sprintf("the runtime's command (%s) exited %d", line, exit.ExitCode()), text
	case errors.As(err, &exit):
		text := "killed: " + exit.String()
		return -1, fmt.Sprintf("the runtime's command (%s) was terminated: %s", line, exit.String()), text
	case err != nil:
		return -1, fmt.Sprintf("the runtime's command (%s) failed to run: %v", line, err), "failed: " + err.Error()
	}
	return 0, "", "exit 0"
}

// keepOutput puts what the command wrote to output.log since start into the
// task's log, as a failed shell command's output is.
func (r *scriptRun) keepOutput(start int64, a attempt) {
	t := r.t
	finish, err := r.log.Seek(0, io.SeekEnd)
	if err != nil {
		fmt.Fprintf(t.Output, "looprail: %v\n", err)
		return
	}
	if err := t.Log.Output(logs.Entry{Source: logs.SourceShell, Data: logs.ShellOutputData{Attempt: a.logged()}}, io.NewSectionReader(r.log, start, finish-start)); err != nil {
		fmt.Fprintf(t.Output, "looprail: %v\n", err)
	}
}

// capped keeps what is written to it up to max bytes, and notes when more
// came. It takes the rest and drops it, so the command never blocks on its
// output.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); len(p) > room {
		c.over = true
		c.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return c.buf.Write(p)
}

// showStdout writes the start of what the command printed to output.log,
// up to shownStdout, so an author sees what the runtime rejected.
func (r *scriptRun) showStdout(out []byte) {
	if len(out) == 0 {
		return
	}
	fmt.Fprintln(r.log, "looprail: the command printed:")
	shown := out[:min(len(out), shownStdout)]
	r.log.Write(shown)
	if !bytes.HasSuffix(shown, []byte("\n")) {
		fmt.Fprintln(r.log)
	}
	if len(shown) < len(out) {
		fmt.Fprintf(r.log, "looprail: the rest of what it printed is cut, after %d KiB\n", shownStdout>>10)
	}
}

// scriptResult reads a script's standard output as exactly one JSON value.
func scriptResult(out []byte) (any, error) {
	if len(bytes.TrimSpace(out)) == 0 {
		return nil, errors.New("printed no JSON value; a script prints one JSON value, its result")
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("printed text that is not JSON: %v", err)
	}
	var next any
	switch err := dec.Decode(&next); {
	case err == nil:
		return nil, errors.New("printed more than one JSON value; a script prints one JSON value, its result")
	case err != io.EOF:
		return nil, fmt.Errorf("printed text that is not JSON after its JSON value: %v", err)
	}
	return spec.Normalize(v), nil
}

// scriptOutputs checks a script's result against the outputs its step
// declares: an object that holds exactly them, each by its schema. A step
// that declares none ignores the result. gave says how the script gave its
// result, as printed or returned.
func scriptOutputs(s *spec.Step, value any, gave string) (map[string]any, error) {
	if len(s.Outputs) == 0 {
		return nil, nil
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s %s, not an object holding the outputs %s", gave, jsonKind(value), strings.Join(slices.Sorted(maps.Keys(s.Outputs)), ", "))
	}
	out, err := spec.CheckOutputs(s.Outputs, obj)
	if err != nil {
		return nil, fmt.Errorf("%s a result that does not match the outputs: %w", gave, err)
	}
	return out, nil
}

func jsonKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case string:
		return "a string"
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	}
	return "a number"
}
