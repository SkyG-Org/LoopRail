package rundir

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// signalsDir is the folder of the run folder that holds, for each step or
// item that waits on until.signal (LRP-0044), named by its place as a
// signal names it: <place>.waiting while it waits, which a stop of the run
// leaves, so a signal sent once the run stopped is kept; and <place>.json,
// the signal kept, which the step applies when the run resumes.
const signalsDir = "signals"

const (
	waitingExt = ".waiting"
	keptExt    = ".json"
)

func signalFile(dir, place, ext string) string {
	return filepath.Join(dir, signalsDir, place+ext)
}

// SignalWaiting records that place waits on a signal.
func SignalWaiting(dir, place string) error {
	if err := os.MkdirAll(filepath.Join(dir, signalsDir), 0o755); err != nil {
		return err
	}
	return os.WriteFile(signalFile(dir, place, waitingExt), nil, 0o644)
}

// SignalDone records that place no longer waits on a signal, so none is
// kept for it.
func SignalDone(dir, place string) {
	os.Remove(signalFile(dir, place, waitingExt))
}

// DropSignal forgets place's wait and the signal kept for it.
func DropSignal(dir, place string) {
	os.Remove(signalFile(dir, place, waitingExt))
	os.Remove(signalFile(dir, place, keptExt))
}

// ClearSignals forgets every wait and kept signal, for a run that starts
// over.
func ClearSignals(dir string) error {
	return os.RemoveAll(filepath.Join(dir, signalsDir))
}

// TakeSignal returns the signal kept for place, and forgets it, or nil
// when none is kept.
func TakeSignal(dir, place string) (*engine.Signal, error) {
	file := signalFile(dir, place, keptExt)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sig engine.Signal
	if err := json.Unmarshal(data, &sig); err != nil {
		os.Remove(file)
		return nil, err
	}
	return &sig, os.Remove(file)
}

// KeepSignal keeps sig in the run folder for the step it names, which was
// waiting when the run stopped, in place of one kept before. It refuses a
// signal to a step that was not.
func KeepSignal(dir string, sig engine.Signal) engine.SignalAnswer {
	place := sig.Place()
	if !exists(signalFile(dir, place, waitingExt)) {
		return engine.RefuseSignal("step %s was not waiting on until.signal when the run stopped", place)
	}
	data, err := json.Marshal(sig)
	if err != nil {
		return engine.RefuseSignal("keeping the signal: %s", err)
	}
	file := signalFile(dir, place, keptExt)
	outcome := engine.SignalKept
	if exists(file) {
		outcome = engine.SignalReplaced
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return engine.RefuseSignal("keeping the signal: %s", err)
	}
	if err := os.Rename(tmp, file); err != nil {
		os.Remove(tmp)
		return engine.RefuseSignal("keeping the signal: %s", err)
	}
	return engine.SignalAnswer{Outcome: outcome}
}

// SignalStoppedRun sends a signal to the run in dir that no process runs:
// to target, a step's name or <step>[<index>], a release or, with fail, a
// failure, with message, one line or none. A step that was waiting on
// until.signal when the run stopped keeps it, the last one kept winning,
// and the run's last run event is appended to its events again with the
// signal kept; anything else refuses it. A live run takes its signals
// through its own engine.Signals.
func SignalStoppedRun(dir, target string, fail bool, message string) engine.SignalAnswer {
	sig, err := engine.ParseSignal(target, fail, message)
	if err != nil {
		return engine.RefuseSignal("%s", err)
	}
	if Running(dir) {
		return engine.RefuseSignal("the run in %s is live: its own process takes the signal", dir)
	}
	st, err := Read(dir)
	if err != nil {
		return engine.RefuseSignal("%s holds no run: %s", dir, err)
	}
	if st.Finished != nil && st.End != EndCancelled && st.End != EndInterrupted {
		return engine.RefuseSignal("the run has ended")
	}
	if exists(signalFile(dir, sig.Place(), waitingExt)) {
		answer := KeepSignal(dir, sig)
		if answer.Outcome != engine.SignalRefused {
			// The signal is kept whether or not the events show it, so the
			// sender is told it was kept, and that a reader of the events
			// does not see it.
			if err := appendSignalsEvent(dir, WaitingSignals(dir)); err != nil {
				answer.Reason = fmt.Sprintf("the run's events do not show it, so a reader of them, as --std, does not see it until the run resumes: %s", err)
			}
		}
		return answer
	}
	i := slices.IndexFunc(st.Steps, func(s engine.StepState) bool { return s.Name == sig.Step })
	switch {
	case i < 0:
		return engine.RefuseSignal("the run has no step %s", sig.Step)
	case st.Steps[i].Kind != spec.KindWait:
		return engine.RefuseSignal("step %s is a %s step: only a wait step on until.signal takes a signal", sig.Step, st.Steps[i].Kind)
	case sig.Item == nil && len(st.Steps[i].Items) > 0:
		return engine.RefuseSignal("step %s has for_each: name one item, as %s[<index>]", sig.Step, sig.Step)
	}
	return engine.RefuseSignal("step %s was not waiting on until.signal when the run stopped", sig.Place())
}

