package web

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

var (
	errNoOperator  = errors.New("the run has no operator this page can ask")
	errRunGoes     = errors.New("the run is still going: Self-reflect looks back at a run once it ended")
	errReflecting  = errors.New("a reflection is running already")
	errNoReflect   = errors.New("this page no longer offers a Self-reflect: run looprail reflect on the run folder")
	errNoQuestion  = errors.New(`a question to the operator is posted as {"question": "..."}`)
	errNoNoteFound = errors.New("the operator wrote no note on that step")
)

// Operator takes what the run's operator did. It makes Web a
// flow.OperatorObserver. A note goes on its step's row, or the run's, and
// the page hears it as a note message; a title goes above the looprail's
// name; a start, a failure and a reflection change the operator's state.
func (w *Web) Operator(ev engine.OperatorEvent) {
	w.mu.Lock()
	defer w.mu.Unlock()
	op := w.operator()
	switch ev.Kind {
	case engine.OperatorStarted:
		op.State, op.Error = rundir.OperatorRunning, ""
	case engine.OperatorFailed:
		op.State, op.Error = rundir.OperatorFailed, ev.Text
	case engine.OperatorReflect:
		op.State = rundir.OperatorReflected
	case engine.OperatorTitle:
		w.run.Title = ev.Text
	case engine.OperatorNote:
		if ev.Step != "" {
			s := w.step(ev.Step)
			s.Note, s.note = cutNote(ev.Text), ev.Text
			w.broadcast(message{Type: "note", Name: ev.Step, Note: s.Note})
			return
		}
		op.Note, w.runNote = cutNote(ev.Text), ev.Text
	default:
		return
	}
	w.broadcast(message{Type: "run", Run: &w.run})
}

// SetOperatorState takes the operator's state and the run's title as the
// run's record holds them, for a page that follows a run from its folder.
func (w *Web) SetOperatorState(st *rundir.OperatorState) {
	if st == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	op := w.operator()
	title := cmp.Or(st.Title, w.run.Title)
	if op.State == st.State && op.Error == st.Error && w.run.Title == title {
		return
	}
	op.State, op.Error, w.run.Title = st.State, st.Error, title
	w.broadcast(message{Type: "run", Run: &w.run})
}

// operator is the run's operator view, made on first use. w.mu must be
// held.
func (w *Web) operator() *operatorView {
	if w.run.Operator == nil {
		w.run.Operator = &operatorView{State: rundir.OperatorRunning}
	}
	return w.run.Operator
}

func cutNote(text string) string {
	r := []rune(text)
	if len(r) <= noteLimit {
		return text
	}
	return string(r[:noteLimit-1]) + "…"
}

// SetOperator gives the page the run's operator, so it offers a box to ask
// it and, once the run ended, a Self-reflect.
func (w *Web) SetOperator(h operator.Handle) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.handle = h
	_, stops := h.(operator.Stopper)
	w.operator().Ask, w.operator().Stop = h != nil, stops
	w.broadcast(message{Type: "run", Run: &w.run})
}

// ask puts a person's question to the operator.
func (w *Web) ask(ctx context.Context, question string) (string, string, error) {
	w.mu.Lock()
	h := w.handle
	w.mu.Unlock()
	if h == nil {
		return "", "", errNoOperator
	}
	return h.Ask(ctx, question)
}

// reflect has the operator look back at the run, once it ended, one
// reflection at a time.
func (w *Web) reflect(ctx context.Context) (string, string, error) {
	w.mu.Lock()
	h := w.handle
	switch {
	case h == nil:
		w.mu.Unlock()
		return "", "", errNoOperator
	case w.run.State != "done" || w.run.Exit == nil:
		w.mu.Unlock()
		return "", "", errRunGoes
	case w.reflecting != nil:
		w.mu.Unlock()
		return "", "", errReflecting
	case w.lingered:
		w.mu.Unlock()
		return "", "", errNoReflect
	}
	done := make(chan struct{})
	w.reflecting = done
	w.operator().Reflecting = true
	w.broadcast(message{Type: "run", Run: &w.run})
	select {
	case <-w.begun:
	default:
		close(w.begun)
	}
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.reflecting = nil
		w.run.Operator.Reflecting = false
		w.broadcast(message{Type: "run", Run: &w.run})
		w.mu.Unlock()
		close(done)
	}()
	return h.Reflect(ctx)
}

// Linger keeps the page up after the run ended while a Self-reflect is
// asked for or runs: for up to reflectWait, when the page offers one and a
// page heard the run end, for a person to ask for it, then until the
// reflection returns. It returns at once otherwise, and when ctx ends.
func (w *Web) Linger(ctx context.Context) {
	if !w.Offers() {
		return
	}
	wait := time.NewTimer(w.reflectWait)
	defer wait.Stop()
	select {
	case <-ctx.Done():
	case <-wait.C:
	case <-w.begun:
	}
	w.mu.Lock()
	w.lingered = true
	running := w.reflecting
	w.mu.Unlock()
	if running == nil {
		return
	}
	select {
	case <-ctx.Done():
	case <-running:
	}
}

// Offers says the run ended, a page heard it end and the page offers a
// Self-reflect, so Linger waits for one.
func (w *Web) Offers() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.handle != nil && w.heard && w.run.Exit != nil && !w.lingered
}

// fullNote is the operator's latest note on step, the run's for an empty
// step, whole, with the issues it saw: from operator/notes.md, or as the
// page heard it when that has none.
func (w *Web) fullNote(step string) (string, []string, error) {
	w.mu.Lock()
	dir, heard := w.run.Dir, w.runNote
	if step != "" {
		heard = ""
		if s := w.steps[step]; s != nil {
			heard = s.note
		}
	}
	w.mu.Unlock()
	if dir != "" {
		if f, err := operator.Open(dir); err == nil {
			if notes, err := f.Notes(); err == nil {
				for _, n := range slices.Backward(notes) {
					if n.Step == step {
						return n.Text, n.Issues, nil
					}
				}
			}
		}
	}
	if heard == "" {
		return "", nil, errNoNoteFound
	}
	return heard, nil, nil
}
