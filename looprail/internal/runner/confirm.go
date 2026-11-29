package runner

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// CancelledExit is the exit code of a run a person cancelled at the
// confirmation or at the inputs request, before any step.
const CancelledExit = 130

// ErrCancelled is the error of a confirmation a person declined.
var ErrCancelled = events.ErrDeclined

// confirmer is a front end that asks a person to confirm the run before it
// starts: it sends the confirm event and calls try with each choice the
// person replies with, until try finds no error, and gives ErrCancelled
// when the person declines.
type confirmer interface {
	Confirm(ctx context.Context, ev events.Confirm, try func(events.ConfirmChoice) []events.Error) error
}

// confirmed is what a person confirmed, as the run takes it.
type confirmed struct {
	given  map[string]any
	limits map[string]int
	kinds  map[string]int
	pins   map[string]*int
}

// ConfirmEvent resolves everything a run starts with, as opts, the file and
// the inputs given say: each input's value and source, the named agents with
// models to choose from, the limits and where each comes from.
func ConfirmEvent(f *spec.File, opts Options, given map[string]any) events.Confirm {
	ev := events.Confirm{Event: "confirm", File: opts.Path}
	if FromStdin(opts.Path) {
		ev.File = "-"
	}
	values, _ := f.CheckInputs(given)
	for _, in := range f.Static {
		c := events.ConfirmInput{Name: in.Name, Type: in.Type, Description: in.Description, Values: in.Values, Min: in.Min, Max: in.Max,
			MinLength: in.MinLength, MaxLength: in.MaxLength, Default: in.Default, Source: events.SourceRequired}
		switch v, has := given[in.Name]; {
		case has && v != nil:
			c.Source, c.Value = events.SourceGiven, v
			if checked, ok := values[in.Name]; ok {
				c.Value = checked
			}
		case in.Default != nil:
			c.Source, c.Value = events.SourceDefault, in.Default
		}
		ev.Inputs = append(ev.Inputs, c)
	}
	for _, a := range f.AgentChoices() {
		ev.Agents = append(ev.Agents, events.ConfirmAgent{Name: a.Name, Models: a.Models, Pinned: a.Pinned})
	}
	children := f.ChildLimits()
	resolved := spec.ResolveLimits(f.Limits, children, opts.Limits)
	keys := f.LimitKeys()
	for k := range resolved {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		l := events.ConfirmLimit{Key: k, Max: resolved[k], Source: events.LimitNone}
		_, flagged := opts.Limits[k]
		_, filed := f.Limits[k]
		switch {
		case flagged:
			l.Source = events.LimitFlag
		case filed:
			l.Source = events.LimitFile
		case l.Max > 0:
			l.Source = events.LimitNested
		}
		ev.Limits = append(ev.Limits, l)
	}
	if ks := KindSlots(opts.Kinds); ks != nil {
		for _, k := range spec.KindLimitKeys {
			l := events.ConfirmLimit{Key: k, Max: ks.Limits[k], Source: events.LimitDefault}
			if _, ok := opts.Kinds[k]; ok {
				l.Source = events.LimitFlag
			}
			ev.Kinds = append(ev.Kinds, l)
		}
	}
	return ev
}

// confirmRun asks the front end c to confirm the run, and takes the choices
// into opts and the file: the inputs it returns, the limits, and the
// models the file's agents are pinned to. It starts nothing.
func confirmRun(ctx context.Context, f *spec.File, opts *Options, given map[string]any, c confirmer) (map[string]any, error) {
	ev := ConfirmEvent(f, *opts, given)
	var got *confirmed
	try := func(ch events.ConfirmChoice) []events.Error {
		res, errs := checkChoice(f, ev, given, ch)
		if len(errs) == 0 {
			got = res
		}
		return errs
	}
	if err := c.Confirm(ctx, ev, try); err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(got.pins)) {
		if err := f.PinAgent(name, got.pins[name]); err != nil {
			return nil, err
		}
	}
	opts.Limits = maps.Clone(opts.Limits)
	if opts.Limits == nil {
		opts.Limits = map[string]int{}
	}
	maps.Copy(opts.Limits, got.limits)
	opts.Kinds = maps.Clone(opts.Kinds)
	if opts.Kinds == nil {
		opts.Kinds = map[string]int{}
	}
	maps.Copy(opts.Kinds, got.kinds)
	return got.given, nil
}

// checkChoice checks a person's choice against the confirm event ev: each
// error names the field it is about. A limit or a model equal to what ev
// showed is no change, so a cap that came from the looprail stays its.
func checkChoice(f *spec.File, ev events.Confirm, given map[string]any, ch events.ConfirmChoice) (*confirmed, []events.Error) {
	var errs []events.Error
	bad := func(field, msg string) {
		errs = append(errs, events.Error{Event: "error", Error: events.BadInput, Field: field, Message: msg})
	}
	merged := make(map[string]any, len(given)+len(ch.Inputs))
	maps.Copy(merged, given)
	maps.Copy(merged, ch.Inputs)
	_, inputErrs := f.CheckInputs(merged)
	for _, e := range inputErrs {
		bad(e.Field, e.Msg)
	}
	res := &confirmed{given: merged, limits: map[string]int{}, kinds: map[string]int{}, pins: map[string]*int{}}
	for _, name := range slices.Sorted(maps.Keys(ch.Models)) {
		row := ch.Models[name]
		i := slices.IndexFunc(ev.Agents, func(a events.ConfirmAgent) bool { return a.Name == name })
		switch {
		case i < 0:
			bad(events.ConfirmModels+name, "is not an agent with models to choose from")
		case len(ev.Agents[i].Models) < 2:
			bad(events.ConfirmModels+name, "has one model, which cannot be changed")
		case row != nil && (*row < 0 || *row >= len(ev.Agents[i].Models)):
			bad(events.ConfirmModels+name, fmt.Sprintf("%d is not one of the agent's %d models", *row, len(ev.Agents[i].Models)))
		case !samePin(row, ev.Agents[i].Pinned):
			res.pins[name] = row
		}
	}
	limits := func(prefix string, shown []events.ConfirmLimit, chosen map[string]int, into map[string]int) {
		for _, key := range slices.Sorted(maps.Keys(chosen)) {
			n := chosen[key]
			i := slices.IndexFunc(shown, func(l events.ConfirmLimit) bool { return l.Key == key })
			switch {
			case i < 0:
				bad(prefix+key, "is not a limit this run has")
			case n < 0 || n == 0 && shown[i].Max > 0:
				bad(prefix+key, fmt.Sprintf("%s is not a whole number of at least 1", strconv.Itoa(n)))
			case n > 0 && n != shown[i].Max:
				into[key] = n
			}
		}
	}
	limits(events.ConfirmLimits, ev.Limits, ch.Limits, res.limits)
	limits(events.ConfirmKinds, ev.Kinds, ch.Kinds, res.kinds)
	return res, errs
}

func samePin(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// ErrInputsCancelled is the error of an inputs request a person declined.
var ErrInputsCancelled = events.ErrInputsDeclined
