package systemone_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/systemone"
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

func liveClient(t *testing.T) (*systemone.Client, systemone.Backend) {
	t.Helper()
	if testing.Short() {
		t.Skip("talks to the System One API")
	}
	backend, ok := systemone.Lookup("jev")
	if !ok {
		t.Fatal("no jev backend")
	}
	key := os.Getenv(backend.AuthEnv)
	if key == "" {
		unavailable(t, "%s is not set", backend.AuthEnv)
	}
	return &systemone.Client{BaseURL: backend.BaseURL, Key: key}, backend
}

func failLive(t *testing.T, err error) {
	t.Helper()
	if failure, ok := errors.AsType[*systemone.Error](err); ok && (failure.Kind == systemone.KindOverloaded || failure.Kind == systemone.KindNetwork) {
		unavailable(t, "the API is not available: %v", err)
	}
	t.Fatal(err)
}

func TestLiveDecide(t *testing.T) {
	client, backend := liveClient(t)
	questions := map[string]systemone.Question{
		systemone.TypeNoul: {Type: systemone.TypeNoul, Instructions: "Is this message about billing?"},
		systemone.TypeChoice: {
			Type:         systemone.TypeChoice,
			Instructions: "What is the tone of this message?",
			Choices:      map[string]string{"angry": "An upset message", "calm": "A polite message"},
		},
		systemone.TypeScore: {
			Type:         systemone.TypeScore,
			Instructions: "How urgent is this message?",
			Levels:       []string{"Can wait", "Needs attention this week", "Needs attention today"},
		},
	}
	for kind, q := range questions {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			res, err := client.Decide(ctx, systemone.Request{
				Model:     backend.DefaultModel,
				State:     "I was charged twice this month. Please refund the extra charge.",
				Questions: map[string]systemone.Question{"q": q},
			})
			if err != nil {
				failLive(t, err)
			}
			if res.Model == "" || res.Usage.InputTokens <= 0 {
				t.Errorf("response = %+v, want a model and input tokens", res)
			}
			t.Logf("%s answered %+v", res.Model, res.Answers["q"])
		})
	}
}

func TestLiveModels(t *testing.T) {
	client, backend := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	names, err := client.Models(ctx)
	if err != nil {
		failLive(t, err)
	}
	if !slices.Contains(names, backend.DefaultModel) {
		t.Errorf("models = %v, want %s among them", names, backend.DefaultModel)
	}
}
