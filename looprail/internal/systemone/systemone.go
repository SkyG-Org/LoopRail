// Package systemone is the client for decision models, such as Jev, GPT 6
// Luna and Gemini Decision 1, which several providers serve over three wire
// formats. Request and Response are shaped as the System One format of its
// name, and Decide translates them to and from the provider's format. It
// knows nothing of looprail files. It holds the providers' presets.
//
// Its tests' helpers, with the fake server, are in systemonetest.
package systemone

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"time"
)

// The question types of the System One format.
const (
	TypeNoul   = "noul"
	TypeChoice = "choice"
	TypeScore  = "score"
)

// The limits on one question of TypeSafe's API, and on a request body.
const (
	MaxChoices     = 255
	MaxLevels      = 10
	MaxRequestBody = 32 << 20
)

const (
	maxResponse  = 16 << 20
	maxMessage   = 300
	maxRetries   = 3
	firstBackoff = 500 * time.Millisecond
	hiddenKey    = "[hidden]"
)

// Request asks every question about State, a string, or an object or array
// of decoded JSON.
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

type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// Answer is one answer; Type says which fields it fills. Noul is the
// probability of yes. Score can fall between two levels. Legend and a score's
// Probabilities are keyed by level, "0" first; a choice's Probabilities by
// its names. Legend is nil when the format has none, and Probabilities when
// a Gemini answer gives none.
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
	if wire.Confidence != nil && wire.Type != TypeNoul {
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
		return missingField(wire.Type, missing)
	}
	return nil
}

// Client calls one provider at Endpoint, in Format, System One when empty.
// The key goes in AuthHeader as is, or as a bearer token in Authorization
// when AuthHeader is empty; an empty Key sends no key at all. HTTP defaults
// to a plain client, and Wait, which spaces the retries, to a timer that ctx
// ends.
type Client struct {
	Endpoint   string
	Format     Format
	AuthHeader string
	Key        string
	HTTP       *http.Client
	Wait       func(context.Context, time.Duration) error
}

// Decide asks the questions of req. It retries an overloaded provider with
// exponential backoff, and every question it asked has an answer of its type
// in what it returns.
func (c *Client) Decide(ctx context.Context, req Request) (*Response, error) {
	body, err := encodeRequest(c.Format, req)
	if err != nil {
		return nil, fmt.Errorf("encoding the request: %w", err)
	}
	wait := c.Wait
	if wait == nil {
		wait = sleep
	}
	for attempt := 0; ; attempt++ {
		data, err := c.call(ctx, body)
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

func (c *Client) decodeResponse(req Request, data []byte) (*Response, error) {
	wire, err := decodeWire(c.Format, data)
	if err != nil {
		return nil, c.badAnswer("the answer is not valid: " + err.Error())
	}
	// A refusal of any question refuses the request, even when it leaves
	// other questions with no answer.
	for _, name := range slices.Sorted(maps.Keys(wire.answers)) {
		if text, ok := refusal(wire.answers[name]); ok {
			return nil, &Error{Kind: KindRefused, Status: http.StatusOK, Message: c.clean(fmt.Sprintf("question %q: %s", name, text))}
		}
	}
	res := &Response{Model: wire.model, Usage: wire.usage, Answers: make(map[string]Answer, len(req.Questions))}
	for name, q := range req.Questions {
		raw, ok := wire.answers[name]
		if !ok {
			return nil, c.badAnswer(fmt.Sprintf("question %q has no answer", name))
		}
		a, err := decodeAnswer(c.Format, raw)
		if err != nil {
			return nil, c.badAnswer(fmt.Sprintf("the answer to %q is not valid: %v", name, err))
		}
		if a.Type != q.Type {
			return nil, c.badAnswer(fmt.Sprintf("question %q is a %s, answered with a %s", name, q.Type, a.Type))
		}
		res.Answers[name] = a
	}
	return res, nil
}

func (c *Client) call(ctx context.Context, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", c.hideError(err))
	}
	switch {
	case c.Key == "":
	case c.AuthHeader == "":
		req.Header.Set("Authorization", "Bearer "+c.Key)
	default:
		req.Header.Set(c.AuthHeader, c.Key)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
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
		return nil, &Error{Kind: statusKind(resp.StatusCode, data), Status: resp.StatusCode, Message: c.clean(providerMessage(data))}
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
