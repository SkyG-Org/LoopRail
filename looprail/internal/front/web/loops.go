package web

import (
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// moved renames all the server holds of a step that left the model's steps
// for an earlier loop of a looprail step above it, and tells the pages,
// which drop the step's name: the loop that runs now starts it afresh.
// w.mu must be held.
func (w *Web) moved(mv model.Move) {
	from, to := mv.From, mv.To
	delete(w.steps, from)
	w.order = slices.DeleteFunc(w.order, func(n string) bool { return n == from })
	if ls, ok := w.live[from]; ok {
		w.live[to] = ls
		delete(w.live, from)
	}
	if t, ok := w.times[from]; ok {
		w.times[to] = t
		delete(w.times, from)
	}
	for k, rel := range w.outputLogs {
		if rest, ok := ownKey(k, from); ok {
			w.outputLogs[to+rest] = rel
			delete(w.outputLogs, k)
		}
	}
	if note, ok := w.sent["note "+from]; ok {
		w.sent["note "+to] = note
		delete(w.sent, "note "+from)
	}
	delete(w.sent, "step "+from)
	for i := range w.trail {
		if w.trail[i].Step == from {
			w.trail[i].Step = to
		}
	}
	w.records.rename(from, to)
	if w.tail != nil {
		w.tail.moved(from, to)
	}
	w.broadcast(message{Type: "moved", Name: from, To: to})
}

// ownKey says the outputKey k is of the step name or one of its items,
// with what follows the name.
func ownKey(k, name string) (string, bool) {
	rest, ok := strings.CutPrefix(k, name)
	return rest, ok && (rest == "" || strings.HasPrefix(rest, "[") && !strings.Contains(rest, "/"))
}

// moved renames the output.logs read, the commands heard and the records
// held back of the step from. It takes t.omu.
func (t *tailer) moved(from, to string) {
	t.omu.Lock()
	defer t.omu.Unlock()
	for k, o := range t.outputs {
		if rest, ok := ownKey(k, from); ok {
			o.step = to
			t.outputs[to+rest] = o
			delete(t.outputs, k)
		}
	}
	for k, cmds := range t.commands {
		if rest, ok := ownKey(k, from); ok {
			t.commands[to+rest] = cmds
			delete(t.commands, k)
		}
	}
	for k, recs := range t.early {
		if rest, ok := ownKey(k, from); ok {
			t.early[to+rest] = recs
			delete(t.early, k)
		}
	}
}

// recordStep is the step the page shows the record rec under: its own, or
// for a record of an earlier loop of a looprail step above it, its loop
// path, which names the step of that loop. w.mu must be held.
func (w *Web) recordStep(rec logs.Record) string {
	if rec.LoopPath != "" && model.Behind(w.loops, rec.Step, rec.LoopPath) {
		return rec.LoopPath
	}
	return rec.Step
}

// loopStep is the step a search names, as the logs pick it: a step of a
// looprail step's latest loop by its loop path, so the search leaves out
// the records of the loops before. w.mu must be held.
func (w *Web) loopStep(step string) string {
	if v := w.steps[step]; v != nil && !v.Earlier && v.LoopPath != "" && v.Kind != spec.KindLooprail {
		return v.LoopPath
	}
	return step
}

func (r *ring) rename(from, to string) {
	for i := range r.recs {
		if r.recs[i].Step == from {
			r.recs[i].Step = to
		}
	}
}
