package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const inputsFile = `
[metadata]
spec_version = "0.1.0"
name = "inputs"

[inputs.static]
slug = { type = "string", description = "A name." }

[[step.write]]
kind = "shell"
description = "Writes."
run = ["touch ran"]
`

// declining is a front end whose inputs request a person declines.
type declining struct {
	Front
	asked bool
}

func (d *declining) Collect(context.Context, []spec.Input, map[string]any, []spec.InputError, func(map[string]any) []spec.InputError) error {
	d.asked = true
	return ErrInputsCancelled
}

// A person who declines the inputs request ends the run with exit 130 and
// the cancelled end, before any step, and no run folder is claimed.
func TestDecliningTheInputsEndsTheRunBeforeAnyStep(t *testing.T) {
	dir := t.TempDir()
	run := filepath.Join(dir, "run")
	front := &declining{}
	var stderr bytes.Buffer
	code, end := Run(t.Context(), Options{Path: "-", Dir: run, Inputs: "{}"}, strings.NewReader(inputsFile), front, &stderr, &stderr, nil)
	if !front.asked || code != CancelledExit || end != rundir.EndCancelled {
		t.Errorf("asked %v, exit %d, end %q: %s", front.asked, code, end, stderr.String())
	}
	if !strings.Contains(stderr.String(), "cancelled at the inputs, before any step ran") {
		t.Errorf("stderr: %s", stderr.String())
	}
	if _, err := os.Stat(run); !os.IsNotExist(err) {
		t.Errorf("the run folder was claimed: %v", err)
	}
}
