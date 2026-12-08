package cli

import (
	"fmt"
	"path/filepath"
	"testing"
)

// A run sends one design event before its first step, and a looprail step's
// looprail's steps are in it.
func TestStdSendsTheDesignBeforeTheFirstStep(t *testing.T) {
	child := writeChild(t, t.TempDir(), `
[metadata]
spec_version = "1.0.0"
name = "inner"

[[step.hello]]
kind = "shell"
description = "Says hello."
run = ["echo hello"]
`)
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "outer"

[[step.first]]
kind = "shell"
description = "Runs first."
run = ["true"]

[[step.nested]]
kind = "looprail"
description = "Runs the inner looprail."
needs = ["first"]
looprail = %q
`, child))
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf)
	var design map[string]any
	for design == nil {
		switch ev := s.raw(); ev["event"] {
		case "design":
			design = ev
		case "step":
			t.Fatalf("a step event came before the design: %v", ev)
		}
	}
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if len(s.design) != 0 {
		t.Errorf("a second design came: %v", s.design)
	}
	if design["looprail"] != "outer" || design["path"] != wf {
		t.Errorf("design %v", design)
	}
	var names []string
	for _, st := range design["steps"].([]any) {
		names = append(names, st.(map[string]any)["step"].(string))
	}
	if fmt.Sprint(names) != "[first nested nested/hello]" {
		t.Errorf("steps %v", names)
	}
	nested := design["steps"].([]any)[1].(map[string]any)
	abs, err := filepath.Abs(child)
	if err != nil {
		t.Fatal(err)
	}
	if runs := nested["runs"].(map[string]any); runs["looprail"] != "inner" || runs["path"] != abs {
		t.Errorf("the looprail step runs %v", runs)
	}
}

// A continued run whose brief changed asks with proceed, and goes on when
// told to.
func TestStdProceedContinuesWhenTold(t *testing.T) {
	wf, brief := briefLooprail(t)
	sp := stopFileMidway(t, wf)
	writeBrief(t, brief, "Change it differently.\n")

	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	ev := s.next()
	s.want(ev, map[string]any{"event": "proceed", "dir": sp.dir, "why": fmt.Sprintf("the brief %s changed since the checkpoint", brief)})
	s.send(`{"continue":true,"question":"proceed"}`)
	wantContinued(t, s, sp.work)
}
