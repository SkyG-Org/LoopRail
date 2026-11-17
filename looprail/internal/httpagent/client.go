// Package httpagent talks to the HTTP backends of named agents: servers that
// speak OpenAI's chat completions API, such as ollama's /v1.
package httpagent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// maxReply caps how much of a response body Chat reads.
const maxReply = 16 << 20

type backend struct {
	endpoint string
	authEnv  string
}

var backends = map[string]backend{
	"ollama":                  {endpoint: "http://127.0.0.1:11434/v1"},
	"openai":                  {endpoint: "https://api.openai.com/v1", authEnv: "OPENAI_API_KEY"},
	"openrouter":              {endpoint: "https://openrouter.ai/api/v1", authEnv: "OPENROUTER_API_KEY"},
	"commandcode":             {endpoint: "https://api.commandcode.ai/provider", authEnv: "COMMAND_CODE_API_KEY"},
	looprail.EndpointRequired: {},
}

// Message is one turn of a conversation.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Client sends chat completions to one backend and model.
type Client struct {
	Endpoint string
	Model    string
	Key      string
	HTTP     *http.Client
}

// New makes the client an llm row names. getenv looks up its auth_env, and
// a key that is missing or empty fails naming the variable.
func New(llm looprail.LLM, getenv func(string) string) (*Client, error) {
	b, ok := backends[llm.Provider]
	if !ok {
		return nil, fmt.Errorf("%q is not an HTTP provider", llm.Provider)
	}
	endpoint := cmp.Or(llm.Endpoint, b.endpoint)
	if endpoint == "" {
		return nil, fmt.Errorf("%s needs an endpoint", llm.Provider)
	}
	c := &Client{Endpoint: strings.TrimSuffix(endpoint, "/"), Model: llm.Model, HTTP: http.DefaultClient}
	if authEnv := cmp.Or(llm.AuthEnv, b.authEnv); authEnv != "" {
		c.Key = getenv(authEnv)
		if c.Key == "" {
			return nil, fmt.Errorf("%s is not set; it holds the API key for %s", authEnv, llm.Provider)
		}
	}
	return c, nil
}

type chatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}

type chatReply struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
}

// StatusError is a reply whose HTTP status is not 2xx.
type StatusError struct {
	URL    string
	Status string
	Code   int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("POST %s: %s: %s", e.URL, e.Status, e.Body)
}

// Chat sends messages and returns the content of the first choice.
func (c *Client) Chat(ctx context.Context, messages []Message) (string, error) {
	body, err := json.Marshal(chatRequest{Model: c.Model, Messages: messages})
	if err != nil {
		return "", err
	}
	url := c.Endpoint + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return "", fmt.Errorf("POST %s: %w", url, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", &StatusError{URL: url, Status: resp.Status, Code: resp.StatusCode, Body: strings.TrimSpace(string(data))}
	}
	var reply chatReply
	if err := json.Unmarshal(data, &reply); err != nil {
		return "", fmt.Errorf("POST %s: reading the reply: %w", url, err)
	}
	if len(reply.Choices) == 0 {
		return "", errors.New("POST " + url + ": the reply has no choices")
	}
	return reply.Choices[0].Message.Content, nil
}
