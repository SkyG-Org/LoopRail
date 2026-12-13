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
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/procgroup"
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
// both, empty. A shell-gate gets no StateUpdatesEnv, not even one looprail
// inherited from a step of another run.
const (
	StateEnv        = "LOOPRAIL_STATE"
	StateUpdatesEnv = "LOOPRAIL_STATE_UPDATES"
)

// Shell runs shell and shell-gate steps: each command in order through
// sh -c, stopping at the first that fails, and all of them again for each
// retry the step has.
type Shell struct {
	// grace is how long a timed-out command's process group has between
	// SIGTERM and SIGKILL. Zero is termGrace.
	grace time.Duration
	// within makes each attempt's context under its timeout. Nil is
	// withTimeLimit.
	within timeLimit
}

func (sh Shell) Run(ctx context.Context, t *engine.Task) engine.Result {
	gate := t.Step.Kind == spec.KindShellGate
	list := commandList{field: "run", texts: t.Step.Run, render: func(i int) (string, error) { return t.Step.Commands[i].Shell(t.Scope) }}
	r, err := newShellRun(t, list, sh.grace, gate, !gate)
	if err != nil {
		return engine.Result{Err: err}
	}
	defer r.close()
	within := sh.within
	if within == nil {
		within = withTimeLimit
	}
	return attempts(ctx, t, within, r.attempt)
}

// commandList is the commands a step runs in order through sh -c: the field
// that holds them, as messages name it, such as run, the commands as
// written, and what renders command i under the shell quoting rules.
type commandList struct {
	field  string
	texts  []string
	render func(i int) (string, error)
}

// newShellRun prepares t's step to run list: its outputs file, its state
// file, its output.log and the environment of its commands. A gate accepts
// the exits its accept_exit lists, and any other step 0 alone. A step that
// changes the state gets StateUpdatesEnv; any other gets none, not even
// one looprail inherited from a step of another run. Close what it returns
// once the step is through.
func newShellRun(t *engine.Task, list commandList, grace time.Duration, gate, changes bool) (*shellRun, error) {
	outFile, err := filepath.Abs(filepath.Join(t.Dir, "outputs"))
	if err != nil {
		return nil, err
	}
	runDir, err := filepath.Abs(t.RunDir)
	if err != nil {
		return nil, err
	}
	stateFile, updates, err := stateFiles(t, changes)
	if err != nil {
		return nil, err
	}
	if grace == 0 {
		grace = termGrace
	}
	servers, err := MCPServersFromEnv()
	if err != nil {
		return nil, err
	}
	sec := stepSecrets(t.Step, servers)
	if sec != nil {
		t.Log.Hide(sec.Hide)
	}
	log, err := os.OpenFile(filepath.Join(t.Dir, OutputLog), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	r := &shellRun{t: t, list: list, outFile: outFile, grace: grace, gate: gate, stateFile: stateFile, updates: updates, log: log, secrets: sec}
	// A run started by another run's shell step inherits that step's
	// StateUpdatesEnv, which a step that changes no state must not get.
	inherited := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, StateUpdatesEnv+"=") })
	inherited = harness.MergeEnv(inherited, t.Tmpdirs.Env())
	r.env = append(inherited, OutputsEnv+"="+outFile, CurrentRunDirEnv+"="+runDir, StateEnv+"="+stateFile)
	if updates != "" {
		r.env = append(r.env, StateUpdatesEnv+"="+updates)
	}
	return r, nil
}

// OutputLog is the file in a shell step's folder that holds the output of
// all the commands it ran, appended as they write.
const OutputLog = engine.OutputLog

// shellRun is what every attempt of a step that runs a commandList shares:
// a shell or shell-gate step, or a wait on until.command.
type shellRun struct {
	t       *engine.Task
	list    commandList
	outFile string
	env     []string
	grace   time.Duration
	gate    bool
	// stateFile holds the state as the step started, and updates is the
	// file the commands write their changes to, empty for a step that
	// changes no state.
	stateFile string
	updates   string
	// log is the unit's output.log, and secrets what hides the values of
	// the variables the step is given in it, nil for none.
	log     *os.File
	secrets *secrets
}

