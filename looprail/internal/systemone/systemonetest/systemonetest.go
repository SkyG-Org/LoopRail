// Package systemonetest is a fake System One server for tests.
package systemonetest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/systemone"
)

// DefaultKey is the key a server accepts unless Options names another.
const DefaultKey = "test-key"

const statusOverloaded = 529

// Options configures a server. Key defaults to DefaultKey, and Models to the
// models TypeSafe serves.
type Options struct {
	Key    string
	Models []string
}

// Reply is a scripted answer. An empty Body becomes a JSON error for Status.
type Reply struct {
	Status int
	Body   string
}

// Call is one request the server received.
type Call struct {
	Method        string
	Path          string
	Model         string
	Authorization string
	Body          []byte
}

// Server speaks the System One API under URL, the base URL for a client.
type Server struct {
	URL string

	key    string
	models []string
	server *httptest.Server

	mu            sync.Mutex
	answers       map[string]systemone.Answer
	usage         systemone.Usage
	script        []Reply
	modelScripts  map[string][]Reply
	modelFailures map[string]Reply
	calls         []Call
	inFlight      int
	maxInFlight   int
	gate          chan struct{}
}

// New starts a server that stops when the test ends.
func New(t testing.TB, opts Options) *Server {
	t.Helper()
	s := &Server{
		key:           opts.Key,
		models:        slices.Clone(opts.Models),
		answers:       map[string]systemone.Answer{},
		usage:         systemone.Usage{InputTokens: 120, OutputTokens: 12},
		modelScripts:  map[string][]Reply{},
		modelFailures: map[string]Reply{},
	}
	if s.key == "" {
		s.key = DefaultKey
	}
	if s.models == nil {
		s.models = []string{"jev-latest", "jev-1.14.0", "jev-1.13.0"}
	}
	s.server = httptest.NewServer(s)
	s.URL = s.server.URL + "/v1"
	t.Cleanup(func() {
		s.Release()
		s.server.Close()
	})
	return s
}

// SetAnswer makes the server give a for the question called name, whatever
// was asked, so a test can also send an answer that does not fit.
func (s *Server) SetAnswer(name string, a systemone.Answer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[name] = a
}

// SetUsage sets the usage of every answer.
func (s *Server) SetUsage(u systemone.Usage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usage = u
}

// Script queues replies for the next accepted calls, to either endpoint.
func (s *Server) Script(replies ...Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.script = append(s.script, replies...)
}

// ScriptModel queues replies for the next accepted calls naming model. They
// come before those of Script.
func (s *Server) ScriptModel(model string, replies ...Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.modelScripts[model] = append(s.modelScripts[model], replies...)
}

// FailModel gives reply to every accepted call naming model, once its
// ScriptModel queue is empty.
func (s *Server) FailModel(model string, reply Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.modelFailures[model] = reply
}

// Calls returns every request so far, oldest first.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

// InFlight returns how many calls the server is handling. A call has left it
// by the time its client reads the answer.
func (s *Server) InFlight() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inFlight
}

// MaxInFlight returns the most calls handled at once.
func (s *Server) MaxInFlight() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maxInFlight
}

// Hold keeps every call that arrives from now on in flight until Release.
func (s *Server) Hold() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gate == nil {
		s.gate = make(chan struct{})
	}
}

// Release lets the held calls go on and ends Hold.
func (s *Server) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gate != nil {
		close(s.gate)
		s.gate = nil
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, systemone.MaxRequestBody))
	var named struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(data, &named)
	gate := s.enter(Call{
		Method:        r.Method,
		Path:          r.URL.Path,
		Model:         named.Model,
		Authorization: r.Header.Get("Authorization"),
		Body:          data,
	})
	if gate != nil {
		select {
		case <-gate:
		case <-r.Context().Done():
		}
	}
	reply := s.reply(r, data, readErr, named.Model)
	s.leave()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(reply.Status)
	_, _ = io.WriteString(w, reply.Body)
}

func (s *Server) enter(call Call) chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
	s.inFlight++
	s.maxInFlight = max(s.maxInFlight, s.inFlight)
	return s.gate
}

func (s *Server) leave() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inFlight--
}

func (s *Server) reply(r *http.Request, data []byte, readErr error, model string) Reply {
	if r.Header.Get("Authorization") != "Bearer "+s.key {
		return failure(http.StatusUnauthorized, "Invalid API key")
	}
	route := r.Method + " " + r.URL.Path
	if scripted, ok := s.nextScripted(route, model); ok {
		if scripted.Body == "" {
			return failure(scripted.Status, statusText(scripted.Status))
		}
		return scripted
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](readErr); tooLarge {
		return failure(http.StatusRequestEntityTooLarge, "The body is over 32 MiB")
	}
	switch route {
	case "GET /v1/models":
		return s.listModels()
	case "POST /v1/systemone":
		return s.decide(data)
	}
	return failure(http.StatusNotFound, "Not Found")
}