// SignalKeeper is a step, or an item of it, that was waiting on
// until.signal when its run stopped, and so keeps a signal sent to it
// until the run resumes: its step and item, and the signal kept, nil for
// none yet.
type SignalKeeper struct {
	Step string     `json:"step" jsonschema:"the step, as a signal names it"`
	Item *int       `json:"item,omitempty" jsonschema:"the for_each item, from 0; absent for a step with no for_each"`
	Kept *KeptValue `json:"kept,omitempty" jsonschema:"the signal kept, which the step applies once the run resumes; absent while none is"`
}

// KeptValue is a signal kept with a stopped run: a release, or a failure
// with its text.
type KeptValue struct {
	Fail    bool   `json:"fail,omitempty" jsonschema:"set for a failure signal, absent for a release"`
	Message string `json:"message,omitempty" jsonschema:"the signal's one line of text; absent when it has none"`
}

// SignalKeepers is the steps and items of the stopped run in dir that keep
// a signal, as WaitingSignals finds them. A run whose process lives, or
// that ended other than stopped, keeps none.
func SignalKeepers(dir string) []SignalKeeper {
	if Running(dir) {
		return nil
	}
	if st, err := Read(dir); err != nil || st.Finished != nil && st.End != EndCancelled && st.End != EndInterrupted {
		return nil
	}
	return WaitingSignals(dir)
}

// WaitingSignals is the steps and items the run folder dir records as
// waiting on until.signal, by their place, with the signal kept for each.
// Once the run stopped, they are what keeps a signal sent to it: its
// runner reads them as it stops, before it lets the folder go.
func WaitingSignals(dir string) []SignalKeeper {
	entries, err := os.ReadDir(filepath.Join(dir, signalsDir))
	if err != nil {
		return nil
	}
	var out []SignalKeeper
	for _, e := range entries {
		place, ok := strings.CutSuffix(e.Name(), waitingExt)
		if !ok {
			continue
		}
		sig, err := engine.ParseSignal(place, false, "")
		if err != nil {
			continue
		}
		k := SignalKeeper{Step: sig.Step, Item: sig.Item}
		if data, err := os.ReadFile(signalFile(dir, place, keptExt)); err == nil {
			var kept engine.Signal
			if json.Unmarshal(data, &kept) == nil {
				k.Kept = &KeptValue{Fail: kept.Fail, Message: kept.Message}
			}
		}
		out = append(out, k)
	}
	return out
}

// appendSignalsEvent appends the last run event of the stopped run's
// events again, with signals, the steps that keep a signal, in place of
// its own, so a front that reads the events, as --std, sees the signal
// kept, and nothing else changes.
func appendSignalsEvent(dir string, signals []SignalKeeper) error {
	return appendRunEvent(dir, func(last map[string]json.RawMessage) {
		delete(last, "signals")
		if len(signals) > 0 {
			last["signals"], _ = json.Marshal(signals)
		}
	})
}
