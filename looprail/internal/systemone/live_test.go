package systemone_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
)

// unavailable skips the test for a reason that is not about the API, or fails
// it when LOOPRAIL_HARNESS_TESTS=1.
func unavailable(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv("LOOPRAIL_HARNESS_TESTS") == "1" {
		t.Fatalf(format+", and LOOPRAIL_HARNESS_TESTS=1", args...)
	}
	t.Skipf(format, args...)
}

// liveKeyStandIns name a variable whose key the live tests use in place of a
// preset's own, when it is set. It is temporary: the COMMAND_CODE_API_KEY of
// the environment the checks run in is rejected and cannot be replaced there.
var liveKeyStandIns = map[string]string{"COMMAND_CODE_API_KEY": "COMMAND_CODE_API_KEY2"}

func liveClient(t *testing.T, provider string) *systemone.Client {
	t.Helper()
	if testing.Short() {
		t.Skip("talks to a decision-model provider")
	}
	backend, ok := systemone.Lookup(provider)
	if !ok {
		t.Fatalf("no %s preset", provider)
	}
	key := os.Getenv(backend.AuthEnv)
	if alt := os.Getenv(liveKeyStandIns[backend.AuthEnv]); alt != "" {
		key = alt
	}
	if key == "" {
		unavailable(t, "%s is not set", backend.AuthEnv)
	}
	return &systemone.Client{Endpoint: backend.Endpoint, Format: backend.Format, AuthHeader: backend.AuthHeader, Key: key}
}

func failLive(t *testing.T, err error) {
	t.Helper()
	if failure, ok := errors.AsType[*systemone.Error](err); ok && (failure.Kind == systemone.KindOverloaded || failure.Kind == systemone.KindNetwork) {
		unavailable(t, "the API is not available: %v", err)
	}
	t.Fatal(err)
}

// liveDecide asks the three question types at once, and checks that each
// answer fits its question.
func liveDecide(t *testing.T, client *systemone.Client, model string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := client.Decide(ctx, systemone.Request{
		Model:     model,
		State:     "I was charged twice this month. Please refund the extra charge today.",
		Questions: map[string]systemone.Question{"urgent": liveNoul, "tone": liveChoice, "urgency": liveScore},
	})
	if err != nil {
		failLive(t, err)
	}
	if res.Model == "" || res.Usage.InputTokens <= 0 {
		t.Errorf("response = %+v, want a model and input tokens", res)
	}
	if n := res.Answers["urgent"].Noul; n < 0 || n > 1 {
		t.Errorf("yes/no = %v, want 0 to 1", n)
	}
	if c := res.Answers["tone"].Choice; liveChoice.Choices[c] == "" {
		t.Errorf("choice = %q, want one of %v", c, liveChoice.Choices)
	}
	if s := res.Answers["urgency"].Score; s < 0 || s > float64(len(liveScore.Levels)-1) {
		t.Errorf("score = %v, want 0 to %d", s, len(liveScore.Levels)-1)
	}
	t.Logf("%s answered %+v", res.Model, res.Answers)
}

var (
	liveNoul   = systemone.Question{Type: systemone.TypeNoul, Instructions: "Is this message about billing?"}
	liveChoice = systemone.Question{
		Type:         systemone.TypeChoice,
		Instructions: "What is the tone of this message?",
		Choices:      map[string]string{"angry": "An upset message", "calm": "A polite message"},
	}
	liveScore = systemone.Question{
		Type:         systemone.TypeScore,
		Instructions: "How urgent is this message?",
		Levels:       []string{"Can wait", "Needs attention this week", "Needs attention today"},
	}
)

func TestLiveTypeSafe(t *testing.T) {
	liveDecide(t, liveClient(t, "typesafe"), "jev-latest")
}

func TestLiveCommandCode(t *testing.T) {
	liveDecide(t, liveClient(t, "commandcode"), "typesafe/jev")
}

func TestLiveOpencode(t *testing.T) {
	liveDecide(t, liveClient(t, "opencode"), "jev-1.14")
}

func TestLiveOpenRouter(t *testing.T) {
	client := liveClient(t, "openrouter")
	liveDecide(t, client, "typesafe/jev-1.14")
	t.Run("alpha route", func(t *testing.T) {
		alpha := *client
		alpha.Endpoint = "https://openrouter.ai/api/alpha/decisions"
		liveDecide(t, &alpha, "typesafe/jev-1.14")
	})
}

func TestLiveOpenAI(t *testing.T) {
	liveDecide(t, liveClient(t, "openai"), "gpt-6-luna")
}

// TestLiveGoogle checks the unverified gemini-decisions adapter, built from
// Google's docs.
func TestLiveGoogle(t *testing.T) {
	liveDecide(t, liveClient(t, "google"), "gemini-decision-1")
}