func (r *shellRun) close() { r.log.Close() }

// note writes a line of looprail's own into output.log.
func (r *shellRun) note(format string, args ...any) {
	w := r.logWriter()
	fmt.Fprintf(w, format+"\n", args...)
	closeLog(w)
}

// logWriter is what writes into output.log: the file itself, or, when the
// step has secrets, a writer that hides them and must be closed with
// closeLog.
func (r *shellRun) logWriter() io.Writer {
	if r.secrets == nil {
		return r.log
	}
	return &hidingWriter{hide: r.secrets.Hide, w: r.log}
}

func closeLog(w io.Writer) {
	if h, ok := w.(*hidingWriter); ok {
		h.Close()
	}
}

func (r *shellRun) accept(code int) bool {
	if r.gate {
		return slices.Contains(r.t.Step.AcceptExit, spec.Int(code))
	}
	return code == 0
}

// attempt runs a shell or shell-gate step's commands once: the first
// attempt skips the commands the checkpoint says passed, and a retry runs
// them all.
func (r *shellRun) attempt(ctx context.Context, a attempt) (engine.Result, bool) {
	return r.runAll(ctx, a, a.n == 1)
}

// runAll runs the commands once, in order, stopping at the first that
// fails, and says whether a retry may mend a failure: a command that failed
// may pass next time, a template that does not render will not. With keep
// it skips the commands the checkpoint says passed, from the outputs file
// they left; without, it runs them all, from a fresh outputs file, and has
// the checkpoint forget the commands earlier attempts passed.
func (r *shellRun) runAll(ctx context.Context, a attempt, keep bool) (engine.Result, bool) {
	t := r.t
	prefill, done := t.Prefill, t.Done
	if !keep {
		prefill, done = "", nil
		if t.CommandsReset != nil {
			t.CommandsReset()
		}
		// A failed command may have left changes behind; a retry starts
		// with none, as it starts with a fresh outputs file.
		if r.updates != "" {
			if err := os.WriteFile(r.updates, nil, 0o644); err != nil {
				return engine.Result{Err: err}, false
			}
		}
	}
	if err := os.WriteFile(r.outFile, []byte(prefill), 0o644); err != nil {
		return engine.Result{Err: err}, false
	}
	if a.of > 1 {
		r.note("looprail: attempt %d of %d", a.n, a.of)
	}
	field := r.list.field
	for i, text := range r.list.texts {
		if slices.Contains(done, i) {
			fmt.Fprintf(t.Output, "looprail: %s %s[%d] exited 0 before the checkpoint; not running it again\n", t.Step.Name, field, i)
			r.note("looprail: %s[%d] exited 0 before the checkpoint; not running it again", field, i)
			continue
		}
		line, err := r.list.render(i)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("%s[%d]: %w", field, i, err)}, false
		}
		c := r.command(ctx, a, i, line)
		if c.timedOut != "" {
			msg := fmt.Sprintf("%s[%d] (%s) %s", field, i, text, c.timedOut)
			return engine.Result{Err: &engine.CommandError{Msg: msg, Output: c.tail, Log: t.Log.Dir()}}, true
		}
		if c.err != nil {
			return engine.Result{Err: fmt.Errorf("%s[%d] (%s): %w", field, i, text, c.err)}, true
		}
		if !r.accept(c.code) {
			msg := fmt.Sprintf("%s[%d] (%s) exited %d", field, i, text, c.code)
			var outputs map[string]any
			if r.gate {
				msg += fmt.Sprintf(", not in accept_exit %v", t.Step.AcceptExit)
				// A rejection keeps the outputs written so far, when they
				// check out.
				outputs, _ = readOutputs(r.outFile, t.Step.Out)
			}
			return engine.Result{Err: &engine.CommandError{Msg: msg, Output: c.tail, Log: t.Log.Dir()}, Rejected: r.gate, Outputs: outputs}, true
		}
		if c.code == 0 {
			if err := r.commandDone(i); err != nil {
				return engine.Result{Err: fmt.Errorf("%s[%d] (%s): %w", field, i, text, err)}, false
			}
		}
	}
	outputs, err := readOutputs(r.outFile, t.Step.Out)
	if err != nil {
		return engine.Result{Err: err}, false
	}
	return engine.Result{Outputs: outputs, Accepted: r.gate}, false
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

