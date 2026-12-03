// Package systemonetest is a fake decision-model server for tests. It speaks
// one wire format, System One by default.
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

	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
)

// DefaultKey is the key a server accepts unless Options names another.
const DefaultKey = "test-key"

// DefaultPath is the path a server answers on unless Options names another.
const DefaultPath = "/v1/systemone"

const statusOverloaded = 529

// DefaultModels are the models a server serves unless Options names others:
// every model the presets were seen serving.
var DefaultModels = []string{
	"jev-latest", "jev-preview", "jev-1.14.0", "jev-1.13.0",
	"typesafe/jev", "typesafe/jev-1.14.0",
	"jev-1.14", "jev-1.13", "jev-1.13-free", "gpt-6-luna-decision", "gemini-decision-1",
	"typesafe/jev-1.14", "typesafe/jev-1.13", "~typesafe/jev-latest", "openai/gpt-6-luna-decisions", "google/gemini-decision-1",
	"gpt-6-luna",
}

// Options configures a server. Key defaults to DefaultKey, Models to
// DefaultModels, Format to System One and Path to DefaultPath. AuthHeader is
// the header the key comes in, as is; empty, it comes in Authorization as a
// bearer token.
type Options struct {
	Key        string
	Models     []string
	Format     systemone.Format
	Path       string
	AuthHeader string
}

// Reply is a scripted answer. An empty Body becomes a JSON error for Status,
// in the server's format.
type Reply struct {
	Status int
	Body   string
}

// Call is a call the server got. Authorization holds the header the key
// comes in.
type Call struct {
	Method        string
	Path          string
	Model         string
	Authorization string
	Body          []byte
}

// Server answers decision requests at URL, the full endpoint for a client.
type Server struct {
	URL string

	key        string
	models     []string
	format     systemone.Format
	path       string
	authHeader string
	server     *httptest.Server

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
		format:        opts.Format,
		path:          opts.Path,
		authHeader:    opts.AuthHeader,
		answers:       map[string]systemone.Answer{},
		usage:         systemone.Usage{InputTokens: 120, OutputTokens: 12},
		modelScripts:  map[string][]Reply{},
		modelFailures: map[string]Reply{},
	}
	if s.key == "" {
		s.key = DefaultKey
	}
	if s.models == nil {
		s.models = slices.Clone(DefaultModels)
	}
	if s.format == "" {
		s.format = systemone.FormatSystemOne
	}
	if s.path == "" {
		s.path = DefaultPath
	}
	s.server = httptest.NewServer(s)
	s.URL = s.server.URL + s.path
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

// Script queues replies for the next accepted calls.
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
		Authorization: r.Header.Get(s.keyHeader()),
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

func (s *Server) keyHeader() string {
	if s.authHeader == "" {
		return "Authorization"
	}
	return s.authHeader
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
	want := s.key
	if s.authHeader == "" {
		want = "Bearer " + s.key
	}
	if r.Header.Get(s.keyHeader()) != want {
		return s.badKey()
	}
	routed := r.Method == http.MethodPost && r.URL.Path == s.path
	if scripted, ok := s.nextScripted(routed, model); ok {
		if scripted.Body == "" {
			return s.failure(scripted.Status, statusText(scripted.Status))
		}
		return scripted
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](readErr); tooLarge {
		return s.failure(http.StatusRequestEntityTooLarge, "The body is over 32 MiB")
	}
	if !routed {
		return s.failure(http.StatusNotFound, "Not Found")
	}
	switch s.format {
	case systemone.FormatOpenAI:
		return s.decideOpenAI(data)
	case systemone.FormatGemini:
		return s.decideGemini(data)
	}
	return s.decideSystemOne(data)
}

