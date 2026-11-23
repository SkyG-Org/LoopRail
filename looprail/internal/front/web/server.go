package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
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
	Line     *liveLine   `json:"line,omitempty"`
	// Note is the operator's note on the step Name, cut to noteLimit.
	Note   string               `json:"note,omitempty"`
	Limits map[string]limitView `json:"limits,omitempty"`
	Trail  []trailLine          `json:"trail,omitempty"`
	Record *record              `json:"record,omitempty"`
	// Records are the run's last log records, oldest first.
	Records []record `json:"records,omitempty"`
	// Work is what the operator does now, OpLine a line of its current
	// turn, named by ID, Turn a turn of it that ended and Turns those that
	// ended, oldest first.
	Work   *opWorkView           `json:"work,omitempty"`
	OpLine *opLine               `json:"op_line,omitempty"`
	Turn   *operator.TurnRecord  `json:"turn,omitempty"`
	Turns  []operator.TurnRecord `json:"turns,omitempty"`
}

// client is one page following the events, or one search following the
// records it matches. ch is closed when the client fell so far behind that
// it is dropped; it reconnects and starts again from a snapshot, or a search.
type client struct {
	ch chan []byte
	// filter is the search's, nil for a page.
	filter *logs.Filter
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
func Loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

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
	w.send(m, func(c *client) bool { return c.filter == nil })
}

// send sends m to each client to picks, and drops a client whose queue is
// full. mu must be held.
func (w *Web) send(m message, to func(*client) bool) {
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	for c := range w.clients {
		if !to(c) {
			continue
		}
		select {
		case c.ch <- b:
		default:
			close(c.ch)
			delete(w.clients, c)
		}
	}
}

// Handler serves the page at /token/, its events at /token/events, the
// run's log records at /token/search and /token/search/events, takes
// answers at /token/answer and a person's pause, resume or kill at
// /token/control. It puts a question to the run's operator at /token/ask,
// has it reflect at /token/reflect, stops one of its turns at /token/stop,
// and serves its whole note on a step at /token/note and the transcript
// of one of its turns at /token/turn. It refuses a request whose Host is not this server's
// loopback address, and a post from another site.
func (w *Web) Handler() http.Handler {
	return http.HandlerFunc(w.serve)
}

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
	switch {
	case !slash:
		http.Redirect(rw, r, "/"+w.token+"/", http.StatusFound)
	case sub == "" && r.Method == http.MethodGet:
		w.servePage(rw)
	case sub == "events" && r.Method == http.MethodGet:
		w.serveEvents(rw, r)
	case sub == "answer" && r.Method == http.MethodPost:
		w.serveAnswer(rw, r)
	case sub == "control" && r.Method == http.MethodPost:
		w.serveControl(rw, r)
	case sub == "search" && r.Method == http.MethodGet:
		w.serveSearch(rw, r)
	case sub == "search/events" && r.Method == http.MethodGet:
		w.serveSearchEvents(rw, r)
	case sub == "ask" && r.Method == http.MethodPost:
		w.serveAsk(rw, r)
	case sub == "reflect" && r.Method == http.MethodPost:
		w.serveReflect(rw, r)
	case sub == "note" && r.Method == http.MethodGet:
		w.serveNote(rw, r)
	case sub == "stop" && r.Method == http.MethodPost:
		w.serveStop(rw, r)
	case sub == "turn" && r.Method == http.MethodGet:
		w.serveTranscript(rw, r)
	case slices.Contains([]string{"", "events", "answer", "control", "search", "search/events", "ask", "reflect", "note", "stop", "turn"}, sub):
		http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
	default:
		http.NotFound(rw, r)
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
	h := rw.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
	rw.Write(page)
}

// serveEvents sends the whole current state, then every change, until the
// run is over or the page goes away.
func (w *Web) serveEvents(rw http.ResponseWriter, r *http.Request) {
	w.stream(rw, r, nil, func() []byte { return marshal(w.snapshot()) })
}