// ran is how one command ended: its exit code, the end of its output when
// it failed, the error that kept it from exiting by itself, or, when its
// attempt timed out, what the log says of that.
type ran struct {
	code     int
	tail     string
	err      error
	timedOut string
}

// command runs one command. Its output goes to the task's output and to
// the unit's output.log, after a line that names the command, and the
// task's log gets a call record before it and a result record after. When
// the command fails, by an exit accept refuses, a kill, a timeout or the
// end of ctx, its whole output, as output.log holds it, goes into the log
// as one block of output records.
//
// The command runs in a procgroup.Group, which dies with looprail, and a
// stopper ends the group as ctx ends.
func (r *shellRun) command(ctx context.Context, a attempt, i int, line string) ran {
	t := r.t
	group, err := procgroup.New()
	if err != nil {
		return ran{err: err}
	}
	call := logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: line, Data: logs.ShellCallData{Index: i, Attempt: a.logged()}}
	block := t.Log.Start(call)
	t.Hear(call)
	if t.Changed != nil {
		t.Changed(engine.Change{Commands: []string{line}})
	}
	r.note("$ %s", line)
	a.shows(func(w *engine.Wait) { w.Command = line })
	start, err := r.log.Seek(0, io.SeekEnd)
	if err != nil {
		group.Release()
		return ran{err: err}
	}
	file := r.logWriter()
	end := &tail{}
	out := io.MultiWriter(file, t.Output, end)
	cmd := shellCommand(ctx, line)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = t.Cwd, r.env, out, out
	group.Join(cmd)
	var grace time.Duration
	if a.timeout != "" {
		grace = r.grace
	}
	stop := stopGroup(ctx, cmd, group, grace, a.stopped)
	err = cmd.Run()
	stop.ended()
	group.Release()
	closeLog(file)
	res := ran{}
	text := "exit 0"
	var exit *exec.ExitError
	switch {
	case timedOut(ctx):
		res.code, res.timedOut = -1, "timed out after "+a.timeout
		text = res.timedOut
		if stop.killed == killedAfterGrace {
			text += fmt.Sprintf("; SIGKILL after %s, as SIGTERM did not stop it", r.grace)
		}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		res.code, res.err, text = -1, ctx.Err(), "timed out"
	case ctx.Err() != nil:
		res.code, res.err, text = -1, ctx.Err(), "killed"
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		res.code = exit.ExitCode()
		text = fmt.Sprintf("exit %d", res.code)
	case errors.As(err, &exit):
		res.code, res.err, text = -1, err, "killed: "+exit.String()
	case err != nil:
		res.code, res.err, text = -1, err, "failed: "+err.Error()
	}
	t.Log.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindResult, Block: block, Text: text, Data: logs.ShellResultData{Index: i, Exit: res.code, Attempt: a.logged()}})
	if res.err == nil && res.timedOut == "" && r.accept(res.code) {
		return res
	}
	finish, serr := r.log.Seek(0, io.SeekEnd)
	if serr != nil {
		fmt.Fprintf(t.Output, "looprail: %v\n", serr)
	} else if lerr := t.Log.Output(logs.Entry{Source: logs.SourceShell, Data: logs.ShellOutputData{Index: i, Attempt: a.logged()}}, io.NewSectionReader(r.log, start, finish-start)); lerr != nil {
		fmt.Fprintf(t.Output, "looprail: %v\n", lerr)
	}
	if res.err == nil {
		res.tail = end.String()
	}
	return res
}

