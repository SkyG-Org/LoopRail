package kinds

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/httpagent"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// startHTTP starts a session of a row whose provider looprail calls over
// HTTP itself. The session has no tools: it answers the brief in one reply.
func startHTTP(u unit, row spec.LLM) (*live, error) {
	if len(row.Config) > 0 {
		keys := slices.Sorted(func(yield func(string) bool) {
			for k := range row.Config {
				if !yield(k) {
					return
				}
			}
		})
		return nil, fmt.Errorf("provider %s takes no config, but has %s", row.Provider, strings.Join(keys, ", "))
	}
	model, err := AllowedModel(row.Model)
	if err != nil {
		return nil, err
	}
	env := harness.MergeEnv(os.Environ(), u.t.Step.Env)
	s, err := httpagent.Start(httpagent.Spec{
		Provider: row.Provider, Model: model, Endpoint: row.Endpoint, AuthEnv: row.AuthEnv,
		Getenv: func(name string) (string, bool) { return lookup(env, name) },
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", row.Provider, err)
	}
	b := &binding{}
	b.bind(&u)
	return &live{conversation: httpConversation{s: s, b: b}, b: b}, nil
}

func lookup(env []string, name string) (string, bool) {
	for _, kv := range slices.Backward(env) {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			return v, true
		}
	}
	return "", false
}

type httpConversation struct {
	s *httpagent.Session
	b *binding
}

func (c httpConversation) Prompt(ctx context.Context, text string) (harness.Turn, error) {
	turn, err := c.s.Prompt(ctx, text)
	u := turn.Usage
	out := harness.Turn{Text: turn.Text, Usage: harness.Usage{
		InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CachedRead: u.CachedRead,
		TotalTokens: u.InputTokens + u.OutputTokens + u.CachedRead,
	}}
	if err == nil {
		c.b.message(turn.Text)
	}
	// A rate or plan limit is the limited outcome, as on the ACP path.
	if apiErr, ok := errors.AsType[*httpagent.APIError](err); ok && apiErr.Limited {
		return out, &harness.LimitedError{Msg: apiErr.Error()}
	}
	return out, err
}

func (httpConversation) BackgroundTasks() bool { return false }

func (httpConversation) SetIdleLimit(time.Duration) {}

func (c httpConversation) Close() error { return c.s.Close() }

func (c httpConversation) Exited() bool { return c.s.Exited() }