// stream follows the events for a page, when filter is nil, or for a search
// that follows the records filter matches. It sends what first gives, when
// first is not nil, then every event queued for the client, until the run is
// over, the client is dropped or the request goes away. first is called with
// mu held. Done waits for a page to get the run's end, not for a search.
func (w *Web) stream(rw http.ResponseWriter, r *http.Request, filter *logs.Filter, first func() []byte) {
	rc := http.NewResponseController(rw)
	h := rw.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	c := &client{ch: make(chan []byte, clientBuffer), filter: filter}
	page := filter == nil
	w.mu.Lock()
	var head []byte
	if first != nil {
		head = first()
	}
	over := w.run.State == "done"
	if !over {
		w.clients[c] = true
		if page {
			w.pages.Add(1)
			w.watching++
		}
	}
	w.mu.Unlock()
	if !over {
		if page {
			defer w.unwatch()
		}
		defer w.drop(c)
	}
	rw.WriteHeader(http.StatusOK)
	if head != nil && writeEvent(rw, head) != nil || rc.Flush() != nil || over {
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
		case <-w.finished:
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
func drain(rw io.Writer, ch <-chan []byte) {
	for {
		select {
		case b, ok := <-ch:
			if !ok || writeEvent(rw, b) != nil {
				return
			}
		default:
			return
		}
	}
}

func (w *Web) unwatch() {
	w.mu.Lock()
	w.watching--
	w.mu.Unlock()
	w.pages.Done()
}

func (w *Web) drop(c *client) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.clients[c] {
		delete(w.clients, c)
		close(c.ch)
	}
}

func writeEvent(rw io.Writer, b []byte) error {
	_, err := fmt.Fprintf(rw, "data: %s\n\n", b)
	return err
}

func (w *Web) snapshot() message {
	m := message{Type: "snapshot", Run: &w.run, Steps: []*stepView{}, Requests: w.requests, Limits: w.limits, Trail: w.trail, Records: w.records.list(), Turns: w.turns}
	if w.run.Operator != nil {
		m.Work = &w.work
	}
	for _, name := range w.order {
		m.Steps = append(m.Steps, w.steps[name])
	}
	if m.Requests == nil {
		m.Requests = []*request{}
	}
	return m
}

// post is the body a page posts to answer a request.
type post struct {
	ID       string            `json:"id"`
	Action   *string           `json:"action"`
	Text     *string           `json:"text"`
	Continue *bool             `json:"continue"`
	Values   map[string]string `json:"values"`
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
	if o := r.Header.Get("Origin"); o != "" && !strings.EqualFold(o, "http://"+r.Host) {
		return fmt.Errorf("a post from %s is refused: only the run's own page may answer", o)
	}
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" && s != "none" {
		return fmt.Errorf("a %s post is refused: only the run's own page may answer", s)
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return errors.New("an answer is posted as application/json")
	}
	return nil
}

func (w *Web) serveAnswer(rw http.ResponseWriter, r *http.Request) {
	if err := w.sameSite(r); err != nil {
		respond(rw, http.StatusForbidden, reply{Error: err.Error()})
		return
	}
	var p post
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&p); err != nil {
		respond(rw, http.StatusBadRequest, reply{Error: "the answer is not a JSON object"})
		return
	}
	req, choices := w.peek(p.ID)
	if req == nil {
		respond(rw, http.StatusConflict, reply{Error: errNotWaiting.Error()})
		return
	}
	if req.Elsewhere {
		respond(rw, http.StatusConflict, reply{Error: errElsewhere.Error()})
		return
	}
	var a answer
	switch req.Kind {
	case kindInputs:
		if p.Values == nil {
			respond(rw, http.StatusBadRequest, reply{Error: `the inputs form posts {"id": "...", "values": {"name": "text"}}`})
			return
		}
		a = answer{Values: p.Values, result: make(chan []fieldErr, 1)}
	case kindQuestion:
		if p.Text == nil && p.Action == nil {
			respond(rw, http.StatusBadRequest, reply{Error: `a question is answered with {"id": "...", "text": "..."} or {"id": "...", "action": "<choice>"}`})
			return
		}
		if p.Text != nil {
			a.Text = *p.Text
		}
		if p.Action != nil {
			if !slices.Contains(choices, *p.Action) {
				respond(rw, http.StatusBadRequest, reply{Error: fmt.Sprintf("%q is not one of the question's choices (%s)", *p.Action, strings.Join(choices, ", "))})
				return
			}
			a.Action = *p.Action
		}
	default:
		if p.Continue == nil {
			respond(rw, http.StatusBadRequest, reply{Error: `a checkpoint is answered with {"id": "...", "continue": true or false}`})
			return
		}
		a = answer{Continue: *p.Continue}
	}
	if req.Kind != kindInputs {
		if w.take(p.ID) == nil {
			respond(rw, http.StatusConflict, reply{Error: errNotWaiting.Error()})
			return
		}
		req.answer <- a
		respond(rw, http.StatusOK, reply{OK: true})
		return
	}
	select {
	case req.answer <- a:
	case <-req.gone:
		respond(rw, http.StatusConflict, reply{Error: errNotWaiting.Error()})
		return
	case <-r.Context().Done():
		return
	}
	var bad []fieldErr
	select {
	case bad = <-a.result:
	case <-req.gone:
		select {
		case bad = <-a.result:
		default:
			respond(rw, http.StatusConflict, reply{Error: errNotWaiting.Error()})
			return
		}
	case <-r.Context().Done():
		return
	}
	if len(bad) > 0 {
		respond(rw, http.StatusUnprocessableEntity, reply{Errors: bad})
		return
	}
	respond(rw, http.StatusOK, reply{OK: true})
}