func (s *Server) nextScripted(route, model string) (Reply, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if route == "POST /v1/systemone" {
		if queue := s.modelScripts[model]; len(queue) > 0 {
			s.modelScripts[model] = queue[1:]
			return queue[0], true
		}
		if reply, ok := s.modelFailures[model]; ok {
			return reply, true
		}
	}
	if len(s.script) > 0 {
		reply := s.script[0]
		s.script = s.script[1:]
		return reply, true
	}
	return Reply{}, false
}

func (s *Server) listModels() Reply {
	type model struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ReleaseDate string `json:"release_date"`
	}
	list := make([]model, len(s.models))
	for i, name := range s.models {
		list[i] = model{Name: name, Description: "General-purpose system one model.", ReleaseDate: "2026-09-15"}
	}
	return encoded(map[string]any{"models": list})
}

func (s *Server) decide(data []byte) Reply {
	var req systemone.Request
	if err := json.Unmarshal(data, &req); err != nil {
		return invalid("model_attributes_type", err.Error(), "body")
	}
	if broken, ok := brokenRule(req); ok {
		return broken
	}
	if !slices.Contains(s.models, req.Model) {
		// The API does not document its answer for an unknown model; a 404 is
		// assumed. ScriptModel can give a test the other shapes.
		return failure(http.StatusNotFound, fmt.Sprintf("Model %q not found", req.Model))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	answers := make(map[string]systemone.Answer, len(req.Questions))
	for name, q := range req.Questions {
		a, ok := s.answers[name]
		if !ok {
			a = defaultAnswer(q)
		}
		answers[name] = a
	}
	return encoded(systemone.Response{Model: req.Model, Answers: answers, Usage: s.usage})
}

func brokenRule(req systemone.Request) (Reply, bool) {
	if req.Model == "" {
		return invalid("missing", "Field required", "body", "model"), true
	}
	if req.State == nil {
		return invalid("missing", "Field required", "body", "state"), true
	}
	if len(req.Questions) == 0 {
		return invalid("too_short", "Should have at least 1 item", "body", "questions"), true
	}
	for _, name := range slices.Sorted(maps.Keys(req.Questions)) {
		q := req.Questions[name]
		switch q.Type {
		case systemone.TypeNoul:
		case systemone.TypeChoice:
			if n := len(q.Choices); n < 1 || n > systemone.MaxChoices {
				return invalid("value_error", "A choice needs 1 to 255 criteria", "body", "questions", name, "criteria"), true
			}
		case systemone.TypeScore:
			if n := len(q.Levels); n < 1 || n > systemone.MaxLevels {
				return invalid("value_error", "A score needs 1 to 10 criteria", "body", "questions", name, "criteria"), true
			}
		default:
			return invalid("union_tag_invalid", "Unknown question type", "body", "questions", name, "type"), true
		}
	}
	return Reply{}, false
}

func defaultAnswer(q systemone.Question) systemone.Answer {
	switch q.Type {
	case systemone.TypeChoice:
		names := slices.Sorted(maps.Keys(q.Choices))
		return systemone.Answer{
			Type:          q.Type,
			Choice:        names[0],
			Confidence:    0.9,
			Probabilities: spread(names, names[0]),
		}
	case systemone.TypeScore:
		level := (len(q.Levels) - 1) / 2
		names := make([]string, len(q.Levels))
		legend := make(map[string]any, len(q.Levels))
		for i, text := range q.Levels {
			names[i] = strconv.Itoa(i)
			legend[names[i]] = text
		}
		return systemone.Answer{
			Type:          q.Type,
			Score:         float64(level),
			Confidence:    0.9,
			Legend:        legend,
			Probabilities: spread(names, names[level]),
		}
	}
	return systemone.Answer{Type: systemone.TypeNoul, Noul: 0.9}
}

func spread(names []string, chosen string) map[string]float64 {
	probabilities := make(map[string]float64, len(names))
	for _, name := range names {
		probabilities[name] = 0.1 / float64(max(len(names)-1, 1))
	}
	probabilities[chosen] = 0.9
	if len(names) == 1 {
		probabilities[chosen] = 1
	}
	return probabilities
}

func statusText(status int) string {
	if status == statusOverloaded {
		return "Overloaded"
	}
	return http.StatusText(status)
}

func failure(status int, detail string) Reply {
	reply := encoded(map[string]any{"detail": detail})
	reply.Status = status
	return reply
}

func invalid(kind, message string, loc ...string) Reply {
	reply := encoded(map[string]any{"detail": []map[string]any{{"loc": loc, "msg": message, "type": kind}}})
	reply.Status = http.StatusUnprocessableEntity
	return reply
}

func encoded(value any) Reply {
	data, err := json.Marshal(value)
	if err != nil {
		return Reply{Status: http.StatusInternalServerError, Body: `{"detail":"the fake could not encode its answer"}`}
	}
	return Reply{Status: http.StatusOK, Body: string(data)}
}
