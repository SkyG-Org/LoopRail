package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

const (
	// opLines is how many lines of the operator's current turn the page
	// keeps, and opTurns how many of its ended turns.
	opLines = 200
	opTurns = 500
)

var (
	errNoStop    = errors.New("this page cannot stop the operator: it only follows the run")
	errNoTurnID  = errors.New(`a turn is stopped with {"id": "..."}`)
	errNoTurnDir = errors.New("the page knows no run folder to read the turn from")
)

var _ operator.Watcher = (*Web)(nil)

// opLine is one line of the operator's current turn: N counts them from
// 0, and a line heard again with the same N replaces it.
type opLine struct {
	N    int    `json:"n"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// opTurnView is the operator's current turn with the lines it has so far.
type opTurnView struct {
	operator.TurnRecord
	Lines []opLine `json:"lines,omitempty"`
}

// opWorkView is what the operator does now and what waits for it.
type opWorkView struct {
	Current *opTurnView           `json:"current,omitempty"`
	Queue   []operator.TurnRecord `json:"queue,omitempty"`
}

// OperatorWork takes the operator's current turn and its queue. It makes
// Web an operator.Watcher. The current turn keeps its lines while it stays
// the same turn.
func (w *Web) OperatorWork(work operator.Work) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.operator()
	var cur *opTurnView
	if work.Current != nil {
		cur = &opTurnView{TurnRecord: *work.Current}
		if had := w.work.Current; had != nil && had.ID == cur.ID {
			cur.Lines = had.Lines
		}
	}
	w.work = opWorkView{Current: cur, Queue: work.Queue}
	shown := opWorkView{Queue: work.Queue}
	if cur != nil {
		shown.Current = &opTurnView{TurnRecord: cur.TurnRecord}
	}
	w.broadcast(message{Type: "op_work", Work: &shown})
}

// OperatorLine takes line n of the current turn id.
func (w *Web) OperatorLine(id string, n int, kind, text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	cur := w.work.Current
	if cur == nil || cur.ID != id {
		return
	}
	l := opLine{N: n, Kind: kind, Text: tail(text)}
	if i := slices.IndexFunc(cur.Lines, func(x opLine) bool { return x.N == n }); i >= 0 {
		cur.Lines[i] = l
	} else {
		cur.Lines = append(cur.Lines, l)
		if len(cur.Lines) > opLines {
			cur.Lines = slices.Delete(cur.Lines, 0, len(cur.Lines)-opLines)
		}
	}
	w.broadcast(message{Type: "op_line", ID: id, OpLine: &l})
}

// OperatorTurn takes a turn that ended, or left the queue, for the page's
// history of the operator's turns and of the questions put to it.
func (w *Web) OperatorTurn(r operator.TurnRecord) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.operator()
	if r.N > 0 {
		if i := slices.IndexFunc(w.turns, func(x operator.TurnRecord) bool { return x.N == r.N }); i >= 0 {
			w.turns = slices.Delete(w.turns, i, i+1)
		}
	}
	w.turns = append(w.turns, r)
	if len(w.turns) > opTurns {
		w.turns = slices.Delete(w.turns, 0, len(w.turns)-opTurns)
	}
	w.broadcast(message{Type: "op_turn", Turn: &r})
}

// turnSince is the newest turn that ended, queued at from or later, that
// match holds for, nil when there is none.
func (w *Web) turnSince(from time.Time, match func(operator.TurnRecord) bool) *operator.TurnRecord {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, t := range slices.Backward(w.turns) {
		if !t.Queued.Before(from) && match(t) {
			return &t
		}
	}
	return nil
}

// stop stops the operator's turn id, running or queued.
func (w *Web) stop(id string) error {
	w.mu.Lock()
	s, _ := w.handle.(operator.Stopper)
	w.mu.Unlock()
	if s == nil {
		return errNoStop
	}
	return s.Stop(id)
}

// serveStop stops the turn a page posts as {"id": "..."}, refused as an
// answer is from anywhere but the page.
func (w *Web) serveStop(rw http.ResponseWriter, r *http.Request) {
	if err := w.sameSite(r); err != nil {
		respond(rw, http.StatusForbidden, reply{Error: err.Error()})
		return
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&p); err != nil || p.ID == "" {
		respond(rw, http.StatusBadRequest, reply{Error: errNoTurnID.Error()})
		return
	}
	if err := w.stop(p.ID); err != nil {
		respond(rw, http.StatusConflict, reply{Error: err.Error()})
		return
	}
	respond(rw, http.StatusOK, reply{OK: true})
}

// serveTranscript answers turn?n=<n> with the transcript of the operator's
// turn n, from operator/turns/<n>/transcript.md.
func (w *Web) serveTranscript(rw http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.URL.Query().Get("n"))
	if err != nil || n < 1 {
		respond(rw, http.StatusBadRequest, operatorReply{Error: "a turn is read as turn?n=<number>"})
		return
	}
	w.mu.Lock()
	dir := w.run.Dir
	w.mu.Unlock()
	if dir == "" {
		respond(rw, http.StatusNotFound, operatorReply{Error: errNoTurnDir.Error()})
		return
	}
	f, err := operator.Open(dir)
	if err != nil {
		respond(rw, http.StatusNotFound, operatorReply{Error: err.Error()})
		return
	}
	text, err := f.Transcript(n)
	if err != nil {
		respond(rw, http.StatusNotFound, operatorReply{Error: "the operator's turn " + strconv.Itoa(n) + " has no transcript"})
		return
	}
	respond(rw, http.StatusOK, operatorReply{Transcript: text})
}
