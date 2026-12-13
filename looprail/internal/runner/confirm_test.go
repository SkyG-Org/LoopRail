package runner

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const confirmFile = `
[metadata]
spec_version = "1.0.0"
name = "confirm"

[inputs.static]
count = { description = "How many.", schema = { type = "integer", minimum = 1 }, default = 2 }
slug = { description = "A name.", schema = { type = "string" } }

[limits.shell]
max_parallel = 4

[agents.coder]
lifetime = "run"

[[agents.coder.llm]]
provider = "claude"
model = "opus"

[[agents.coder.llm]]
provider = "codex"
model = "gpt-5"

[agents.reviewer]
lifetime = "run"

[[agents.reviewer.llm]]
provider = "claude"
model = "sonnet"

[[step.code]]
kind = "agent"
description = "Codes."
brief = "brief.md"
agent = { name = "coder" }

[[step.review]]
kind = "agent"
description = "Reviews."
brief = "brief.md"
agent = { name = "reviewer" }
needs = ["code"]

[[step.test]]
kind = "shell"
description = "Tests."
run = ["true"]
needs = ["review"]
`

func confirmSpec(t *testing.T) *spec.File {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "brief.md"), []byte("Do it.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Parse([]byte(confirmFile), spec.Source{Path: "confirm.toml", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func ptr(n int) *int { return &n }

// The confirm event resolves every input with its source, the models of each
// named agent by name, and each limit with its source.
func TestConfirmEventResolvesInputsModelsAndLimits(t *testing.T) {
	f := confirmSpec(t)
	opts := Options{Path: "confirm.toml", Limits: map[string]int{"agent.claude-agent-acp": 2}, Kinds: map[string]int{"shell": 7}}
	ev := ConfirmEvent(f, opts, map[string]any{"slug": "fix"})
	if ev.File != "confirm.toml" || len(ev.Inputs) != 2 {
		t.Fatalf("event %+v", ev)
	}
	if in := ev.Inputs[0]; in.Name != "count" || in.Source != events.SourceDefault || in.Value != int64(2) && in.Value != 2 {
		t.Errorf("count %+v", in)
	}
	if in := ev.Inputs[1]; in.Name != "slug" || in.Source != events.SourceGiven || in.Value != "fix" {
		t.Errorf("slug %+v", in)
	}
	if ev := ConfirmEvent(f, opts, nil); ev.Inputs[1].Source != events.SourceRequired || ev.Inputs[1].Value != nil {
		t.Errorf("a required input nothing gave: %+v", ev.Inputs[1])
	}
	if len(ev.Agents) != 2 || ev.Agents[0].Name != "coder" || !slices.Equal(ev.Agents[0].Models, []string{"claude opus", "codex gpt-5"}) || ev.Agents[0].Pinned != nil ||
		ev.Agents[1].Name != "reviewer" || len(ev.Agents[1].Models) != 1 {
		t.Errorf("agents %+v", ev.Agents)
	}
	limits := map[string]events.ConfirmLimit{}
	for _, l := range ev.Limits {
		limits[l.Key] = l
	}
	if l := limits["shell"]; l.Max != 4 || l.Source != events.LimitFile {
		t.Errorf("shell %+v", l)
	}
	if l := limits["agent.claude-agent-acp"]; l.Max != 2 || l.Source != events.LimitFlag {
		t.Errorf("the agent harness %+v", l)
	}
	kinds := map[string]events.ConfirmLimit{}
	for _, l := range ev.Kinds {
		kinds[l.Key] = l
	}
	if len(ev.Kinds) != 4 || kinds["shell"].Max != 7 || kinds["shell"].Source != events.LimitFlag || kinds["agent"].Source != events.LimitDefault {
		t.Errorf("kinds %+v", ev.Kinds)
	}
}

// checkChoice refuses what is wrong with a field by its name, and keeps
// what the confirm event showed as no change.
func TestCheckChoiceNamesEachFieldInError(t *testing.T) {
	f := confirmSpec(t)
	ev := ConfirmEvent(f, Options{}, map[string]any{"slug": "fix"})
	_, errs := checkChoice(f, ev, map[string]any{"slug": "fix"}, events.ConfirmChoice{Start: true,
		Inputs: map[string]any{"count": 0},
		Models: map[string]*int{"coder": ptr(5), "reviewer": ptr(0), "nobody": nil},
		Limits: map[string]int{"shell": 0, "agent.nope": 3},
		Kinds:  map[string]int{"agent": -1}})
	got := map[string]bool{}
	for _, e := range errs {
		if e.Error != events.BadInput {
			t.Errorf("error %+v", e)
		}
		got[e.Field] = true
	}
	for _, want := range []string{"count", "models.coder", "models.reviewer", "models.nobody", "limits.shell", "limits.agent.nope", "kinds.agent"} {
		if !got[want] {
			t.Errorf("no error for %s: %+v", want, errs)
		}
	}
	res, errs := checkChoice(f, ev, map[string]any{"slug": "fix"}, events.ConfirmChoice{Start: true,
		Inputs: map[string]any{"count": 5}, Models: map[string]*int{"coder": ptr(1)}, Limits: map[string]int{"shell": 4}, Kinds: map[string]int{"agent": 12}})
	if len(errs) > 0 {
		t.Fatalf("errors %+v", errs)
	}
	if res.given["count"] != 5 || *res.pins["coder"] != 1 || len(res.limits) != 0 || res.kinds["agent"] != 12 {
		t.Errorf("confirmed %+v", res)
	}
}

// fakeConfirmer is a front end that confirms with a choice.
type fakeConfirmer struct {
	ev     events.Confirm
	choice events.ConfirmChoice
	errs   []events.Error
	err    error
}

func (c *fakeConfirmer) Confirm(_ context.Context, ev events.Confirm, try func(events.ConfirmChoice) []events.Error) error {
	c.ev = ev
	if c.err != nil {
		return c.err
	}
	c.errs = try(c.choice)
	return nil
}

// A confirmed run takes the inputs, the limits and the models pinned, and
// the options of the caller are left as they were.
func TestConfirmRunTakesTheChoices(t *testing.T) {
	f := confirmSpec(t)
	opts := Options{Limits: map[string]int{"shell": 3}}
	c := &fakeConfirmer{choice: events.ConfirmChoice{Start: true, Inputs: map[string]any{"count": 4},
		Models: map[string]*int{"coder": ptr(1)}, Limits: map[string]int{"shell": 2}, Kinds: map[string]int{"agent": 5}}}
	given, err := confirmRun(t.Context(), f, &opts, map[string]any{"slug": "fix"}, c)
	if err != nil || len(c.errs) > 0 {
		t.Fatalf("%v %v", err, c.errs)
	}
	if given["count"] != 4 || given["slug"] != "fix" {
		t.Errorf("inputs %v", given)
	}
	if opts.Limits["shell"] != 2 || opts.Kinds["agent"] != 5 {
		t.Errorf("limits %v, kinds %v", opts.Limits, opts.Kinds)
	}
	var coder *int
	for _, a := range f.AgentChoices() {
		if a.Name == "coder" {
			coder = a.Pinned
		}
	}
	if coder == nil || *coder != 1 {
		t.Errorf("the coder is pinned to %v", coder)
	}
	if row := f.NamedAgent("coder").Rows(); len(row) != 1 || row[0] != 1 {
		t.Errorf("the coder tries rows %v", row)
	}
	// Failover puts the agent back to its order.
	c = &fakeConfirmer{choice: events.ConfirmChoice{Start: true, Inputs: map[string]any{"count": 4}, Models: map[string]*int{"coder": nil}}}
	if _, err := confirmRun(t.Context(), f, &opts, map[string]any{"slug": "fix"}, c); err != nil || len(c.errs) > 0 {
		t.Fatalf("%v %v", err, c.errs)
	}
	if row := f.NamedAgent("coder").Rows(); len(row) != 2 {
		t.Errorf("Failover left the coder on rows %v", row)
	}
}

func TestConfirmRunPassesACancelAndAnError(t *testing.T) {
	f := confirmSpec(t)
	if _, err := confirmRun(t.Context(), f, &Options{}, nil, &fakeConfirmer{err: events.ErrDeclined}); !errors.Is(err, ErrCancelled) {
		t.Errorf("a declined confirmation: %v", err)
	}
	if CancelledExit != 130 {
		t.Errorf("the exit of a cancel is %d", CancelledExit)
	}
}

// declining is a front end whose person declines the inputs event.
type declining struct {
	flow.Front
	asked bool
}

func (d *declining) Collect(context.Context, []spec.Input, map[string]any, []spec.InputError, func(map[string]any) []spec.InputError) error {
	d.asked = true
	return events.ErrInputsDeclined
}

// A run whose person declines its inputs ends cancelled with exit 130: no
// step runs and no run folder is claimed.
func TestDeclinedInputsCancelTheRunBeforeAnyStep(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	path := filepath.Join(dir, "inputs.toml")
	file := `
[metadata]
spec_version = "1.0.0"
name = "inputs"

[inputs.static]
count = { description = "How many.", schema = { type = "integer" } }

[[step.write]]
kind = "shell"
description = "Writes."
run = ["touch ` + marker + `"]
`
	if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	claimed := false
	front := &declining{}
	var stderr strings.Builder
	code, end := Run(t.Context(), Options{Path: path, claim: func(string) error { claimed = true; return nil }}, nil, front, &stderr, io.Discard, nil)
	if code != CancelledExit || end != rundir.EndCancelled {
		t.Errorf("exit %d, end %q; stderr %s", code, end, stderr.String())
	}
	if !front.asked || claimed {
		t.Errorf("asked for the inputs %v, claimed a run folder %v", front.asked, claimed)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the step ran: %v", err)
	}
	if !strings.Contains(stderr.String(), "cancelled at its inputs, before any step ran") {
		t.Errorf("stderr %q", stderr.String())
	}
}
