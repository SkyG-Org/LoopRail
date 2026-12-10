package rundir

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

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
// and anything else refuses it. A live run takes its signals through its
// own engine.Signals.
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
		return KeepSignal(dir, sig)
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