func readOutputs(path string, decls map[string]*spec.Declaration) (map[string]any, error) {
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

func parseOutputs(data []byte, decls map[string]*spec.Declaration) (map[string]any, error) {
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
		v, err := d.Schema.FromText(value)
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
	if err := writeStateFile(t.State, stateFile); err != nil {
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

// writeStateFile writes the state as the unit sees it into path: one JSON
// object, or nothing for a file that declares no state.
func writeStateFile(st *engine.State, path string) error {
	if len(st.Declared()) == 0 {
		return os.WriteFile(path, nil, 0o644)
	}
	b, err := json.Marshal(st.All())
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// commandDone applies the lines command i wrote to the updates file, in
// order, and records that it exited 0 with the outputs it left. The
// checkpoint saves both in one write, so a continued run never runs the
// command again on the state it changed. It empties the updates file and
// writes the state file again, so the commands after see the change. A line
// that fails stops there, naming its line, the state and the rule: the
// lines before it hold, and the command is not recorded.
func (r *shellRun) commandDone(i int) error {
	t := r.t
	written, err := os.ReadFile(r.outFile)
	if err != nil {
		return err
	}
	var ops []engine.StateOp
	var lines []int
	var bad error
	if r.updates != "" {
		ops, lines, bad = readUpdates(t.File, r.updates)
	}
	if len(ops) == 0 && bad == nil {
		if t.CommandDone != nil {
			t.CommandDone(i, string(written))
		}
		return nil
	}
	if len(ops) > 0 {
		var n int
		if bad != nil {
			n, err = t.State.Change(ops)
		} else {
			n, err = t.State.CommandDone(i, string(written), ops)
		}
		if err != nil {
			bad = fmt.Errorf("line %d: %w", lines[min(n, len(lines)-1)], err)
		}
	}
	if err := writeStateFile(t.State, r.stateFile); err != nil {
		return err
	}
	if bad != nil {
		return fmt.Errorf("%s: %w", StateUpdatesEnv, bad)
	}
	return nil
}

// readUpdates reads the KEY=value and KEY+=value lines of the updates file
// as ops on the state of f, with the line of each, then empties it. A line
// that does not read stops there, with the ops before it and the error
// naming its line.
func readUpdates(f *spec.File, updates string) ([]engine.StateOp, []int, error) {
	data, err := os.ReadFile(updates)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return nil, nil, err
	}
	if err := os.WriteFile(updates, nil, 0o644); err != nil {
		return nil, nil, err
	}
	var ops []engine.StateOp
	var lines []int
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 16<<20)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		op, err := readUpdate(f, line)
		if err != nil {
			return ops, lines, fmt.Errorf("line %d: %w", n, err)
		}
		ops, lines = append(ops, op), append(lines, n)
	}
	return ops, lines, sc.Err()
}

// readUpdate reads one KEY=value or KEY+=value line. An entry appended to a
// list is JSON; any other value is read by the schema's text rule, as in
// $LOOPRAIL_OUTPUTS. An entry f does not declare is set to the text, which
// the state's check refuses.
func readUpdate(f *spec.File, line string) (engine.StateOp, error) {
	key, value, ok := strings.Cut(line, "=")
	if !ok {
		return engine.StateOp{}, fmt.Errorf("%q is not KEY=value or KEY+=value", line)
	}
	name, add := strings.CutSuffix(key, "+")
	d := f.StateDecl(name)
	if d == nil {
		return engine.StateOp{Op: spec.StateSet, Name: name, Value: value}, nil
	}
	if add {
		entry, err := decodeJSON(value)
		if err != nil {
			return engine.StateOp{}, fmt.Errorf("state %s: an appended entry is written as JSON: %w", name, err)
		}
		return engine.StateOp{Op: spec.StateAppend, Name: name, Value: []any{entry}}, nil
	}
	v, err := d.Schema.FromText(value)
	if err != nil {
		return engine.StateOp{}, fmt.Errorf("state %s: %w", name, err)
	}
	return engine.StateOp{Op: spec.StateSet, Name: name, Value: v}, nil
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
