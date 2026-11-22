package httpagent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/openai/openai-go"
)

// smallModel caps the size of a model the live test runs, in bytes, and
// livePromptLimit how long one prompt may take, the model's load included.
const (
	smallModel      = 4 << 30
	livePromptLimit = 5 * time.Minute
)

// ollamaBase is the daemon's address from OLLAMA_HOST, the way the ollama
// CLI reads it, or its default.
func ollamaBase() string {
	host := cmp.Or(os.Getenv("OLLAMA_HOST"), "127.0.0.1:11434")
	if !strings.Contains(host, "://") {
		host = "http://" + host
	}
	return strings.TrimSuffix(host, "/")
}

// unavailable skips the test for a reason that is not about the API, or
// fails it when LOOPRAIL_HARNESS_TESTS=1, as the scheduled contract job sets.
func unavailable(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv("LOOPRAIL_HARNESS_TESTS") == "1" {
		t.Fatalf(format+", and LOOPRAIL_HARNESS_TESTS=1", args...)
	}
	t.Skipf(format, args...)
}

type tag struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// liveModels lists the daemon's tags and returns its small models, smallest
// first. A daemon that does not answer with a tag list, or has no small
// model, is unavailable.
func liveModels(t *testing.T, base string) []string {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(base + "/api/tags")
	if err != nil {
		unavailable(t, "ollama is not answering at %s: %v", base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		unavailable(t, "no ollama at %s: GET /api/tags answered %s", base, resp.Status)
	}
	var tags struct {
		Models []tag `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		unavailable(t, "no ollama at %s: GET /api/tags answered no tag list: %v", base, err)
	}
	small := slices.DeleteFunc(tags.Models, func(m tag) bool {
		return m.Size <= 0 || m.Size > smallModel
	})
	if len(small) == 0 {
		unavailable(t, "ollama at %s has no model of %d bytes or less", base, smallModel)
	}
	slices.SortStableFunc(small, func(a, b tag) int {
		return cmp.Compare(a.Size, b.Size)
	})
	names := make([]string, len(small))
	for i, m := range small {
		names[i] = m.Name
	}
	return names
}

// modelTrouble lists what ollama says when a model cannot run, which is
// about the machine or the model and no protocol break.
var modelTrouble = []string{
	"not found, try pulling it first",
	"requires more system memory",
	"failed to load",
	"unable to load",
	"runner process",
	"out of memory",
}

// badField matches the 400 ollama gives when a parameter is out of range. A
// field Prompt never sends comes from the model's own Modelfile.
var badField = regexp.MustCompile(`Field '([^']+)'`)

var sentFields = []string{"model", "messages", "role", "content"}

func isModelTrouble(status *openai.Error) bool {
	body := status.RawJSON()
	switch status.StatusCode {
	case http.StatusNotFound, http.StatusInternalServerError:
		body = strings.ToLower(body)
		return slices.ContainsFunc(modelTrouble, func(s string) bool { return strings.Contains(body, s) })
	case http.StatusBadRequest:
		m := badField.FindStringSubmatch(body)
		return m != nil && !slices.Contains(sentFields, m[1])
	}
	return false
}

type liveKind int

const (
	liveOK liveKind = iota
	liveModelTrouble
	liveTooSlow
	liveUnavailable
	liveAPIBreak
)

// liveVerdict sorts what one prompt to ollama returned. A reply too slow is
// about the machine, and a daemon that stops answering is unavailable.
func liveVerdict(err error) liveKind {
	var status *openai.Error
	var transport *url.Error
	switch {
	case err == nil:
		return liveOK
	case errors.As(err, &status) && isModelTrouble(status):
		return liveModelTrouble
	case errors.Is(err, context.DeadlineExceeded):
		return liveTooSlow
	case errors.As(err, &transport):
		return liveUnavailable
	}
	return liveAPIBreak
}

// TestLiveOllama fails when a running ollama rejects the request Prompt sends
// or changes the reply shape Prompt reads. The daemon not answering or no
// small model that can run is unavailable. A model too slow to reply skips
// the test even when LOOPRAIL_HARNESS_TESTS=1, as the API was never tried.
func TestLiveOllama(t *testing.T) {
	if testing.Short() {
		t.Skip("talks to a local ollama")
	}
	base := ollamaBase()
	var trouble []string
	for _, model := range liveModels(t, base) {
		s, err := Start(Spec{Provider: "ollama", Model: model, Endpoint: base + "/v1"})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), livePromptLimit)
		turn, err := s.Prompt(ctx, "Reply with {} and nothing else.")
		cancel()
		s.Close()
		switch liveVerdict(err) {
		case liveModelTrouble:
			trouble = append(trouble, model+": "+err.Error())
			continue
		case liveTooSlow:
			t.Skipf("ollama did not reply with %s within %s, which is about the machine and no protocol break: %v", model, livePromptLimit, err)
		case liveUnavailable:
			unavailable(t, "ollama stopped answering while %s replied: %v", model, err)
		case liveAPIBreak:
			t.Fatalf("Prompt with %s: %v", model, err)
		}
		t.Logf("%s replied %q", model, turn.Text)
		return
	}
	unavailable(t, "ollama could run none of its small models, which is no protocol break:\n%s", strings.Join(trouble, "\n"))
}

func TestLiveVerdict(t *testing.T) {
	statusErr := func(code int, body string) error {
		e := &openai.Error{StatusCode: code}
		if err := e.UnmarshalJSON([]byte(body)); err != nil {
			t.Fatal(err)
		}
		return e
	}
	for _, tc := range []struct {
		name string
		err  error
		want liveKind
	}{
		{name: "a reply", want: liveOK},
		{name: "the deadline", err: fmt.Errorf("chat completion: %w", context.DeadlineExceeded), want: liveTooSlow},
		{name: "the daemon gone", err: &url.Error{Op: "Post", URL: "http://127.0.0.1:11434/v1/chat/completions", Err: errors.New("connection refused")}, want: liveUnavailable},
		{name: "a model not pulled", err: statusErr(http.StatusNotFound, `{"message":"model \"m\" not found, try pulling it first"}`), want: liveModelTrouble},
		{name: "a Modelfile field out of range", err: statusErr(http.StatusBadRequest, `{"message":"Field 'foo' is out of range"}`), want: liveModelTrouble},
		{name: "a field Prompt sends", err: statusErr(http.StatusBadRequest, `{"message":"Field 'messages' is required"}`), want: liveAPIBreak},
		{name: "any other error", err: errors.New("chat completion: no choices"), want: liveAPIBreak},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := liveVerdict(tc.err); got != tc.want {
				t.Errorf("liveVerdict gave %d, want %d", got, tc.want)
			}
		})
	}
}
