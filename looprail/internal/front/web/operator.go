package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

const (
	// opLines is how many lines of each running turn of the operator the
	// page keeps.
	opLines = 200
	// operatorTurns is where the operator keeps its turns, in the run
	// folder, each in a folder named by its number.
	operatorTurns = "operator/turns"
	// The kinds of turn the page asks for.
	turnAnswer     = "answer"
	turnReflection = "reflection"
	// outcomeDone is how a turn that gave its result ended.
	outcomeDone = "done"
)

var (
	errNoOperator  = errors.New("the run has no operator this page can ask")
	errRunGoes     = errors.New("the run is still going: Self-reflect looks back at a run once it ended")
	errReflecting  = errors.New("a reflection is running already")
	errNoReflect   = errors.New("this page no longer offers a Self-reflect: run looprail runs reflect on the run folder")
	errNoAsk       = errors.New("this page no longer asks the operator: run looprail runs ask on the run folder")
	errNoQuestion  = errors.New(`a question to the operator is posted as {"question": "..."}`)
	errNoNoteFound = errors.New("the operator wrote no note on that step")
	errNoStop      = errors.New("this page cannot stop the operator: no runner runs the run")
	errNoTurnID    = errors.New(`a turn is stopped with {"id": "..."}`)
	errNoTurnDir   = errors.New("the page knows no run folder to read the turn from")
)

// refusal is the run's refusal of a reply, as its error event says it.
type refusal struct{ msg string }

func (r refusal) Error() string { return r.msg }

func refusalOf(e *events.Error) error {
	if e.Message != "" {
		return refusal{e.Message}
	}
	return refusal{e.Error}
}

// turnView is one turn of the operator, as the page shows it: the turn
// event's, with its number and what it gave, from its turn.json.
type turnView struct {
	ID      string     `json:"id,omitempty"`
	N       int        `json:"n,omitempty"`
	Kind    string     `json:"kind"`
	Step    string     `json:"step,omitempty"`
	Item    *int       `json:"item,omitempty"`
	Steps   []string   `json:"steps,omitempty"`
	Ask     string     `json:"ask,omitempty"`
	Queued  time.Time  `json:"queued"`
	Started *time.Time `json:"started,omitempty"`
	Ended   *time.Time `json:"ended,omitempty"`
	Outcome string     `json:"outcome,omitempty"`
	Verdict string     `json:"verdict,omitempty"`
	Result  string     `json:"result,omitempty"`
	Error   string     `json:"error,omitempty"`
	Reply   string     `json:"reply,omitempty"`

	// dir is the turn's folder, relative to the run folder.
	dir string
}