// serveControl does the action a page posts as {"action": "pause" |
// "resume" | "kill"}, refused as an answer is from anywhere but the page.
// It is a conflict once the run is over, while the page offers no control,
// or when the action does not apply, as resume to a run that goes.
func (w *Web) serveControl(rw http.ResponseWriter, r *http.Request) {
	if err := w.sameSite(r); err != nil {
		respond(rw, http.StatusForbidden, reply{Error: err.Error()})
		return
	}
	var p struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&p); err != nil {
		respond(rw, http.StatusBadRequest, reply{Error: `a control is posted as {"action": "pause", "resume" or "kill"}`})
		return
	}
	if !slices.Contains(rundir.Actions, p.Action) {
		respond(rw, http.StatusBadRequest, reply{Error: fmt.Sprintf("%q is not an action: use pause, resume or kill", p.Action)})
		return
	}
	do := w.controlFor()
	if do == nil {
		respond(rw, http.StatusConflict, reply{Error: "the run takes no control from this page: it is over, or no looprail process runs it"})
		return
	}
	if err := do(p.Action); err != nil {
		respond(rw, http.StatusConflict, reply{Error: err.Error()})
		return
	}
	respond(rw, http.StatusOK, reply{OK: true})
}

// peek is the open request id, nil when none is, with its choices as they
// are now: Revise may change them.
func (w *Web) peek(id string) (*request, []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range w.requests {
		if r.ID == id {
			return r, r.Choices
		}
	}
	return nil, nil
}

// operatorReply is what ask, reflect, note and turn answer with: the
// operator's answer, its reflection, a note and the issues it saw, or a
// turn's transcript, with the file of the run folder each was written to,
// or why it failed. Ask and reflect also answer with Turn, the record of
// the turn that answered, so a page whose events ended with the run can
// show it.
type operatorReply struct {
	Turn       *operator.TurnRecord `json:"turn,omitempty"`
	Answer     string               `json:"answer,omitempty"`
	Reflection string               `json:"reflection,omitempty"`
	Note       string               `json:"note,omitempty"`
	Issues     []string             `json:"issues,omitempty"`
	Transcript string               `json:"transcript,omitempty"`
	Path       string               `json:"path,omitempty"`
	Error      string               `json:"error,omitempty"`
}

// operatorCode is the status of a refusal or failure of the operator.
func operatorCode(err error) int {
	switch {
	case errors.Is(err, errNoOperator), errors.Is(err, errRunGoes), errors.Is(err, errReflecting), errors.Is(err, errNoReflect):
		return http.StatusConflict
	case errors.Is(err, errNoNoteFound):
		return http.StatusNotFound
	}
	return http.StatusBadGateway
}

// serveAsk puts the question a page posts as {"question": "..."} to the
// run's operator, refused as an answer is from anywhere but the page, and
// answers with the operator's answer.
func (w *Web) serveAsk(rw http.ResponseWriter, r *http.Request) {
	if err := w.sameSite(r); err != nil {
		respond(rw, http.StatusForbidden, operatorReply{Error: err.Error()})
		return
	}
	var p struct {
		Question string `json:"question"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&p); err != nil || strings.TrimSpace(p.Question) == "" {
		respond(rw, http.StatusBadRequest, operatorReply{Error: errNoQuestion.Error()})
		return
	}
	asked := time.Now().UTC()
	answer, path, err := w.ask(r.Context(), p.Question)
	turn := w.turnSince(asked, func(t operator.TurnRecord) bool { return t.Kind == operator.TurnAnswer && t.Ask == p.Question })
	if err != nil {
		respond(rw, operatorCode(err), operatorReply{Error: err.Error(), Turn: turn})
		return
	}
	respond(rw, http.StatusOK, operatorReply{Answer: answer, Path: path, Turn: turn})
}

// serveReflect has the operator of a run that ended reflect on it, refused
// as an answer is from anywhere but the page, and a conflict while the run
// goes.
func (w *Web) serveReflect(rw http.ResponseWriter, r *http.Request) {
	if err := w.sameSite(r); err != nil {
		respond(rw, http.StatusForbidden, operatorReply{Error: err.Error()})
		return
	}
	asked := time.Now().UTC()
	reflection, path, err := w.reflect(r.Context())
	turn := w.turnSince(asked, func(t operator.TurnRecord) bool { return t.Kind == operator.TurnReflection })
	if err != nil {
		respond(rw, operatorCode(err), operatorReply{Error: err.Error(), Turn: turn})
		return
	}
	respond(rw, http.StatusOK, operatorReply{Reflection: reflection, Path: path, Turn: turn})
}

// serveNote answers note?step=<name> with the operator's latest note on
// that step, whole, and the run's with no step.
func (w *Web) serveNote(rw http.ResponseWriter, r *http.Request) {
	note, issues, err := w.fullNote(r.URL.Query().Get("step"))
	if err != nil {
		respond(rw, operatorCode(err), operatorReply{Error: err.Error()})
		return
	}
	respond(rw, http.StatusOK, operatorReply{Note: note, Issues: issues})
}
