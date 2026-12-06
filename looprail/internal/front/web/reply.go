package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// The replies a page posts to /token/reply, named by the body's reply.
const (
	replyAnswer   = "answer"
	replyControl  = "control"
	replyOperator = "operator"
	replyTitle    = "title"
)

// The content a page reads from /token/content, named by of.
const (
	contentSearch     = "search"
	contentNote       = "note"
	contentTranscript = "transcript"
	contentLines      = "lines"
	contentOutput     = "output"
	contentBrief      = "brief"
	contentState      = "state"
	contentAttachment = "attachment"
)

// replyPost is what every post names: the reply it is, and for an operator
// reply, what it asks of the operator.
type replyPost struct {
	Reply    string `json:"reply"`
	Operator string `json:"operator"`
	Question string `json:"question"`
	ID       string `json:"id"`
	// Title is a title reply's title, nil when the post holds none.
	Title *string `json:"title"`
}

// serveReply takes what a person does on the page, posted as a JSON object
// whose reply names it: answer (a question, the inputs form or a
// checkpoint, as post holds them, and {"id": "inputs", "cancel": true}
// to decline the inputs form, which ends the run before any step),
// control ({"action": "pause"}) or operator ({"operator": "ask",
// "question": "..."}, {"operator": "reflect"} or {"operator": "stop",
// "id": "<turn>"}) or title ({"title": "..."}, empty to clear it). It is
// refused from anywhere but the page.
func (w *Web) serveReply(rw http.ResponseWriter, r *http.Request) {
	if err := w.sameSite(r); err != nil {
		respond(rw, http.StatusForbidden, reply{Error: err.Error()})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var p replyPost
	if err == nil {
		err = json.Unmarshal(body, &p)
	}
	if err != nil {
		respond(rw, http.StatusBadRequest, reply{Error: "a reply is posted as a JSON object"})
		return
	}
	switch {
	case p.Reply == replyAnswer:
		w.answer(rw, r, body)
	case p.Reply == replyControl:
		w.control(rw, r, body)
	case p.Reply == replyOperator && p.Operator == events.OperatorAsk:
		w.askReply(rw, r, p.Question)
	case p.Reply == replyOperator && p.Operator == events.OperatorReflect:
		w.reflectReply(rw, r)
	case p.Reply == replyOperator && p.Operator == events.OperatorStop:
		w.stopReply(rw, r, p.ID)
	case p.Reply == replyOperator:
		respond(rw, http.StatusBadRequest, reply{Error: `an operator reply names "operator": "ask", "reflect" or "stop"`})
	case p.Reply == replyTitle:
		w.titleReply(rw, r, p.Title)
	default:
		respond(rw, http.StatusBadRequest, reply{Error: `a reply names "reply": "answer", "control", "operator" or "title"`})
	}
}

// serveContent answers what the events point to, which the page cannot
// read from the run folder itself, named by of: search (a page of the
// run's log records, the trail's and a step's), note, transcript and lines
// (an operator's turn n), output (a shell step's output.log), brief (a
// brief the design names), state (what a step run saw of the state at
// its start) and attachment (a file an open agent's question shows).
func (w *Web) serveContent(rw http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	switch q.Get("of") {
	case contentSearch:
		w.serveSearch(rw, q)
	case contentNote:
		w.serveNote(rw, q)
	case contentTranscript:
		w.serveTranscript(rw, q)
	case contentLines:
		w.serveLines(rw, q)
	case contentOutput:
		w.serveOutput(rw, q)
	case contentBrief:
		w.serveBrief(rw, q)
	case contentState:
		w.serveState(rw, q)
	case contentAttachment:
		w.serveAttachment(rw, q)
	default:
		respond(rw, http.StatusBadRequest, reply{Error: "content is read with of: search, note, transcript, lines, output, brief, state or attachment"})
	}
}

// contentReply is what output, brief and lines answer with.
type contentReply struct {
	Output string             `json:"output,omitempty"`
	Brief  *string            `json:"brief,omitempty"`
	Lines  []content.TurnLine `json:"lines,omitempty"`
	Error  string             `json:"error,omitempty"`
}

// contentReader is the content reader, nil before the page attached. w.mu must
// not be held.
func (w *Web) contentReader() *content.Reader {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reader
}

// serveLines answers content?of=lines&n=<n> with the lines of the
// operator's turn n.
func (w *Web) serveLines(rw http.ResponseWriter, q url.Values) {
	n, err := strconv.Atoi(q.Get("n"))
	if err != nil || n < 1 {
		respond(rw, http.StatusBadRequest, contentReply{Error: "a turn's lines are read as content?of=lines&n=<number>"})
		return
	}
	reader := w.contentReader()
	if reader == nil {
		respond(rw, http.StatusNotFound, contentReply{Error: errNoTurnDir.Error()})
		return
	}
	lines, err := reader.TurnLines(operatorTurns + "/" + strconv.Itoa(n))
	if err != nil {
		respond(rw, http.StatusNotFound, contentReply{Error: "the operator's turn " + strconv.Itoa(n) + " has no lines"})
		return
	}
	respond(rw, http.StatusOK, contentReply{Lines: lines})
}

// serveOutput answers content?of=output&step=<name>[&item=<n>] with the
// whole output.log the step, or its item, names now.
func (w *Web) serveOutput(rw http.ResponseWriter, q url.Values) {
	item, err := number(q, "item")
	if err != nil {
		respond(rw, http.StatusBadRequest, contentReply{Error: err.Error()})
		return
	}
	w.mu.Lock()
	rel, reader := w.outputLogs[outputKey(q.Get("step"), item)], w.reader
	w.mu.Unlock()
	if rel == "" || reader == nil {
		respond(rw, http.StatusNotFound, contentReply{Error: "the run names no output.log of " + outputKey(q.Get("step"), item)})
		return
	}
	b, err := reader.Output(rel)
	if err != nil {
		respond(rw, http.StatusNotFound, contentReply{Error: err.Error()})
		return
	}
	respond(rw, http.StatusOK, contentReply{Output: string(b)})
}

// serveBrief answers content?of=brief&path=<path> with the brief a step of
// the run's design names at path.
func (w *Web) serveBrief(rw http.ResponseWriter, q url.Values) {
	var design *events.Design
	w.model.Read(func(run *model.Run) { design = run.Design })
	reader := w.contentReader()
	if reader == nil {
		respond(rw, http.StatusNotFound, contentReply{Error: "the page has not attached to the run yet"})
		return
	}
	b, err := reader.DesignBrief(design, q.Get("path"))
	if err != nil {
		respond(rw, http.StatusNotFound, contentReply{Error: err.Error()})
		return
	}
	text := string(b)
	respond(rw, http.StatusOK, contentReply{Brief: &text})
}