// opLine is one line of a running turn of the operator: N counts them from
// 0, and a line heard again with the same N replaces it.
type opLine struct {
	N    int    `json:"n"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// opTurnView is a running turn of the operator with the lines it has so
// far.
type opTurnView struct {
	turnView
	Lines []opLine `json:"lines,omitempty"`
}

// opWorkView is what the operator does now and what waits for it: every
// turn it runs, oldest first, with current the oldest of them for a reader
// that shows one, and the turns queued behind them.
type opWorkView struct {
	Current *opTurnView   `json:"current,omitempty"`
	Running []*opTurnView `json:"running,omitempty"`
	Queue   []turnView    `json:"queue,omitempty"`
}

// turnN is the number of the turn whose folder dir is, 0 when it is none.
func turnN(dir string) int {
	digits, ok := strings.CutPrefix(path.Clean(dir), operatorTurns+"/")
	n, err := strconv.Atoi(digits)
	if !ok || err != nil || n < 1 {
		return 0
	}
	return n
}

func turnOf(t events.Turn) turnView {
	return turnView{ID: t.ID, N: turnN(t.Dir), Kind: t.Kind, Step: t.Step, Item: t.Item, Steps: t.Steps, Ask: t.Ask, Queued: t.Queued, Started: t.Started,
		Ended: t.Ended, Outcome: t.Outcome, Verdict: t.Verdict, Error: t.Error, Reply: t.Reply, dir: t.Dir}
}

// turnFile is what the page reads of a turn's turn.json.
type turnFile struct {
	N       int        `json:"n"`
	Kind    string     `json:"kind"`
	Step    string     `json:"step"`
	Item    *int       `json:"item"`
	Ask     string     `json:"ask"`
	Queued  time.Time  `json:"queued"`
	Started *time.Time `json:"started"`
	Ended   *time.Time `json:"ended"`
	Outcome string     `json:"outcome"`
	Verdict string     `json:"verdict"`
	Result  string     `json:"result"`
	Error   string     `json:"error"`
}

// readTurn reads the turn.json of the turn folder dir through r.
func readTurn(r *content.Reader, dir string) (turnFile, error) {
	var f turnFile
	b, err := r.File(path.Join(dir, "turn.json"))
	if err != nil {
		return f, err
	}
	return f, json.Unmarshal(b, &f)
}

// withResult is t with what its turn.json says it gave, once it ended.
// w.mu must be held.
func (w *Web) withResult(t turnView) turnView {
	if t.dir == "" || t.Ended == nil || w.reader == nil {
		return t
	}
	if f, err := readTurn(w.reader, t.dir); err == nil {
		t.Result = f.Result
	}
	return t
}

// changedOperator sends what the operator does now, and each of its turns
// that ended, or left the queue, since the last change. A running turn
// keeps the lines it has while it stays the same turn. w.mu must be held.
func (w *Web) changedOperator(op *model.Operator) {
	var work, shown opWorkView
	for _, t := range op.Running {
		cur := &opTurnView{turnView: turnOf(t)}
		if i := slices.IndexFunc(w.work.Running, func(had *opTurnView) bool { return had.ID == cur.ID && had.dir == cur.dir }); i >= 0 {
			cur.Lines = w.work.Running[i].Lines
		}
		work.Running = append(work.Running, cur)
		shown.Running = append(shown.Running, &opTurnView{turnView: cur.turnView})
	}
	if len(work.Running) > 0 {
		work.Current, shown.Current = work.Running[0], shown.Running[0]
	}
	for _, t := range op.Queue {
		work.Queue = append(work.Queue, turnOf(t))
	}
	shown.Queue = work.Queue
	w.work = work
	w.sendOnce("work", message{Type: "op_work", Work: &shown})
	for _, t := range op.Turns {
		v := turnOf(t)
		key := "turn " + v.dir
		if v.dir == "" {
			key = "turn " + v.ID + " " + v.Queued.String()
		}
		b, _ := json.Marshal(t)
		if w.sent[key] == string(b) {
			continue
		}
		w.sent[key] = string(b)
		v = w.withResult(v)
		if v.N > 0 {
			w.turns = slices.DeleteFunc(w.turns, func(x turnView) bool { return x.N == v.N })
		}
		w.turns = append(w.turns, v)
		if len(w.turns) > model.KeptTurns {
			w.turns = slices.Delete(w.turns, 0, len(w.turns)-model.KeptTurns)
		}
		w.broadcast(message{Type: "op_turn", Turn: &v})
	}
}

// operatorReply is what ask, reflect, note and turn answer with: the
// operator's answer, its reflection, a note and the issues it saw, or a
// turn's transcript, with the file of the run folder each was written to,
// or why it failed. Ask and reflect also answer with Turn, the turn that
// answered, so a page whose events ended with the run can show it.
type operatorReply struct {
	Turn       *turnView `json:"turn,omitempty"`
	Answer     string    `json:"answer,omitempty"`
	Reflection string    `json:"reflection,omitempty"`
	Note       string    `json:"note,omitempty"`
	Issues     []string  `json:"issues,omitempty"`
	Transcript string    `json:"transcript,omitempty"`
	Path       string    `json:"path,omitempty"`
	Error      string    `json:"error,omitempty"`
}

// operatorCode is the status of a refusal or failure of the operator.
func operatorCode(err error) int {
	var r refusal
	switch {
	case errors.Is(err, errNoOperator), errors.Is(err, errRunGoes), errors.Is(err, errReflecting), errors.Is(err, errNoReflect), errors.Is(err, errNoAsk),
		errors.Is(err, errNotWaiting), errors.Is(err, errReadOnly), errors.As(err, &r):
		return http.StatusConflict
	case errors.Is(err, errNoNoteFound):
		return http.StatusNotFound
	}
	return http.StatusBadGateway
}

// runnerTakes says a runner takes the operator's replies now: the page has
// not ended, the run has an operator and its done event has not come.
// w.mu must be held.
func (w *Web) runnerTakes() bool {
	return !w.over && w.view.ask && w.view.state != events.RunDone
}

// awaitEnd waits, once the run's done event came, for the page to end, so
// the operator is asked in this process once its runner is gone. It
// returns at once while the run goes.
func (w *Web) awaitEnd(ctx context.Context) {
	w.mu.Lock()
	done := w.view.state == events.RunDone && !w.over
	w.mu.Unlock()
	if !done {
		return
	}
	select {
	case <-w.finished:
	case <-ctx.Done():
	}
}

// askTurn appends an operator reply of action, with question for an ask,
// and waits for the turn it made to end. It gives the turn, what it gave
// and the file that holds it.
func (w *Web) askTurn(ctx context.Context, action, question string) (*turnView, string, string, error) {
	id := attach.NewID()
	var turn *events.Turn
	var refused error
	err := w.await(ctx, events.OperatorReply{ReplyMeta: events.ReplyMeta{ID: id}, Operator: action, Question: question}, 0, func(line *events.Line) bool {
		if line == nil {
			return false
		}
		switch e := line.Value.(type) {
		case *events.Error:
			if e.Reply == id {
				refused = refusalOf(e)
				return true
			}
		case *events.OperatorTurn:
			if e.Turn.Reply == id {
				t := e.Turn
				turn = &t
				return true
			}
		}
		return false
	})
	switch {
	case err != nil:
		return nil, "", "", err
	case refused != nil:
		return nil, "", "", refused
	case turn == nil:
		return nil, "", "", errNotWaiting
	}
	w.mu.Lock()
	v := w.withResult(turnOf(*turn))
	reader := w.reader
	w.mu.Unlock()
	if v.Outcome != outcomeDone {
		msg := v.Error
		if msg == "" {
			msg = "its turn ended " + v.Outcome
		}
		return &v, "", "", errors.New(msg)
	}
	return &v, v.Result, resultFile(reader, action, v), nil
}

// resultFile is the file the operator wrote the result of the turn t to:
// the answer that holds it for an ask, reflection.md for a reflect, else
// the turn's turn.json.
func resultFile(r *content.Reader, action string, t turnView) string {
	dir := r.Dir()
	if action == events.OperatorReflect {
		return filepath.Join(dir, "operator", "reflection.md")
	}
	answers, _ := filepath.Glob(filepath.Join(dir, "operator", "answers", "*.md"))
	for _, p := range slices.Backward(answers) {
		if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) == strings.TrimSpace(t.Result) {
			return p
		}
	}
	return filepath.Join(dir, filepath.FromSlash(t.dir), "turn.json")
}

// newestTurn is the newest turn of kind in the run folder, queued at from
// or later, read from its turn.json, for a turn this process ran after the
// run ended, which no event names.
func (w *Web) newestTurn(kind string, from time.Time) *turnView {
	w.mu.Lock()
	reader := w.reader
	w.mu.Unlock()
	if reader == nil {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(reader.Dir(), filepath.FromSlash(operatorTurns)))
	if err != nil {
		return nil
	}
	var best *turnView
	for _, e := range entries {
		n, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := operatorTurns + "/" + e.Name()
		f, err := readTurn(reader, dir)
		if err != nil || f.Kind != kind || f.Queued.Before(from) || best != nil && best.N > n {
			continue
		}
		best = &turnView{N: n, Kind: f.Kind, Step: f.Step, Item: f.Item, Ask: f.Ask, Queued: f.Queued, Started: f.Started, Ended: f.Ended,
			Outcome: f.Outcome, Verdict: f.Verdict, Result: f.Result, Error: f.Error, dir: dir}
	}
	return best
}

// ask puts a person's question to the operator: through the runner while
// it takes replies, through the operator the command line opens once the
// run ended.
func (w *Web) ask(ctx context.Context, question string) (*turnView, string, string, error) {
	w.awaitEnd(ctx)
	w.mu.Lock()
	live, after, ended, reader := w.runnerTakes(), w.after.Ask, w.over && w.exit != nil && w.view.operated, w.reader
	switch {
	case live:
		w.mu.Unlock()
		return w.askTurn(ctx, events.OperatorAsk, question)
	case ended && after != nil && reader != nil && w.lingered:
		w.mu.Unlock()
		return nil, "", "", errNoAsk
	case ended && after != nil && reader != nil:
		w.asking++
		w.stir()
		w.mu.Unlock()
		defer func() {
			w.mu.Lock()
			w.asking--
			w.stir()
			w.mu.Unlock()
		}()
		asked := time.Now().UTC()
		answer, path, err := after(ctx, reader.Dir(), question)
		return w.newestTurn(turnAnswer, asked), answer, path, err
	}
	w.mu.Unlock()
	return nil, "", "", errNoOperator
}

// reflect has the operator look back at the run once it ended, one
// reflection at a time: through the runner while it takes replies, in
// this process once it is gone.
func (w *Web) reflect(ctx context.Context) (*turnView, string, string, error) {
	w.awaitEnd(ctx)
	w.mu.Lock()
	if w.runnerTakes() {
		w.mu.Unlock()
		t, text, path, err := w.askTurn(ctx, events.OperatorReflect, "")
		var r refusal
		if errors.As(err, &r) && !w.ended() {
			err = errRunGoes
		}
		return t, text, path, err
	}
	run, reader := w.after.Reflect, w.reader
	switch {
	case !w.over || run == nil || !w.view.operated || reader == nil:
		w.mu.Unlock()
		if !w.over && w.view.state != events.RunDone {
			return nil, "", "", errRunGoes
		}
		return nil, "", "", errNoOperator
	case w.exit == nil:
		w.mu.Unlock()
		return nil, "", "", errNoOperator
	case w.reflecting != nil:
		w.mu.Unlock()
		return nil, "", "", errReflecting
	case w.lingered:
		w.mu.Unlock()
		return nil, "", "", errNoReflect
	}
	done := make(chan struct{})
	w.reflecting = done
	w.refreshRun()
	w.stir()
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.reflecting = nil
		w.refreshRun()
		w.stir()
		w.mu.Unlock()
		close(done)
	}()
	asked := time.Now().UTC()
	text, path, err := run(ctx, reader.Dir())
	return w.newestTurn(turnReflection, asked), text, path, err
}

// ended says the run's done event came.
func (w *Web) ended() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.view.state == events.RunDone
}

// Linger keeps the server up after the run ended, when the page offers
// to ask the operator or have it reflect: while a page is connected, or a
// question or a reflection runs here, and once none is, for reflectWait
// more, for a page to connect or reconnect. It returns at once when the
// page offers neither, and when ctx ends. Once it returns, a question or a
// Self-reflect a page posts is refused, and the page, whose events end as
// the server stops, greys both out.
func (w *Web) Linger(ctx context.Context) {
	if !w.Offers() {
		return
	}
	for {
		w.mu.Lock()
		busy := w.keptUp()
		stirred := w.stirred
		if busy {
			w.held++
		}
		w.mu.Unlock()
		var grace <-chan time.Time
		var t *time.Timer
		if !busy {
			t = time.NewTimer(w.reflectWait)
			grace = t.C
		}
		ended := false
		select {
		case <-ctx.Done():
			ended = w.stopLingering(true)
		case <-stirred:
		case <-grace:
			ended = w.stopLingering(false)
		}
		if t != nil {
			t.Stop()
		}
		if ended {
			return
		}
	}
}

// keptUp says a page is connected, or a question or a reflection runs
// here, which keeps the server up. w.mu must be held.
func (w *Web) keptUp() bool {
	return w.watching > 0 || w.reflecting != nil || w.asking > 0
}

// stopLingering ends Linger's offer, unless something keeps the server up
// and not now says so. It says whether it ended it.
func (w *Web) stopLingering(now bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !now && w.keptUp() {
		return false
	}
	w.lingered = true
	return true
}

// Offers says the run ended and the page offers to ask its operator or
// have it reflect, in this process, so Linger keeps the server up for it.
func (w *Web) Offers() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return (w.after.Reflect != nil || w.after.Ask != nil) && w.view.operated && w.reader != nil && w.exit != nil && !w.lingered
}

// askReply puts the question a page posts as {"reply": "operator",
// "operator": "ask", "question": "..."} to the run's operator, and answers
// with the operator's answer.
func (w *Web) askReply(rw http.ResponseWriter, r *http.Request, question string) {
	if strings.TrimSpace(question) == "" {
		respond(rw, http.StatusBadRequest, operatorReply{Error: errNoQuestion.Error()})
		return
	}
	turn, answer, path, err := w.ask(r.Context(), question)
	if err != nil {
		respond(rw, operatorCode(err), operatorReply{Error: err.Error(), Turn: turn})
		return
	}
	respond(rw, http.StatusOK, operatorReply{Answer: answer, Path: path, Turn: turn})
}

// reflectReply has the operator of a run that ended reflect on it, a
// conflict while the run goes.
func (w *Web) reflectReply(rw http.ResponseWriter, r *http.Request) {
	turn, reflection, path, err := w.reflect(r.Context())
	if err != nil {
		respond(rw, operatorCode(err), operatorReply{Error: err.Error(), Turn: turn})
		return
	}
	respond(rw, http.StatusOK, operatorReply{Reflection: reflection, Path: path, Turn: turn})
}

// stopReply stops the operator's turn id a page posts, running or queued.
func (w *Web) stopReply(rw http.ResponseWriter, r *http.Request, turn string) {
	if turn == "" {
		respond(rw, http.StatusBadRequest, reply{Error: errNoTurnID.Error()})
		return
	}
	w.mu.Lock()
	live := w.runnerTakes()
	w.mu.Unlock()
	if !live {
		respond(rw, http.StatusConflict, reply{Error: errNoStop.Error()})
		return
	}
	id := attach.NewID()
	var refused error
	err := w.await(r.Context(), events.OperatorReply{ReplyMeta: events.ReplyMeta{ID: id}, Operator: events.OperatorStop, Turn: turn}, outcomeWait, func(line *events.Line) bool {
		if line == nil {
			return false
		}
		switch e := line.Value.(type) {
		case *events.Error:
			if e.Reply == id {
				refused = refusalOf(e)
				return true
			}
		case *events.OperatorTurn:
			return e.Turn.ID == turn
		}
		return false
	})
	switch {
	case errors.Is(err, errNoOutcome):
	case err != nil:
		respond(rw, http.StatusConflict, reply{Error: err.Error()})
		return
	case refused != nil:
		respond(rw, http.StatusConflict, reply{Error: refused.Error()})
		return
	}
	respond(rw, http.StatusOK, reply{OK: true})
}

// serveNote answers content?of=note&step=<name> with the operator's latest
// note on that step, whole, and the run's with no step: from
// operator/notes.md, or as the events cut it when that has none.
func (w *Web) serveNote(rw http.ResponseWriter, q url.Values) {
	step := q.Get("step")
	w.mu.Lock()
	reader, heard := w.reader, ""
	if step == "" {
		if w.view.op != nil {
			heard = w.view.op.Note
		}
	} else if s := w.steps[step]; s != nil {
		heard = s.Note
	}
	w.mu.Unlock()
	if reader != nil {
		if note, err := reader.Note(step); err == nil {
			respond(rw, http.StatusOK, operatorReply{Note: note.Text, Issues: note.Issues})
			return
		}
	}
	if heard == "" {
		respond(rw, http.StatusNotFound, operatorReply{Error: errNoNoteFound.Error()})
		return
	}
	respond(rw, http.StatusOK, operatorReply{Note: heard})
}

// serveTranscript answers content?of=transcript&n=<n> with the transcript
// of the operator's turn n, from operator/turns/<n>/transcript.md.
func (w *Web) serveTranscript(rw http.ResponseWriter, q url.Values) {
	n, err := strconv.Atoi(q.Get("n"))
	if err != nil || n < 1 {
		respond(rw, http.StatusBadRequest, operatorReply{Error: "a turn's transcript is read as content?of=transcript&n=<number>"})
		return
	}
	w.mu.Lock()
	reader := w.reader
	w.mu.Unlock()
	if reader == nil {
		respond(rw, http.StatusNotFound, operatorReply{Error: errNoTurnDir.Error()})
		return
	}
	text, err := reader.Transcript(operatorTurns + "/" + strconv.Itoa(n))
	if err != nil {
		respond(rw, http.StatusNotFound, operatorReply{Error: "the operator's turn " + strconv.Itoa(n) + " has no transcript"})
		return
	}
	respond(rw, http.StatusOK, operatorReply{Transcript: text})
}
