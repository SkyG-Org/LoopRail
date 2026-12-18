package flow

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// runBlock runs a looprail step: the looprail it names, once, or once per
// for_each item, each in a run folder of its own inside the unit's folder.
type runBlock struct {
	slots   *engine.Slots
	kinds   *engine.KindSlots
	gate    *engine.Gate
	tally   *engine.Tally
	runners map[string]engine.Runner
	rec     *rundir.Record
	cont    bool
	front   Front
	output  io.Writer
	track   *tracker
	gone    func() bool
	// operator is the run's, which the looprail's runs share.
	operator Operator
	// nobody is the run's when it is unattended, which the looprail's runs
	// inherit, and nil otherwise.
	nobody *nobody
	// noSignIn is the run's NoSignIn, which the looprail's runs inherit.
	noSignIn bool
	// authDir and redirect are the run's, which the looprail's runs sign
	// in with.
	authDir, redirect string
	// harnesses are the run's checks and sign-ins of agent harnesses,
	// which the looprail's runs share.
	harnesses *harnessauth.Session
}

func (b *runBlock) Run(ctx context.Context, t *engine.Task) engine.Result {
	s := t.Step
	if s.Child == nil {
		return engine.Result{Err: fmt.Errorf("%s was not loaded", s.Looprail)}
	}
	child := s.WithOverrides(t.Item)
	static, err := childInputs(child, t)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("%s: %w", s.Looprail, err)}
	}
	prefix := s.Name
	looped := fmt.Sprintf("%s@%d", s.Name, max(t.Loop, 1))
	place := engine.Place{Step: s.Name}
	if t.HasItem {
		prefix = fmt.Sprintf("%s[%d]", s.Name, t.Index)
		looped = fmt.Sprintf("%s[%d]", looped, t.Index)
		i := t.Index
		place.Item = &i
	}
	// The child continues only in the loop the parent's checkpoint left
	// active: a new loop, a retry or a redone step starts it afresh.
	mode := Fresh
	if b.cont && t.Resume {
		mode = Continue
	}
	dir := filepath.Join(t.Dir, "run")
	var report Report
	var op func(OperatorSeat) Operator
	if b.operator != nil {
		op = func(OperatorSeat) Operator { return childOperator{op: b.operator, prefix: prefix + "/"} }
	}
	code, err := Run(ctx, Config{
		File: child, Static: static, Dir: dir, Mode: mode,
		Front: prefixed{f: b.front, prefix: prefix + "/", looped: looped + "/", tally: b.tally, rec: b.rec, dir: engine.InRunDir(t.RunDir, dir)}, Output: b.output, Slots: b.slots, KindSlots: b.kinds, Gate: b.gate, Tally: b.tally,
		Pool: t.Pool, Within: append(slices.Clone(t.Within), place), runners: b.runners, track: b.track, Gone: b.gone, Report: &report,
		operator: op, child: true, tmpdirs: t.Tmpdirs, Unattended: b.nobody != nil, NoSignIn: b.noSignIn, nobody: b.nobody.under(prefix + "/"),
		AuthDir: b.authDir, redirect: b.redirect, harnesses: b.harnesses,
	})
	if err != nil {
		return engine.Result{Err: fmt.Errorf("%s: %w", s.Looprail, err)}
	}
	outputs := report.Outputs
	if code != 0 {
		return engine.Result{Err: fmt.Errorf("%s exited %d; its record is in %s", s.Looprail, code, dir), Outputs: outputs}
	}
	return engine.Result{Outputs: outputs}
}

// childInputs are the static inputs of the looprail a looprail step runs: the
// item's fields of the same names (an item that is not an object is the
// field item), or without for_each the run's own inputs of the same names.
func childInputs(child *spec.File, t *engine.Task) (map[string]any, error) {
	given := map[string]any{}
	fields, ok := t.Item.(map[string]any)
	if !ok {
		fields = map[string]any{"item": t.Item}
	}
	for _, in := range child.Static {
		if t.HasItem {
			if v, ok := fields[in.Name]; ok {
				given[in.Name] = v
			}
			continue
		}
		v, ok, err := t.Scope.Resolve(tmpl.Ref{Parts: []string{"inputs", in.Name}})
		if err == nil && ok {
			given[in.Name] = v
		}
	}
	values, errs := child.CheckInputs(given)
	if len(errs) > 0 {
		msgs := make([]string, len(errs))
		for i, e := range errs {
			msgs[i] = e.Error()
		}
		return nil, errors.New(strings.Join(msgs, "; "))
	}
	return values, nil
}

