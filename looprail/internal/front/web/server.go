package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SkyG-Org/Looprail/looprail/internal/httpx"
	"io"
	"mime"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// message is one server-sent event. Type says which of the other fields it
// carries.
type message struct {
	Type     string      `json:"type"`
	Run      *runView    `json:"run,omitempty"`
	Steps    []*stepView `json:"steps,omitempty"`
	Step     *stepView   `json:"step,omitempty"`
	Requests []*request  `json:"requests,omitempty"`
	Request  *request    `json:"request,omitempty"`
	ID       string      `json:"id,omitempty"`
	Name     string      `json:"name,omitempty"`
	// To is the name a moved step has now, its loop path.
	To   string    `json:"to,omitempty"`
	Line *liveLine `json:"line,omitempty"`
	// Note is the operator's note on the step Name, cut.
	Note   string               `json:"note,omitempty"`
	Limits map[string]limitView `json:"limits,omitempty"`
	Trail  []trailLine          `json:"trail,omitempty"`
	Record *record              `json:"record,omitempty"`
	// Records are the run's last log records, oldest first.
	Records []record `json:"records,omitempty"`
	// Work is what the operator does now, OpLine a line of one of its
	// running turns, named by ID, Turn a turn of it that ended and Turns those that
	// ended, oldest first.
	Work   *opWorkView `json:"work,omitempty"`
	OpLine *opLine     `json:"op_line,omitempty"`
	Turn   *turnView   `json:"turn,omitempty"`
	Turns  []turnView  `json:"turns,omitempty"`
	// Design is the run's design event, as the runner sent it, and Kinds
	// the home's kind limits: the snapshot's, and a design message's.
	Design *events.Design `json:"design,omitempty"`
	Kinds  map[string]int `json:"kinds,omitempty"`
	// States are every run's state, the snapshot's, and State one that
	// started or changed.
	States []*stateView `json:"states,omitempty"`
	State  *stateView   `json:"state,omitempty"`
}

// client is one page following the events. ch is closed when the client
// fell so far behind that it is dropped; it reconnects and starts again
// from a snapshot.
type client struct {
	ch chan []byte
}

// Token returns a fresh random token for the pages' address.
func Token() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Loopback reports whether host, an IP or a name, stays on this machine.
func Loopback(host string) bool { return httpx.Loopback(host) }

func allowedHosts(addr string) []string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return []string{addr}
	}
	hosts := []string{addr, net.JoinHostPort("localhost", port)}
	if host == "::1" || host == "127.0.0.1" {
		hosts = append(hosts, net.JoinHostPort("127.0.0.1", port), net.JoinHostPort("::1", port))
	}
	return hosts
}

// broadcast sends m to every page. It is called with mu held, so the pages
// get the events in the order they happened, after the snapshot each started
// from.
func (w *Web) broadcast(m message) {
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	w.sendRaw(b)
}

// sendRaw sends the message b to every page, and drops a page whose queue
// is full. mu must be held.
func (w *Web) sendRaw(b []byte) {
	for c := range w.clients {
		select {
		case c.ch <- b:
		default:
			close(c.ch)
			delete(w.clients, c)
		}
	}
}

// Handler serves the first page at /token/, the Simple page at
// /token/simple, its changes at /token/view, the Expert page at
// /token/expert and its events at /token/events,
// takes what a person does on the page at /token/reply and the files they
// send with an answer at /token/upload, and serves what the events point to
// at /token/content. It refuses a request whose Host is not
// this server's loopback address, and a post from another site.
func (w *Web) Handler() http.Handler {
	return http.HandlerFunc(w.serve)
}

// routes are the paths under /token/ the server answers, each with the one
// method it takes.
var routes = map[string]string{"": http.MethodGet, "simple": http.MethodGet, "expert": http.MethodGet, "view": http.MethodGet,
	"events": http.MethodGet, "reply": http.MethodPost, "content": http.MethodGet, "upload": http.MethodPost}

