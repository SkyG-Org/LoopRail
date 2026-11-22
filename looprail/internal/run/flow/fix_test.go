package flow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// fixOperator proposes fix for every failure, once seen is closed, and
// records what the run did with it through its seat.
type fixOperator struct {
	seen chan struct{}
	fix  engine.FixProposal

	mu           sync.Mutex
	seat         OperatorSeat
	investigated int
}

func (o *fixOperator) make(s OperatorSeat) Operator {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seat = s
	return o
}

func (o *fixOperator) Investigate(ctx context.Context, _ engine.Question) (*engine.OperatorResponse, error) {
	o.mu.Lock()
	o.investigated++
	o.mu.Unlock()
	select {
	case <-o.seen:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	fix := o.fix
	return &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "ci found no marker.", Fix: &fix}, nil
}

func (o *fixOperator) Changed(engine.Event, []engine.StepState) {}

func (o *fixOperator) Record(ev engine.OperatorEvent) {
	o.mu.Lock()
	emit := o.seat.Emit
	o.mu.Unlock()
	emit(ev)
}

// fixFront answers a failure with fix once the question offers it, waiting
// for the revision that does, and stops the run when it is asked again
// after the fix step. It closes seen on its first ask.
type fixFront struct {
	childFront
	seen    chan struct{}
	once    sync.Once
	revised chan engine.Question
}

func (f *fixFront) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	f.mu.Lock()
	f.asked = append(f.asked, q)
	f.mu.Unlock()
	f.once.Do(func() { close(f.seen) })
	switch {
	case slices.Contains(q.Choices, engine.ActionFix):
		return engine.Answer{Action: engine.ActionFix}, nil
	case q.Failure.Operator != nil:
		return engine.Answer{Action: engine.ActionStop}, nil
	}
	select {
	case <-f.revised:
		return engine.Answer{Action: engine.ActionFix}, nil
	case <-ctx.Done():
		return engine.Answer{}, ctx.Err()
	}
}

func (f *fixFront) Revise(q engine.Question) { f.revised <- q }

func TestAFixStepIsOfTheRunOnly(t *testing.T) {
	work := t.TempDir()
	marker, count := filepath.Join(work, "fixed"), filepath.Join(work, "count")
	f := loadFile(t, fmt.Sprintf(`
[[step.ci]]
kind = "shell"
description = "Passes once fixed."
run = ["test -f '%s'"]

[[step.after]]
kind = "shell"
description = "Runs after ci."
needs = ["ci"]
run = ["true"]
`, marker))
	seen := make(chan struct{})
	op := &fixOperator{seen: seen, fix: engine.FixProposal{Number: 1, Kind: spec.KindShell, Description: "Makes the marker.",
		Commands: []string{fmt.Sprintf("touch '%s'", marker), fmt.Sprintf("echo ran >> '%s'", count)}}}
	front := &fixFront{childFront: childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}},
		seen: seen, revised: make(chan engine.Question, 4)}
	dir := filepath.Join(t.TempDir(), "run")
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: dir, Mode: Fresh, Front: front, Output: io.Discard,
		operator: op.make})
	if err != nil || code != 1 {
		t.Fatalf("exit %d, %v", code, err)
	}

	st, err := rundir.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(st.Steps, func(s engine.StepState) bool { return s.Name == "fix-1" })
	if i < 0 || st.Steps[i].Status != engine.Passed || st.Steps[i].Kind != spec.KindShell {
		t.Fatalf("state.json steps %+v", st.Steps)
	}
	if logDirs, _ := filepath.Glob(filepath.Join(dir, "logs", "*", "fix-1~1")); len(logDirs) != 1 {
		t.Errorf("fix-1's log folders %v", logDirs)
	}
	cp, err := rundir.ReadCheckpoint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if why := cp.Mismatch(rundir.Head(f, map[string]any{})); why != "" {
		t.Errorf("the checkpoint no longer matches the file: %s", why)
	}
	if _, ok := cp.Steps["fix-1"]; ok {
		t.Errorf("the checkpoint holds the fix step: %+v", cp.Steps)
	}
	var d logs.OperatorData
	if recs := runRecords(t, dir, logs.KindOperator); len(recs) != 1 || recs[0].Step != "ci" || json.Unmarshal(recs[0].Data, &d) != nil ||
		d.Event != engine.OperatorFix || d.Edited {
		t.Errorf("operator records %+v", recs)
	}
	var res logs.ResolutionData
	if recs := runRecords(t, dir, logs.KindResolution); len(recs) != 1 || json.Unmarshal(recs[0].Data, &res) != nil ||
		res.Answer != engine.ActionStop || !res.Fixed || res.Verdict != engine.VerdictAnswer {
		t.Errorf("resolutions %+v", recs)
	}
	op.mu.Lock()
	if op.investigated != 1 {
		t.Errorf("investigated %d times", op.investigated)
	}
	op.mu.Unlock()

	again := &childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}
	code, err = Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: dir, Mode: Continue, Front: again, Output: io.Discard,
		operator: op.make})
	if err != nil || code != 0 {
		t.Fatalf("continued: exit %d, %v", code, err)
	}
	if ran, err := os.ReadFile(count); err != nil || strings.Count(string(ran), "ran") != 1 {
		t.Errorf("fix-1 ran %q times, %v", ran, err)
	}
	if logDirs, _ := filepath.Glob(filepath.Join(dir, "logs", "*", "fix-1~1")); len(logDirs) != 1 {
		t.Errorf("fix-1's log folders after the continue %v", logDirs)
	}
}
