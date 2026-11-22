// Package httpagent runs an agent session against an OpenAI-compatible chat
// completions API: ollama, OpenAI, OpenRouter, Command Code Studio or any
// openai-compatible server. The conversation lives in the process.
package httpagent

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
)

// backend is where a provider is reached by default: its base URL, and the
// variable holding its API key, empty for none.
type backend struct {
	BaseURL string
	AuthEnv string
}

var backends = map[string]backend{
	"ollama":            {BaseURL: "http://127.0.0.1:11434/v1"},
	"openai":            {BaseURL: "https://api.openai.com/v1", AuthEnv: "OPENAI_API_KEY"},
	"openrouter":        {BaseURL: "https://openrouter.ai/api/v1", AuthEnv: "OPENROUTER_API_KEY"},
	"commandcode":       {BaseURL: "https://api.commandcode.ai/provider/v1", AuthEnv: "COMMAND_CODE_API_KEY"},
	"openai-compatible": {},
}

// Serves reports that a session can start on provider.
func Serves(provider string) bool {
	_, ok := backends[provider]
	return ok
}

// Spec is what a session starts with. Endpoint and AuthEnv replace the
// provider's own; Getenv looks up the API key.
type Spec struct {
	Provider string
	Model    string
	Endpoint string
	AuthEnv  string
	Getenv   func(string) (string, bool)
	// transport, for tests only, carries the requests in place of the
	// network.
	transport http.RoundTripper
}

// Usage is the tokens one turn spent.
type Usage struct {
	InputTokens  int
	OutputTokens int
	CachedRead   int
}

// Turn is the reply to one prompt.
type Turn struct {
	Text  string
	Usage Usage
}

// Session is one conversation: every turn sends the messages before it.
type Session struct {
	chat  openai.ChatCompletionService
	model string

	mu       sync.Mutex
	messages []openai.ChatCompletionMessageParamUnion
	closed   bool
}

// Start checks the spec and readies the session. It sends nothing; the
// first prompt is the first request.
func Start(spec Spec) (*Session, error) {
	opts, err := spec.options()
	if err != nil {
		return nil, err
	}
	return &Session{chat: openai.NewChatCompletionService(opts...), model: spec.Model}, nil
}

// CheckModel checks the spec as Start does, then asks the provider for its
// models and fails unless it lists the spec's.
func CheckModel(ctx context.Context, spec Spec) error {
	opts, err := spec.options()
	if err != nil {
		return err
	}
	models := openai.NewModelService(opts...)
	page, err := models.List(ctx)
	if err != nil {
		return fmt.Errorf("listing the models: %w", err)
	}
	if !slices.ContainsFunc(page.Data, func(m openai.Model) bool { return m.ID == spec.Model }) {
		return fmt.Errorf("provider %s does not list the model %s", spec.Provider, spec.Model)
	}
	return nil
}

func (spec Spec) options() ([]option.RequestOption, error) {
	b, ok := backends[spec.Provider]
	if !ok {
		return nil, fmt.Errorf("provider %q is not reached over HTTP; use one of %s", spec.Provider, strings.Join(slices.Sorted(maps.Keys(backends)), ", "))
	}
	if spec.Model == "" {
		return nil, fmt.Errorf("provider %s needs a model", spec.Provider)
	}
	if spec.Endpoint != "" {
		b.BaseURL = spec.Endpoint
	}
	if b.BaseURL == "" {
		return nil, fmt.Errorf("provider %s needs an endpoint, the base URL of the server", spec.Provider)
	}
	if spec.AuthEnv != "" {
		b.AuthEnv = spec.AuthEnv
	}
	opts := []option.RequestOption{option.WithBaseURL(b.BaseURL), option.WithMaxRetries(0)}
	if spec.transport != nil {
		opts = append(opts, option.WithHTTPClient(&http.Client{Transport: spec.transport}))
	}
	if b.AuthEnv != "" {
		getenv := spec.Getenv
		if getenv == nil {
			getenv = os.LookupEnv
		}
		key, ok := getenv(b.AuthEnv)
		if !ok || key == "" {
			return nil, fmt.Errorf("auth_env %s is not set", b.AuthEnv)
		}
		opts = append(opts, option.WithAPIKey(key))
	}
	return opts, nil
}

// Prompt sends text after the conversation so far and returns the reply.
// A failed turn leaves the conversation as it was.
func (s *Session) Prompt(ctx context.Context, text string) (Turn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Turn{}, errors.New("the session is closed")
	}
	messages := append(slices.Clip(s.messages), openai.UserMessage(text))
	res, err := s.chat.New(ctx, openai.ChatCompletionNewParams{Model: s.model, Messages: messages})
	if err != nil {
		return Turn{}, fmt.Errorf("chat completion: %w", err)
	}
	turn := Turn{Usage: Usage{
		InputTokens:  int(res.Usage.PromptTokens - res.Usage.PromptTokensDetails.CachedTokens),
		OutputTokens: int(res.Usage.CompletionTokens),
		CachedRead:   int(res.Usage.PromptTokensDetails.CachedTokens),
	}}
	if len(res.Choices) == 0 {
		return turn, errors.New("chat completion: the reply has no choices")
	}
	msg := res.Choices[0].Message
	// An empty reply without a refusal is a turn: models do send one, and the
	// step asks again for its JSON.
	if msg.Content == "" && msg.Refusal != "" {
		return turn, fmt.Errorf("chat completion: the model refused: %s", msg.Refusal)
	}
	turn.Text = msg.Content
	s.messages = append(messages, openai.AssistantMessage(turn.Text))
	return turn, nil
}

// Close drops the conversation.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed, s.messages = true, nil
	return nil
}

// Exited reports that the session was closed.
func (s *Session) Exited() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}
