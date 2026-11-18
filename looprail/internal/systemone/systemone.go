// Package systemone is the client for the System One API, which TypeSafe
// serves its Jev decision models on. It knows nothing of looprail files.
package systemone

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The question types of the wire format.
const (
	TypeNoul   = "noul"
	TypeChoice = "choice"
	TypeScore  = "score"
)

// The API's limits on one question and on a request body.
const (
	MaxChoices     = 255
	MaxLevels      = 10
	MaxRequestBody = 32 << 20
)

const (
	maxResponse      = 16 << 20
	maxMessage       = 300
	maxRetries       = 3
	firstBackoff     = 500 * time.Millisecond
	statusOverloaded = 529
	hiddenKey        = "[hidden]"
)

// Backend is where a provider serves System One.
type Backend struct {
	BaseURL      string
	AuthEnv      string
	DefaultModel string
}

var backends = map[string]Backend{
	"jev": {BaseURL: "https://api.typesafe.ai/v1", AuthEnv: "TYPESAFE_API_KEY", DefaultModel: "jev-latest"},
}

// Lookup returns the backend of a provider.
func Lookup(provider string) (Backend, bool) {
	b, ok := backends[provider]
	return b, ok
}

// Request asks every question about State, a string, object or array.
type Request struct {
	Model     string              `json:"model"`
	State     any                 `json:"state"`
	Questions map[string]Question `json:"questions"`
}

// Question is one named question. Choices maps a choice question's names to
// their descriptions; Levels lists a score question's levels, lowest first.
type Question struct {
	Type         string
	Instructions string
	Choices      map[string]string
	Levels       []string
}

type wireQuestion struct {
	Type         string          `json:"type"`
	Instructions string          `json:"instructions,omitempty"`
	Criteria     json.RawMessage `json:"criteria,omitempty"`
}