// prefixed shows a child run's steps and questions under the looprail step's
// name, as run[0]/code. The child's own record keeps the plain names.
type prefixed struct {
	f      Front
	prefix string
	// looped is prefix with the looprail step's loop, as run@2[0]/, which
	// the step events carry in their LoopPath.
	looped string
	// tally is the parent run's, whose total the step events carry and
	// whose record rec keeps.
	tally *engine.Tally
	rec   *rundir.Record
	// dir is the child's run folder relative to the parent's, which the
	// log paths of the child's step events are made relative to.
	dir string
}

func (p prefixed) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	q.Step = p.prefix + q.Step
	return p.f.Ask(ctx, q)
}

// Revise passes a revision of the child's question on with the looprail
// step's prefix, as Ask does.
func (p prefixed) Revise(q engine.Question) {
	if rv, ok := p.f.(engine.Reviser); ok {
		q.Step = p.prefix + q.Step
		rv.Revise(q)
	}
}

func (p prefixed) Changed(ev engine.Event, steps []engine.StepState) {
	var st *engine.StepState
	for i := range steps {
		if steps[i].Name == ev.Step {
			st = &steps[i]
		}
	}
	p.ChildChanged(ev, st)
}

func (p prefixed) ChildChanged(ev engine.Event, st *engine.StepState) {
	if ev.LoopPath == "" {
		ev.LoopPath = ev.Step
	}
	ev.Step, ev.LoopPath, ev.Run = p.prefix+ev.Step, p.looped+ev.LoopPath, p.tally.Total()
	if ev.Log != "" {
		ev.Log = path.Join(p.dir, ev.Log)
	}
	if ev.OutputLog != "" {
		ev.OutputLog = path.Join(p.dir, ev.OutputLog)
	}
	if ev.StartState != "" {
		ev.StartState = path.Join(p.dir, ev.StartState)
	}
	p.rec.SetChanges(ev.Run)
	if co, ok := p.f.(ChildObserver); ok {
		co.ChildChanged(ev, st)
		return
	}
	p.f.Changed(ev, nil)
}

func (p prefixed) RunInputs(prefix string, inputs map[string]any) {
	if io, ok := p.f.(InputsObserver); ok {
		io.RunInputs(p.prefix+prefix, inputs)
	}
}

// RunState passes a run's state on with the looprail step's prefix and
// loop in front, and the step of the change that made it prefixed.
func (p prefixed) RunState(prefix, loopPath string, state map[string]any, by *engine.StateChange) {
	so, ok := p.f.(StateObserver)
	if !ok {
		return
	}
	if by != nil {
		c := *by
		c.Step = p.prefix + c.Step
		by = &c
	}
	so.RunState(p.prefix+prefix, p.looped+loopPath, state, by)
}

func (p prefixed) Live(step string, item *int, kind engine.LiveKind, text string) {
	if l, ok := p.f.(engine.LiveObserver); ok {
		l.Live(p.prefix+step, item, kind, text)
	}
}

// Record passes a record of the child's log on with the looprail step's
// prefix on its step: the child run itself shows as the looprail step.
func (p prefixed) Record(r logs.Record) {
	ro, ok := p.f.(RecordObserver)
	if !ok {
		return
	}
	if r.Step == "" {
		r.Step = strings.TrimSuffix(p.prefix, "/")
	} else {
		r.Step = p.prefix + r.Step
	}
	ro.Record(r)
}

func (p prefixed) Resume(context.Context, CheckpointInfo) (bool, error) {
	return false, errors.New("a looprail a looprail step runs is never asked whether to continue")
}

// ShowWait passes a wait of the child's on with the looprail step's prefix,
// as Ask does.
func (p prefixed) ShowWait(w engine.Wait) engine.WaitShown {
	w.Step = p.prefix + w.Step
	shown := engine.ShowWait(p.f, w)
	return engine.WaitShown{Update: func(w engine.Wait) {
		w.Step = p.prefix + w.Step
		shown.Update(w)
	}, End: shown.End}
}
