package scripting

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync/atomic"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/SkyG-Org/Looprail/looprail/internal/scripting/internal/convert"
)

// Script is a validated, compiled script. It is safe for concurrent Run, and no
// globals carry over from one run to the next.
type Script struct {
	name    string
	program *starlark.Program
}

// Result is one run's output. Value holds only JSON-shaped data.
type Result struct {
	Value  any
	Prints []string
	Steps  uint64
}

// JSON marshals Value. Key order is sorted; ints too large for int64 keep every
// digit.
func (r *Result) JSON() ([]byte, error) {
	return json.Marshal(r.Value)
}

func (s *Script) Name() string { return s.name }

// Surface lists, sorted, every name a script can reach: the built-ins of the
// language and nothing else. A change to it is a change to what scripts can do.
func Surface() []string {
	names := make([]string, 0, len(starlark.Universe))
	for name := range starlark.Universe {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Compile runs Validate, then compiles the program. It executes nothing.
func Compile(name string, src []byte) (*Script, error) {
	if err := Validate(name, src); err != nil {
		return nil, err
	}
	return compileProgram(name, src)
}

func compileProgram(name string, src []byte) (*Script, error) {
	_, program, err := starlark.SourceProgramOptions(&syntax.FileOptions{}, name, src, noPredeclared)
	if err != nil {
		return nil, validationError(name, []Diagnostic{syntaxDiagnostic(name, err)})
	}
	return &Script{name: name, program: program}, nil
}

// Run executes main once with input as its only argument, under the default
// limits changed by opts. Top-level code runs first, with fresh globals.
func (s *Script) Run(ctx context.Context, input any, opts ...Option) (*Result, error) {
	value, err := convert.Input(input)
	if err != nil {
		return nil, s.convertError(err)
	}
	return s.run(ctx, value, limitsFor(opts))
}

// RunJSON is Run for a JSON document. Trailing data is rejected: a single
// Decode would silently accept `{"a":1} {}`.
func (s *Script) RunJSON(ctx context.Context, input json.RawMessage, opts ...Option) (*Result, error) {
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, &Error{Kind: KindData, Script: s.name, Msg: "input: " + err.Error()}
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, &Error{Kind: KindData, Script: s.name, Msg: "input: unexpected data after the JSON value"}
	}
	return s.Run(ctx, value, opts...)
}

type runState struct {
	ctx    context.Context
	steps  atomic.Bool
	prints *prints
}

func (s *Script) run(ctx context.Context, input starlark.Value, lim limits) (*Result, error) {
	thread := &starlark.Thread{Name: s.name}
	captured := &prints{max: lim.maxPrintBytes, thread: thread}
	if lim.onPrint != nil {
		captured.on = *lim.onPrint
	}
	thread.Print = captured.print

	runCtx := ctx
	if lim.timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, lim.timeout)
		defer cancel()
	}
	state := &runState{ctx: runCtx, prints: captured}

	thread.SetMaxExecutionSteps(lim.maxSteps)
	thread.OnMaxSteps = func(th *starlark.Thread) {
		state.steps.Store(true)
		th.Cancel("too many steps")
	}
	stop := context.AfterFunc(runCtx, func() {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			thread.Cancel("timeout")
			return
		}
		thread.Cancel("cancelled")
	})
	defer stop()

	globals, err := s.program.Init(thread, starlark.StringDict{})
	if err != nil {
		return nil, s.evalError(err, state)
	}
	entry, ok := globals[entrypoint]
	if !ok {
		return nil, &Error{Kind: KindRuntime, Script: s.name, Msg: fmt.Sprintf("entrypoint %s is not defined", entrypoint)}
	}
	callable, ok := entry.(starlark.Callable)
	if !ok {
		return nil, &Error{Kind: KindRuntime, Script: s.name, Msg: fmt.Sprintf("entrypoint %s is not callable", entrypoint)}
	}

	value, err := starlark.Call(thread, callable, starlark.Tuple{input}, nil)
	if err != nil {
		return nil, s.evalError(err, state)
	}
	if captured.over {
		return nil, captured.limitError(s.name)
	}
	out, err := convert.Output(value, lim.maxOutputBytes, MaxDepth)
	if err != nil {
		return nil, s.convertError(err)
	}
	return &Result{
		Value:  out,
		Prints: captured.lines,
		Steps:  thread.ExecutionSteps(),
	}, nil
}

// evalError classifies a failed run. It never parses a message: starlark reports
// steps, prints, timeout and cancel as the same "computation cancelled", so the
// flags we set are the only evidence for steps and prints, and the context is
// checked after them.
func (s *Script) evalError(err error, state *runState) error {
	kind, limit := KindRuntime, ""
	ctxErr := state.ctx.Err()
	switch {
	case state.steps.Load():
		kind, limit = KindLimit, LimitSteps
	case state.prints.over:
		return state.prints.limitError(s.name)
	case ctxErr != nil && errors.Is(ctxErr, context.DeadlineExceeded):
		kind, limit = KindLimit, LimitTimeout
	case ctxErr != nil:
		kind = KindCancelled
	}

	failure := &Error{Kind: kind, Script: s.name, Limit: limit, Err: ctxErr}
	var evalErr *starlark.EvalError
	if errors.As(err, &evalErr) {
		for _, f := range evalErr.CallStack {
			failure.Frames = append(failure.Frames, Frame{Func: f.Name, Pos: position(f.Pos)})
		}
		failure.Msg = evalErr.Msg
		failure.Pos = innermostScriptPos(evalErr.CallStack)
		switch cause := evalErr.Unwrap(); {
		case failure.Err == nil:
			failure.Err = cause
		case cause != nil:
			failure.Err = errors.Join(failure.Err, cause)
		}
	} else if failure.Err == nil {
		failure.Err = err
	}
	if failure.Msg == "" {
		failure.Msg = err.Error()
	}
	return failure
}

func innermostScriptPos(stack starlark.CallStack) Position {
	for i := len(stack) - 1; i >= 0; i-- {
		if p := position(stack[i].Pos); p.Line != 0 {
			return p
		}
	}
	return Position{}
}

func (s *Script) convertError(err error) error {
	var ce *convert.Error
	if !errors.As(err, &ce) {
		return &Error{Kind: KindData, Script: s.name, Msg: err.Error(), Err: err}
	}
	kind := KindData
	if ce.Kind == convert.KindLimit {
		kind = KindLimit
	}
	return &Error{Kind: kind, Script: s.name, Msg: ce.Msg, Path: ce.Path, Limit: ce.Limit, Err: err}
}

// prints collects what a script prints. Going over the cap cancels the run, as
// print cannot return an error itself.
type prints struct {
	lines  []string
	n      int
	max    int
	over   bool
	thread *starlark.Thread
	on     func(string)
}

func (p *prints) print(_ *starlark.Thread, msg string) {
	if p.over {
		return
	}
	if p.max > 0 && p.n+len(msg) > p.max {
		p.over = true
		p.thread.Cancel("too much printed")
		return
	}
	p.lines = append(p.lines, msg)
	p.n += len(msg)
	if p.on != nil {
		p.on(msg)
	}
}

func (p *prints) limitError(script string) error {
	return &Error{
		Kind:   KindLimit,
		Script: script,
		Limit:  LimitPrints,
		Msg:    fmt.Sprintf("prints exceed the %d-byte limit", p.max),
	}
}