func (q Question) MarshalJSON() ([]byte, error) {
	wire := wireQuestion{Type: q.Type, Instructions: q.Instructions}
	var err error
	switch {
	case q.Type == TypeChoice && len(q.Choices) > 0:
		wire.Criteria, err = json.Marshal(q.Choices)
	case q.Type == TypeScore && len(q.Levels) > 0:
		wire.Criteria, err = json.Marshal(q.Levels)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(wire)
}

func (q *Question) UnmarshalJSON(data []byte) error {
	var wire wireQuestion
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*q = Question{Type: wire.Type, Instructions: wire.Instructions}
	if len(wire.Criteria) == 0 {
		return nil
	}
	switch wire.Type {
	case TypeChoice:
		return json.Unmarshal(wire.Criteria, &q.Choices)
	case TypeScore:
		return json.Unmarshal(wire.Criteria, &q.Levels)
	}
	return nil
}

// Response holds an answer per question name. Model is the model that
// answered, which can differ from an alias the request named.
type Response struct {
	Model   string            `json:"model"`
	Answers map[string]Answer `json:"answers"`
	Usage   Usage             `json:"usage"`
}

// Usage is the tokens a request spent.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// Answer is one answer; Type says which fields it fills. Noul is the
// probability of yes. Score can fall between two levels. Legend and a score's
// Probabilities are keyed by level, "0" first.
type Answer struct {
	Type          string
	Noul          float64
	Choice        string
	Score         float64
	Confidence    float64
	Legend        map[string]any
	Probabilities map[string]float64
}

type wireNoul struct {
	Type string  `json:"type"`
	Noul float64 `json:"noul"`
}

type wireChoice struct {
	Type          string             `json:"type"`
	Choice        string             `json:"choice"`
	Confidence    float64            `json:"confidence"`
	Probabilities map[string]float64 `json:"probabilities"`
}

type wireScore struct {
	Type          string             `json:"type"`
	Score         float64            `json:"score"`
	Confidence    float64            `json:"confidence"`
	Legend        map[string]any     `json:"legend"`
	Probabilities map[string]float64 `json:"probabilities"`
}

func (a Answer) MarshalJSON() ([]byte, error) {
	switch a.Type {
	case TypeNoul:
		return json.Marshal(wireNoul{Type: a.Type, Noul: a.Noul})
	case TypeChoice:
		return json.Marshal(wireChoice{Type: a.Type, Choice: a.Choice, Confidence: a.Confidence, Probabilities: a.Probabilities})
	case TypeScore:
		return json.Marshal(wireScore{Type: a.Type, Score: a.Score, Confidence: a.Confidence, Legend: a.Legend, Probabilities: a.Probabilities})
	}
	return json.Marshal(struct {
		Type string `json:"type"`
	}{a.Type})
}

// UnmarshalJSON refuses an answer missing a required field, which would
// otherwise read as a probability or a score of zero.
func (a *Answer) UnmarshalJSON(data []byte) error {
	var wire struct {
		Type          string             `json:"type"`
		Noul          *float64           `json:"noul"`
		Choice        *string            `json:"choice"`
		Score         *float64           `json:"score"`
		Confidence    *float64           `json:"confidence"`
		Legend        map[string]any     `json:"legend"`
		Probabilities map[string]float64 `json:"probabilities"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*a = Answer{Type: wire.Type, Legend: wire.Legend, Probabilities: wire.Probabilities}
	if wire.Confidence != nil {
		a.Confidence = *wire.Confidence
	}
	missing := ""
	switch wire.Type {
	case TypeNoul:
		if wire.Noul == nil {
			missing = "noul"
		} else {
			a.Noul = *wire.Noul
		}
	case TypeChoice:
		switch {
		case wire.Choice == nil:
			missing = "choice"
		case wire.Confidence == nil:
			missing = "confidence"
		case wire.Probabilities == nil:
			missing = "probabilities"
		default:
			a.Choice = *wire.Choice
		}
	case TypeScore:
		switch {
		case wire.Score == nil:
			missing = "score"
		case wire.Confidence == nil:
			missing = "confidence"
		case wire.Probabilities == nil:
			missing = "probabilities"
		default:
			a.Score = *wire.Score
		}
	}
	if missing != "" {
		return fmt.Errorf("a %s answer has no %s", wire.Type, missing)
	}
	return nil
}

// Kind says what went wrong with a call.
type Kind string

const (
	KindKeyRejected     Kind = "the API key was rejected"
	KindUnknownModel    Kind = "the model is unknown"
	KindOverloaded      Kind = "the provider is overloaded"
	KindRequestRejected Kind = "the request was rejected"
	KindNetwork         Kind = "the provider could not be reached"
	KindUnexpected      Kind = "the provider answered unexpectedly"
)

// Error is a failed call. Status is 0 when no response came. A cancelled
// context is not an Error: it comes back wrapped as itself.
type Error struct {
	Kind    Kind
	Status  int
	Message string
	Err     error
}

func (e *Error) Error() string {
	text := "System One: " + string(e.Kind)
	if e.Status != 0 {
		text += fmt.Sprintf(" (status %d)", e.Status)
	}
	if e.Message != "" {
		text += ": " + e.Message
	}
	if e.Err != nil {
		text += ": " + e.Err.Error()
	}
	return text
}

func (e *Error) Unwrap() error { return e.Err }

// Client calls one System One server. HTTP defaults to a plain client, and
// Wait, which spaces the retries, to a timer that ctx ends.
type Client struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
	Wait    func(context.Context, time.Duration) error
}

// Decide asks the questions of req. It retries an overloaded provider with
// exponential backoff, and every question it asked has an answer of its type
// in what it returns.
func (c *Client) Decide(ctx context.Context, req Request) (*Response, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encoding the request: %w", err)
	}
	wait := c.Wait
	if wait == nil {
		wait = sleep
	}
	for attempt := 0; ; attempt++ {
		data, err := c.call(ctx, http.MethodPost, "/systemone", body, decideKind)
		if err == nil {
			return c.decodeResponse(req, data)
		}
		failure, ok := errors.AsType[*Error](err)
		if !ok || failure.Kind != KindOverloaded || attempt == maxRetries {
			return nil, err
		}
		if err := wait(ctx, firstBackoff<<attempt); err != nil {
			return nil, fmt.Errorf("waiting to retry: %w", err)
		}
	}
}

// Models lists the names of the models the key can use.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	data, err := c.call(ctx, http.MethodGet, "/models", nil, statusKind)
	if err != nil {
		return nil, err
	}
	var list struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, c.badAnswer("the model list is not valid: " + err.Error())
	}
	if list.Models == nil {
		return nil, c.badAnswer("the model list has no models field")
	}
	names := make([]string, len(list.Models))
	for i, m := range list.Models {
		names[i] = m.Name
	}
	return names, nil
}

func (c *Client) decodeResponse(req Request, data []byte) (*Response, error) {
	var res Response
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, c.badAnswer("the answer is not valid: " + err.Error())
	}
	for name, q := range req.Questions {
		a, ok := res.Answers[name]
		if !ok {
			return nil, c.badAnswer(fmt.Sprintf("question %q has no answer", name))
		}
		if a.Type != q.Type {
			return nil, c.badAnswer(fmt.Sprintf("question %q is a %s, answered with a %s", name, q.Type, a.Type))
		}
	}
	return &res, nil
}

func (c *Client) call(ctx context.Context, method, path string, body []byte, kindOf func(int, []byte) Kind) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", c.hideError(err))
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, c.transportError(ctx, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, c.transportError(ctx, fmt.Errorf("reading the response: %w", err))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Kind: kindOf(resp.StatusCode, data), Status: resp.StatusCode, Message: c.clean(providerMessage(data))}
	}
	if len(data) > maxResponse {
		return nil, c.badAnswer(fmt.Sprintf("the response is larger than %d bytes", maxResponse))
	}
	return data, nil
}

func (c *Client) client() *http.Client {
	var hc http.Client
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	hc.CheckRedirect = noRedirects
	return &hc
}

func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (c *Client) transportError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("the call was stopped: %w", ctxErr)
	}
	return &Error{Kind: KindNetwork, Err: c.hideError(err)}
}

func (c *Client) badAnswer(message string) error {
	return &Error{Kind: KindUnexpected, Status: http.StatusOK, Message: c.clean(message)}
}

// clean hides the key before clipping, so a clip cannot leave part of it.
func (c *Client) clean(text string) string {
	text = c.hide(text)
	if len(text) > maxMessage {
		text = text[:maxMessage] + "…"
	}
	return strings.ToValidUTF8(text, "")
}

func (c *Client) hide(text string) string {
	if c.Key == "" {
		return text
	}
	return strings.ReplaceAll(text, c.Key, hiddenKey)
}

func (c *Client) hideError(err error) error {
	if text := err.Error(); c.hide(text) != text {
		return errors.New(c.hide(text))
	}
	return err
}

func statusKind(status int, _ []byte) Kind {
	switch status {
	case http.StatusUnauthorized:
		return KindKeyRejected
	case http.StatusTooManyRequests, statusOverloaded:
		return KindOverloaded
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return KindRequestRejected
	}
	return KindUnexpected
}

func decideKind(status int, body []byte) Kind {
	switch status {
	case http.StatusNotFound:
		return KindUnknownModel
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		if namesModel(body) {
			return KindUnknownModel
		}
	}
	return statusKind(status, body)
}

var modelComplaint = regexp.MustCompile(`(?is)\b(unknown|invalid|unsupported|unrecognized|no such)\s+model\b` +
	`|\bmodel\b.*\b(not found|unknown|does not exist|doesn't exist|not available|unavailable|not supported|unsupported|invalid)\b`)

// namesModel reports a 400 or 422 about the value of the model field. The API
// does not document how it reports an unknown model, so this reads the shapes
// its errors have. It must not catch max_tokens_exceeded, whose text speaks of
// the model's context length, or a question that happens to be named model.
func namesModel(body []byte) bool {
	if bytes.Contains(body, []byte("max_tokens_exceeded")) {
		return false
	}
	var parsed struct {
		Detail any `json:"detail"`
	}
	if json.Unmarshal(body, &parsed) != nil {
		return false
	}
	switch detail := parsed.Detail.(type) {
	case string:
		return complainsOfModel(detail)
	case []any:
		return slices.ContainsFunc(detail, isModelFieldError)
	case map[string]any:
		if isModelFieldError(detail) || detail["param"] == "model" || detail["field"] == "model" {
			return true
		}
		for _, name := range []string{"code", "type", "error", "message", "msg"} {
			if text, ok := detail[name].(string); ok && complainsOfModel(text) {
				return true
			}
		}
	}
	return false
}

func complainsOfModel(text string) bool {
	return modelComplaint.MatchString(strings.ReplaceAll(text, "_", " "))
}

// isModelFieldError matches a validation entry for the model field itself. A
// model left out is a broken request, not an unknown model.
func isModelFieldError(entry any) bool {
	fields, ok := entry.(map[string]any)
	if !ok {
		return false
	}
	loc, _ := fields["loc"].([]any)
	return len(loc) == 2 && loc[0] == "body" && loc[1] == "model" && fields["type"] != "missing"
}

func providerMessage(body []byte) string {
	var parsed struct {
		Detail  any `json:"detail"`
		Message any `json:"message"`
		Error   any `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		for _, value := range []any{parsed.Detail, parsed.Message, parsed.Error} {
			if text := detailText(value); text != "" {
				return text
			}
		}
	}
	return strings.TrimSpace(string(body))
}

func detailText(value any) string {
	switch detail := value.(type) {
	case nil:
		return ""
	case string:
		return detail
	case []any:
		parts := make([]string, len(detail))
		for i, entry := range detail {
			parts[i] = detailText(entry)
		}
		return strings.Join(parts, "; ")
	case map[string]any:
		if text, ok := detail["msg"].(string); ok {
			if loc, ok := detail["loc"].([]any); ok && len(loc) > 0 {
				return locText(loc) + ": " + text
			}
			return text
		}
		if text, ok := detail["message"].(string); ok {
			return text
		}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(data)
}

func locText(loc []any) string {
	parts := make([]string, len(loc))
	for i, part := range loc {
		parts[i] = fmt.Sprint(part)
	}
	return strings.Join(parts, ".")
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