func (s *Server) nextScripted(routed bool, model string) (Reply, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if routed {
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

func (s *Server) decideSystemOne(data []byte) Reply {
	var req systemone.Request
	if err := json.Unmarshal(data, &req); err != nil {
		return invalid("model_attributes_type", err.Error(), "body")
	}
	if req.State == nil {
		return invalid("missing", "Field required", "body", "state")
	}
	if broken, ok := brokenRule(req.Model, req.Questions); ok {
		return broken
	}
	if reply, ok := s.unknownModel(req.Model); ok {
		return reply
	}
	answers, usage := s.answer(req.Questions)
	return encoded(systemone.Response{Model: req.Model, Answers: answers, Usage: usage})
}

func (s *Server) decideGemini(data []byte) Reply {
	var req struct {
		Model     string                        `json:"model"`
		Input     any                           `json:"input"`
		Questions map[string]systemone.Question `json:"questions"`
	}
	if err := json.Unmarshal(data, &req); err != nil {
		return googleError(http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
	}
	switch req.Input.(type) {
	case string, []any:
	default:
		return googleError(http.StatusBadRequest, "INVALID_ARGUMENT", "input must be a string or a list of parts")
	}
	if broken, ok := brokenRule(req.Model, req.Questions); ok {
		return broken
	}
	if reply, ok := s.unknownModel(req.Model); ok {
		return reply
	}
	answers, usage := s.answer(req.Questions)
	wire := make(map[string]any, len(answers))
	for name, a := range answers {
		if a.Type == systemone.TypeNoul {
			wire[name] = map[string]any{"type": a.Type, "noul": a.Noul, "confidence": 0.8731}
			continue
		}
		wire[name] = a
	}
	return encoded(map[string]any{"model": req.Model, "answers": wire, "usage": usage})
}

type openAIQuestion struct {
	Type         string `json:"type"`
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Choices      []struct {
		Value       string `json:"value"`
		Description string `json:"description"`
	} `json:"choices"`
	Levels []json.RawMessage `json:"levels"`
}

func (s *Server) decideOpenAI(data []byte) Reply {
	var req struct {
		Model     string           `json:"model"`
		Input     any              `json:"input"`
		Questions []openAIQuestion `json:"questions"`
	}
	if err := json.Unmarshal(data, &req); err != nil {
		return openAIError(http.StatusBadRequest, "invalid_request_error", "", err.Error())
	}
	switch req.Input.(type) {
	case string, []any:
	default:
		return openAIError(http.StatusBadRequest, "invalid_request_error", "input", "input must be a string or a list of messages")
	}
	questions := map[string]systemone.Question{}
	for i, q := range req.Questions {
		param := fmt.Sprintf("questions[%d]", i)
		internal := systemone.Question{Type: q.Type, Instructions: q.Instructions}
		switch q.Type {
		case "predicate":
			internal.Type = systemone.TypeNoul
		case systemone.TypeChoice:
			if len(q.Choices) == 0 {
				return openAIError(http.StatusBadRequest, "invalid_request_error", param+".choices", "A choice needs choices")
			}
			internal.Choices = map[string]string{}
			for _, c := range q.Choices {
				internal.Choices[c.Value] = c.Description
			}
		case systemone.TypeScore:
			if n := len(q.Levels); n < 2 || n > systemone.MaxLevels {
				return openAIError(http.StatusBadRequest, "invalid_request_error", param+".levels", "A score needs 2 to 10 levels")
			}
			for _, raw := range q.Levels {
				var level struct {
					Label *string `json:"label"`
				}
				if json.Unmarshal(raw, &level) != nil || level.Label == nil {
					return openAIError(http.StatusBadRequest, "invalid_request_error", param+".levels", "A level must be an object with a label")
				}
				internal.Levels = append(internal.Levels, *level.Label)
			}
		default:
			return openAIError(http.StatusBadRequest, "invalid_request_error", param+".type", fmt.Sprintf("Unknown question type %q", q.Type))
		}
		questions[q.Name] = internal
	}
	if len(questions) == 0 {
		return openAIError(http.StatusBadRequest, "invalid_request_error", "questions", "questions must not be empty")
	}
	if !slices.Contains(s.models, req.Model) {
		return openAIError(http.StatusNotFound, "invalid_request_error", "model", fmt.Sprintf("The model `%s` does not exist", req.Model))
	}
	answers, usage := s.answer(questions)
	wire := make([]map[string]any, 0, len(answers))
	for _, name := range slices.Sorted(maps.Keys(answers)) {
		wire = append(wire, openAIAnswer(name, answers[name], questions[name]))
	}
	return encoded(map[string]any{"model": req.Model, "answers": wire, "usage": usage})
}

func openAIAnswer(name string, a systemone.Answer, q systemone.Question) map[string]any {
	switch a.Type {
	case systemone.TypeNoul:
		return map[string]any{"type": "predicate", "name": name, "probability": a.Noul}
	case systemone.TypeChoice:
		var probabilities []map[string]any
		for _, value := range slices.Sorted(maps.Keys(a.Probabilities)) {
			probabilities = append(probabilities, map[string]any{"value": value, "probability": a.Probabilities[value]})
		}
		return map[string]any{"type": a.Type, "name": name, "choice": a.Choice, "probabilities": probabilities, "confidence": a.Confidence}
	case systemone.TypeScore:
		var probabilities []map[string]any
		for i := range len(a.Probabilities) {
			level := map[string]any{"value": i, "probability": a.Probabilities[strconv.Itoa(i)]}
			if i < len(q.Levels) {
				level["label"] = q.Levels[i]
			}
			probabilities = append(probabilities, level)
		}
		return map[string]any{"type": a.Type, "name": name, "score": a.Score, "probabilities": probabilities, "confidence": a.Confidence}
	}
	return map[string]any{"type": a.Type, "name": name}
}

func (s *Server) answer(questions map[string]systemone.Question) (map[string]systemone.Answer, systemone.Usage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	answers := make(map[string]systemone.Answer, len(questions))
	for name, q := range questions {
		a, ok := s.answers[name]
		if !ok {
			a = defaultAnswer(q)
		}
		answers[name] = a
	}
	return answers, s.usage
}

func (s *Server) unknownModel(model string) (Reply, bool) {
	if slices.Contains(s.models, model) {
		return Reply{}, false
	}
	message := fmt.Sprintf("Model %q not found", model)
	if s.format == systemone.FormatGemini {
		return googleError(http.StatusNotFound, "NOT_FOUND", message), true
	}
	// TypeSafe answers an unknown model with a 400 that names it.
	reply := encoded(map[string]any{"detail": map[string]any{"error_type": "api_usage_error", "message": "Unknown model: " + model}})
	reply.Status = http.StatusBadRequest
	return reply, true
}

func (s *Server) badKey() Reply {
	switch s.format {
	case systemone.FormatOpenAI:
		return openAIError(http.StatusUnauthorized, "invalid_request_error", "", "Incorrect API key provided", "invalid_api_key")
	case systemone.FormatGemini:
		reply := encoded(map[string]any{"error": map[string]any{
			"code": 400, "message": "API key not valid. Please pass a valid API key.", "status": "INVALID_ARGUMENT",
			"details": []any{map[string]any{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": "API_KEY_INVALID"}},
		}})
		reply.Status = http.StatusBadRequest
		return reply
	}
	reply := encoded(map[string]any{"detail": map[string]any{"error_type": "authentication_error", "message": "Invalid API key"}})
	reply.Status = http.StatusUnauthorized
	return reply
}

func (s *Server) failure(status int, message string) Reply {
	if s.format == systemone.FormatSystemOne {
		reply := encoded(map[string]any{"detail": message})
		reply.Status = status
		return reply
	}
	reply := encoded(map[string]any{"error": map[string]any{"message": message}})
	reply.Status = status
	return reply
}

func brokenRule(model string, questions map[string]systemone.Question) (Reply, bool) {
	if model == "" {
		return invalid("missing", "Field required", "body", "model"), true
	}
	if len(questions) == 0 {
		return invalid("too_short", "Should have at least 1 item", "body", "questions"), true
	}
	for _, name := range slices.Sorted(maps.Keys(questions)) {
		q := questions[name]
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

func invalid(kind, message string, loc ...string) Reply {
	reply := encoded(map[string]any{"detail": []map[string]any{{"loc": loc, "msg": message, "type": kind}}})
	reply.Status = http.StatusUnprocessableEntity
	return reply
}

func openAIError(status int, kind, param, message string, code ...string) Reply {
	body := map[string]any{"message": message, "type": kind, "param": nil, "code": nil}
	if param != "" {
		body["param"] = param
	}
	if len(code) > 0 {
		body["code"] = code[0]
	} else if status == http.StatusNotFound {
		body["code"] = "model_not_found"
	}
	reply := encoded(map[string]any{"error": body})
	reply.Status = status
	return reply
}

func googleError(status int, state, message string) Reply {
	reply := encoded(map[string]any{"error": map[string]any{"code": status, "message": message, "status": state}})
	reply.Status = status
	return reply
}

func encoded(value any) Reply {
	data, err := json.Marshal(value)
	if err != nil {
		return Reply{Status: http.StatusInternalServerError, Body: `{"detail":"the fake could not encode its answer"}`}
	}
	return Reply{Status: http.StatusOK, Body: string(data)}
}