func (w *Web) serve(rw http.ResponseWriter, r *http.Request) {
	if !w.hostOK(r.Host) {
		http.Error(rw, "this server answers only on its loopback address", http.StatusMisdirectedRequest)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/")
	tok, sub, slash := strings.Cut(rest, "/")
	if !ok || subtle.ConstantTimeCompare([]byte(tok), []byte(w.token)) != 1 {
		http.NotFound(rw, r)
		return
	}
	method, known := routes[sub]
	switch {
	case !slash:
		http.Redirect(rw, r, "/"+w.token+"/", http.StatusFound)
	case !known:
		http.NotFound(rw, r)
	case r.Method != method:
		http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
	case sub == "simple" || sub == "" && !w.isExpertFirst():
		w.serveSimple(rw, r)
	case sub == "expert" || sub == "":
		w.servePage(rw)
	case sub == "view":
		w.serveView(rw, r)
	case sub == "events":
		w.serveEvents(rw, r)
	case sub == "reply":
		w.serveReply(rw, r)
	case sub == "upload":
		w.serveUpload(rw, r)
	default:
		w.serveContent(rw, r)
	}
}

func (w *Web) hostOK(host string) bool {
	for _, h := range w.hosts {
		if strings.EqualFold(host, h) {
			return true
		}
	}
	return false
}

func (w *Web) servePage(rw http.ResponseWriter) {
	w.mu.Lock()
	page := w.page
	w.mu.Unlock()
	if page == nil {
		http.Error(rw, "the looprail is still loading; reload in a moment", http.StatusServiceUnavailable)
		return
	}
	writePage(rw, w.themed(page))
}

// writePage answers with page, under the pages' content policy: no other
// host, inline styles and scripts, connections to this server only.
func writePage(rw http.ResponseWriter, page []byte) {
	h := rw.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data: 'self'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
	rw.Write(page)
}

// serveEvents sends the whole current state, then every change queued for
// the page, until the page is dropped, the request goes away or Close ends
// it. The run's end does not end it: a page that followed the run gets the
// end and stays connected, and one that connects after the end gets the
// snapshot and stays too, so the server knows a page is open. The end
// waits for each page that followed the run to get it.
func (w *Web) serveEvents(rw http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(rw)
	h := rw.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	c := &client{ch: make(chan []byte, clientBuffer)}
	w.mu.Lock()
	head := marshal(w.snapshot())
	// finished is the run's end this page waits to get, nil once it got it
	// or when it connected after it.
	finished := w.finished
	if w.over {
		finished = nil
	} else {
		w.pages.Add(1)
	}
	w.clients[c] = true
	w.watching++
	w.stir()
	w.mu.Unlock()
	defer func() {
		w.unwatch(c)
		if finished != nil {
			w.pages.Done()
		}
	}()
	rw.WriteHeader(http.StatusOK)
	if writeEvent(rw, head) != nil || rc.Flush() != nil {
		return
	}
	tick := time.NewTicker(keepAlive)
	defer tick.Stop()
	for {
		select {
		case b, ok := <-c.ch:
			if !ok {
				return
			}
			if writeEvent(rw, b) != nil || rc.Flush() != nil {
				return
			}
		case <-finished:
			if !drain(rw, c.ch) || rc.Flush() != nil {
				return
			}
			finished = nil
			w.pages.Done()
		case <-w.closing:
			drain(rw, c.ch)
			rc.Flush()
			return
		case <-tick.C:
			if _, err := io.WriteString(rw, ": keep-alive\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

// drain writes the events still queued for the page, the run's end last.
// It says whether the page may go on: its queue is open and each write
// went.
func drain(rw io.Writer, ch <-chan []byte) bool {
	for {
		select {
		case b, ok := <-ch:
			if !ok || writeEvent(rw, b) != nil {
				return false
			}
		default:
			return true
		}
	}
}

// unwatch drops the page c, which no longer follows the events.
func (w *Web) unwatch(c *client) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.clients[c] {
		delete(w.clients, c)
		close(c.ch)
	}
	w.watching--
	w.stir()
}

func writeEvent(rw io.Writer, b []byte) error {
	_, err := fmt.Fprintf(rw, "data: %s\n\n", b)
	return err
}

// snapshot is the whole state the page shows now. w.mu must be held.
func (w *Web) snapshot() message {
	m := message{Type: "snapshot", Run: &w.view.run, Steps: []*stepView{}, Requests: w.requests, Limits: w.limits, Trail: w.trail,
		Records: w.records.list(), Turns: w.turns, Design: w.design, Kinds: w.kinds}
	if w.view.run.Operator != nil {
		m.Work = &w.work
	}
	for _, name := range w.order {
		m.Steps = append(m.Steps, w.stepNow(name))
	}
	for _, key := range w.stateOrder {
		m.States = append(m.States, w.states[key])
	}
	if m.Requests == nil {
		m.Requests = []*request{}
	}
	return m
}

// post is the body a page posts to answer a request, with reply answer: the
// inputs form's values, or {"id": "inputs", "cancel": true} to end the run
// before any step instead; a question's text, choice or values; a
// checkpoint's or proceed question's continue; or the confirmation.
type post struct {
	ID       string  `json:"id"`
	Action   *string `json:"action"`
	Text     *string `json:"text"`
	Continue *bool   `json:"continue"`
	// Values are the inputs form's texts by name, or the answer to an
	// agent's question in its kind's shape.
	Values  json.RawMessage `json:"values"`
	Confirm *confirmPost    `json:"confirm"`
	Migrate *migratePost    `json:"migrate"`
	// Authorize answers the sign-in form: paste with the address the
	// browser ended on, retry or cancel; on a form of harnesses also method
	// with a method's id, input with the text typed, or skip.
	Authorize *authorizePost `json:"authorize"`
	// Cancel declines the inputs form, and is refused on any other request.
	Cancel bool `json:"cancel"`
}

// What a request of each kind is answered with, as a post that does not fit
// it is told.
const (
	takesMigrate    = `the offer to update posts {"id": "migrate", "migrate": {"update": true}}`
	takesConfirm    = `the confirmation posts {"id": "confirm", "confirm": {"start": true, "inputs": {"name": "text"}}}`
	takesInputs     = `the inputs form posts {"id": "...", "values": {"name": "text"}}, or {"id": "...", "cancel": true} to cancel the run`
	takesQuestion   = `a question is answered with {"id": "...", "text": "..."} or {"id": "...", "action": "<choice>"}`
	takesAgent      = `an agent's question is answered with {"id": "...", "values": ...} or {"id": "...", "action": "decline"}`
	takesStepTyped  = `a human step's question with input is answered with {"id": "...", "values": ...}`
	takesCheckpoint = `a checkpoint is answered with {"id": "...", "continue": true or false}`
	takesProceed    = `a proceed question is answered with {"id": "...", "continue": true or false}`
	takesAuthorize  = `the sign-in posts {"id": "...", "authorize": {"action": "paste", "url": "<the address the browser ended on>"}}, or the action retry or cancel; a sign-in to harnesses also takes {"action": "method", "method": "<id>"}, {"action": "input", "text": "..."} or {"action": "skip"}`
)

// takes is what req is answered with.
func takes(req *request) string {
	switch req.Kind {
	case model.KindMigrate:
		return takesMigrate
	case model.KindConfirm:
		return takesConfirm
	case model.KindInputs:
		return takesInputs
	case model.KindQuestion:
		switch {
		case req.Source == events.SourceAgent:
			return takesAgent
		case typedOf(req):
			return takesStepTyped
		}
		return takesQuestion
	case model.KindProceed:
		return takesProceed
	case model.KindAuthorize:
		return takesAuthorize
	}
	return takesCheckpoint
}

type reply struct {
	OK     bool       `json:"ok,omitempty"`
	Error  string     `json:"error,omitempty"`
	Errors []fieldErr `json:"errors,omitempty"`
}

func respond(rw http.ResponseWriter, code int, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
	rw.WriteHeader(code)
	json.NewEncoder(rw).Encode(v)
}

// sameSite holds when the post comes from this server's own page: a
// browser names the page's origin in Origin, and marks a post from another
// site in Sec-Fetch-Site. The JSON body also needs a content type no plain
// form can send.
func (w *Web) sameSite(r *http.Request) error {
	if err := sameOrigin(r); err != nil {
		return err
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return errors.New("an answer is posted as application/json")
	}
	return nil
}

// sameOrigin holds when the browser names no other site as the post's
// origin.
func sameOrigin(r *http.Request) error {
	if o := r.Header.Get("Origin"); o != "" && !strings.EqualFold(o, "http://"+r.Host) {
		return fmt.Errorf("a post from %s is refused: only the run's own page may answer", o)
	}
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" && s != "none" {
		return fmt.Errorf("a %s post is refused: only the run's own page may answer", s)
	}
	return nil
}

// open is a copy of the open request id, nil when none is. w.mu must be
// held.
func (w *Web) open(id string) *request {
	for _, r := range w.requests {
		if r.ID == id {
			cp := *r
			return &cp
		}
	}
	return nil
}

// answer answers the request a page posts, with the reply its kind takes,
// and waits for the run's outcome: the request closed, or the error event
// that names the reply.
func (w *Web) answer(rw http.ResponseWriter, r *http.Request, body []byte) {
	var p post
	if err := json.Unmarshal(body, &p); err != nil {
		respond(rw, http.StatusBadRequest, reply{Error: "the answer is not a JSON object"})
		return
	}
	w.mu.Lock()
	req := w.open(p.ID)
	w.mu.Unlock()
	if req == nil {
		respond(rw, http.StatusConflict, reply{Error: errNotWaiting.Error()})
		return
	}
	if p.Cancel && req.Kind != model.KindInputs {
		respond(rw, http.StatusBadRequest, reply{Error: "only the inputs form takes cancel: " + takes(req)})
		return
	}
	switch req.Kind {
	case model.KindMigrate:
		w.answerMigrate(rw, r, req, p)
	case model.KindConfirm:
		w.answerConfirm(rw, r, req, p)
	case model.KindInputs:
		w.answerInputs(rw, r, req, p)
	case model.KindAuthorize:
		w.answerAuthorize(rw, r, req, p)
	case model.KindQuestion:
		if typedOf(req) && (len(p.Values) > 0 || p.Action != nil && *p.Action == actionDecline) {
			w.answerTyped(rw, r, req, p)
			return
		}
		w.answerQuestion(rw, r, req, p)
	default:
		if p.Continue == nil {
			respond(rw, http.StatusBadRequest, reply{Error: takes(req)})
			return
		}
		id := attach.NewID()
		w.answered(rw, r, id, req.ID, false, events.ContinueReply{ReplyMeta: events.ReplyMeta{ID: id}, Continue: p.Continue, Question: req.Kind})
	}
}

// answerQuestion answers the question req with the text or the choice p
// posts. Values answer a typed question alone, which answerTyped takes.
func (w *Web) answerQuestion(rw http.ResponseWriter, r *http.Request, req *request, p post) {
	if len(p.Values) > 0 {
		respond(rw, http.StatusBadRequest, reply{Error: "only a typed question, an agent's or a human step's with input, is answered with values"})
		return
	}
	if p.Text == nil && p.Action == nil {
		respond(rw, http.StatusBadRequest, reply{Error: takesQuestion})
		return
	}
	id := attach.NewID()
	answer := map[string]string{"id": id, "answer": req.ID}
	if p.Action != nil {
		if !slices.Contains(req.Choices, *p.Action) {
			respond(rw, http.StatusBadRequest, reply{Error: fmt.Sprintf("%q is not one of the question's choices (%s)", *p.Action, strings.Join(req.Choices, ", "))})
			return
		}
		answer["action"] = *p.Action
	}
	if p.Text != nil {
		answer["text"] = *p.Text
	}
	w.answered(rw, r, id, req.ID, true, answer)
}

// answered appends answer, the reply id to the open request key, and
// answers the post with its outcome: the request closed by this reply, or
// the run's refusal of it. A question closes with the closed event that
// names its reply, so one that went with none was answered elsewhere; any
// other request goes once the run takes its answer.
func (w *Web) answered(rw http.ResponseWriter, r *http.Request, id, key string, closes bool, answer any) {
	var refused error
	err := w.await(r.Context(), answer, 0, func(line *events.Line) bool {
		if line == nil {
			if w.open(key) != nil {
				return false
			}
			if closes {
				refused = errNotWaiting
			}
			return true
		}
		switch e := line.Value.(type) {
		case *events.Closed:
			if e.ID == key {
				if e.Reply != id {
					refused = errNotWaiting
				}
				return true
			}
		case *events.Error:
			if e.Reply == id {
				refused = refusalOf(e)
				if e.Error == events.NotWaiting {
					refused = errNotWaiting
				}
				return true
			}
		}
		return false
	})
	switch {
	case err != nil && r.Context().Err() != nil:
		return
	case err != nil:
		respond(rw, http.StatusConflict, reply{Error: err.Error()})
	case refused != nil:
		respond(rw, http.StatusConflict, reply{Error: refused.Error()})
	default:
		respond(rw, http.StatusOK, reply{OK: true})
	}
}

// answerInputs answers the inputs form with the values p posts, each
// turned from its text as the terminal UI does: what is wrong with one is
// answered at once, and what the run finds wrong as its error events say.
// A post with cancel declines the form instead, which ends the run before
// any step, and is answered once the run took it.
func (w *Web) answerInputs(rw http.ResponseWriter, r *http.Request, req *request, p post) {
	values := map[string]any{}
	var bad []fieldErr
	if !p.Cancel {
		var text map[string]string
		if json.Unmarshal(p.Values, &text) != nil || text == nil {
			respond(rw, http.StatusBadRequest, reply{Error: takesInputs})
			return
		}
		if values, bad = convert(req.inputs, text); len(bad) > 0 {
			respond(rw, http.StatusUnprocessableEntity, reply{Errors: bad})
			return
		}
	}
	id := attach.NewID()
	var refused error
	err := w.await(r.Context(), events.InputsReply{ReplyMeta: events.ReplyMeta{ID: id}, Inputs: values, Cancel: p.Cancel}, 0, func(line *events.Line) bool {
		if line == nil {
			return w.open(req.ID) == nil
		}
		if e, ok := line.Value.(*events.Error); ok && e.Reply == id {
			if e.Error == events.BadInput && e.Field != "" {
				bad = append(bad, fieldErr{Field: e.Field, Msg: e.Message})
			} else {
				refused = refusalOf(e)
			}
			return true
		}
		return false
	})
	switch {
	case err != nil && r.Context().Err() != nil:
		return
	case err != nil:
		respond(rw, http.StatusConflict, reply{Error: err.Error()})
	case refused != nil:
		respond(rw, http.StatusConflict, reply{Error: refused.Error()})
	case len(bad) > 0:
		respond(rw, http.StatusUnprocessableEntity, reply{Errors: bad})
	default:
		respond(rw, http.StatusOK, reply{OK: true})
	}
}

// convert turns the form's text into values by each input's schema, as
// LRP-0031 reads text. An empty field is left out, so the invocation's value
// or the default holds.
func convert(inputs []formInput, text map[string]string) (map[string]any, []fieldErr) {
	values := map[string]any{}
	var bad []fieldErr
	for _, in := range inputs {
		s, ok := text[in.name]
		if !ok || s == "" {
			continue
		}
		v, err := in.schema.FromText(s)
		if err != nil {
			bad = append(bad, fieldErr{Field: in.name, Msg: err.Error()})
			continue
		}
		values[in.name] = v
	}
	return values, bad
}

// controls are the actions a page posts as a control.
var controls = []string{events.ControlPause, events.ControlResume, events.ControlKill}

// control hands the action a page posts as {"reply": "control", "action":
// "pause" | "resume" | "kill"} to the run as a control reply. It is a
// conflict once the page ended, while the run takes no control, when the
// action does not apply, as resume to a run that goes, and when the run
// refuses it.
func (w *Web) control(rw http.ResponseWriter, r *http.Request, body []byte) {
	var p struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		respond(rw, http.StatusBadRequest, reply{Error: `a control is posted as {"reply": "control", "action": "pause", "resume" or "kill"}`})
		return
	}
	if !slices.Contains(controls, p.Action) {
		respond(rw, http.StatusBadRequest, reply{Error: fmt.Sprintf("%q is not an action: use pause, resume or kill", p.Action)})
		return
	}
	w.mu.Lock()
	takes, pause := w.view.run.Controls, w.view.run.Pause
	w.mu.Unlock()
	switch {
	case !takes:
		respond(rw, http.StatusConflict, reply{Error: "the run takes no control from this page: it is over, or no runner runs it"})
		return
	case p.Action == events.ControlPause && pause != "":
		respond(rw, http.StatusConflict, reply{Error: "the run is already paused"})
		return
	case p.Action == events.ControlResume && pause == "":
		respond(rw, http.StatusConflict, reply{Error: "the run is not paused"})
		return
	}
	id := attach.NewID()
	var refused error
	err := w.await(r.Context(), events.ControlReply{ReplyMeta: events.ReplyMeta{ID: id}, Control: p.Action}, outcomeWait, func(line *events.Line) bool {
		if line != nil {
			if e, ok := line.Value.(*events.Error); ok && e.Reply == id {
				refused = refusalOf(e)
				return true
			}
			return false
		}
		run := w.view
		switch p.Action {
		case events.ControlPause:
			return run.run.Pause != ""
		case events.ControlResume:
			return run.run.Pause == ""
		}
		return !run.controls || run.state == events.RunDone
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
