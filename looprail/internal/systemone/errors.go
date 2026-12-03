package systemone

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

type Kind string

const (
	KindKeyRejected     Kind = "the API key was rejected"
	KindUnknownModel    Kind = "the model is unknown"
	KindOverloaded      Kind = "the provider is overloaded"
	KindRequestRejected Kind = "the request was rejected"
	KindRefused         Kind = "the model refused to answer"
	KindNetwork         Kind = "the provider could not be reached"
	KindUnexpected      Kind = "the provider answered unexpectedly"
)

const statusOverloaded = 529

// Error is a failed call. Status is 0 when no response came. A cancelled
// context is not an Error: it comes back wrapped as itself.
type Error struct {
	Kind    Kind
	Status  int
	Message string
	Err     error
}

func (e *Error) Error() string {
	text := string(e.Kind)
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

// Failover tells whether the provider is the problem, so that another
// provider may answer the same request. A rejected request or a refusal
// would fail there too.
func (e *Error) Failover() bool {
	return e.Kind != KindRequestRejected && e.Kind != KindRefused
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

func statusKind(status int, body []byte) Kind {
	if authError(body) {
		return KindKeyRejected
	}
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return KindKeyRejected
	case status == http.StatusNotFound:
		return KindUnknownModel
	case status == http.StatusTooManyRequests, status == statusOverloaded, status >= 500:
		return KindOverloaded
	case status == http.StatusBadRequest, status == http.StatusUnprocessableEntity:
		if namesModel(body) {
			return KindUnknownModel
		}
		return KindRequestRejected
	case status == http.StatusRequestEntityTooLarge, status == http.StatusUnsupportedMediaType:
		return KindRequestRejected
	}
	return KindUnexpected
}

// envelope holds the fields every provider's error body is read from:
// TypeSafe's detail, the error object most others send, and a bare message.
type envelope struct {
	Detail  any `json:"detail"`
	Error   any `json:"error"`
	Message any `json:"message"`
}

func parseEnvelope(body []byte) (envelope, bool) {
	var e envelope
	return e, json.Unmarshal(body, &e) == nil
}

var authTypes = []string{"authentication_error", "autherror", "invalid_api_key", "api_key_invalid"}

// authError reports a body that says the key is wrong or missing, whatever
// the status it came with: Google answers a bad key with a 400.
func authError(body []byte) bool {
	e, ok := parseEnvelope(body)
	if !ok {
		return false
	}
	for _, value := range []any{e.Detail, e.Error} {
		fields, ok := value.(map[string]any)
		if !ok {
			continue
		}
		for _, name := range []string{"error_type", "type", "code", "status"} {
			if text, ok := fields[name].(string); ok && slices.Contains(authTypes, strings.ToLower(text)) {
				return true
			}
		}
	}
	return bytes.Contains(body, []byte("API_KEY_INVALID"))
}

var modelComplaint = regexp.MustCompile(`(?is)\b(unknown|invalid|unsupported|unrecognized|no such)\s+model\b` +
	`|\bmodel\b.*\b(not found|unknown|does not exist|doesn't exist|not available|unavailable|not supported|unsupported|invalid)\b`)

// modelCodes are the codes of an error about the model that does not name
// it as unknown: Command Code's cmd_zdr_no_providers says no provider it
// routes to serves the model.
var modelCodes = []string{"cmd_zdr_no_providers"}

// namesModel reports a 400 or 422 about the value of the model field. The
// providers do not all document how they report an unknown model, so this
// reads the shapes their errors have, such as opencode's server_error whose
// message says the model is unavailable. It must not catch
// max_tokens_exceeded, whose text speaks of the model's context length, or a
// question that happens to be named model.
func namesModel(body []byte) bool {
	if bytes.Contains(body, []byte("max_tokens_exceeded")) {
		return false
	}
	e, ok := parseEnvelope(body)
	if !ok {
		return false
	}
	if detail, ok := e.Detail.([]any); ok {
		return slices.ContainsFunc(detail, isModelFieldError)
	}
	for _, value := range []any{e.Detail, e.Error, e.Message} {
		switch v := value.(type) {
		case string:
			if complainsOfModel(v) {
				return true
			}
		case map[string]any:
			if objectNamesModel(v) {
				return true
			}
		}
	}
	return false
}

func objectNamesModel(fields map[string]any) bool {
	if isModelFieldError(fields) || fields["param"] == "model" || fields["field"] == "model" {
		return true
	}
	if code, ok := fields["code"].(string); ok && slices.Contains(modelCodes, code) {
		return true
	}
	for _, name := range []string{"code", "type", "error", "message", "msg"} {
		if text, ok := fields[name].(string); ok && complainsOfModel(text) {
			return true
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
	if e, ok := parseEnvelope(body); ok {
		for _, value := range []any{e.Detail, e.Message, e.Error} {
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
		if text, ok := detail["message"].(string); ok && text != "" {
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
