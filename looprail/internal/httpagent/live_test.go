package httpagent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// smallModel caps the size of a model the live test runs, in bytes.
const smallModel = 4 << 30

// ollamaBase is the daemon's address from OLLAMA_HOST, the way the ollama
// CLI reads it, or its default.
func ollamaBase() string {
	host := cmp.Or(os.Getenv("OLLAMA_HOST"), "127.0.0.1:11434")
	if !strings.Contains(host, "://") {
		host = "http://" + host
	}
	return strings.TrimSuffix(host, "/")
}

type tag struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// liveModels lists the daemon's tags and returns its small models, smallest
// first. A daemon that does not answer with a tag list, or has no small
// model, skips the test.
func liveModels(t *testing.T, base string) []string {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(base + "/api/tags")
	if err != nil {
		t.Skipf("ollama is not answering at %s: %v", base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Skipf("no ollama at %s: GET /api/tags answered %s", base, resp.Status)
	}
	var tags struct {
		Models []tag `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		t.Skipf("no ollama at %s: GET /api/tags answered no tag list: %v", base, err)
	}
	small := slices.DeleteFunc(tags.Models, func(m tag) bool {
		return m.Size <= 0 || m.Size > smallModel
	})
	if len(small) == 0 {
		t.Skipf("ollama at %s has no model of %d bytes or less", base, smallModel)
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
// field Chat never sends comes from the model's own Modelfile.
var badField = regexp.MustCompile(`Field '([^']+)'`)

var sentFields = []string{"model", "messages", "role", "content"}

func isModelTrouble(status *StatusError) bool {
	switch status.Code {
	case http.StatusNotFound, http.StatusInternalServerError:
		body := strings.ToLower(status.Body)
		return slices.ContainsFunc(modelTrouble, func(s string) bool { return strings.Contains(body, s) })
	case http.StatusBadRequest:
		m := badField.FindStringSubmatch(status.Body)
		return m != nil && !slices.Contains(sentFields, m[1])
	}
	return false
}

// TestLiveOllama fails when a running ollama rejects the request Chat sends
// or changes the reply shape Chat reads. It skips when the daemon stops
// answering, no small model can run, or a model is too slow to reply.
func TestLiveOllama(t *testing.T) {
	if testing.Short() {
		t.Skip("talks to a local ollama")
	}
	base := ollamaBase()
	var trouble []string
	for _, model := range liveModels(t, base) {
		c, err := New(looprail.LLM{Provider: "ollama", Model: model, Endpoint: base + "/v1"}, os.Getenv)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		reply, err := c.Chat(ctx, []Message{{Role: "user", Content: "Reply with {} and nothing else."}})
		cancel()
		var status *StatusError
		var transport *url.Error
		switch {
		case errors.As(err, &status) && isModelTrouble(status):
			trouble = append(trouble, model+": "+err.Error())
			continue
		case errors.Is(err, context.DeadlineExceeded), errors.As(err, &transport):
			t.Skipf("ollama did not reply with %s in time or stopped answering: %v", model, err)
		case err != nil:
			t.Fatalf("Chat with %s: %v", model, err)
		}
		t.Logf("%s replied %q", model, reply)
		return
	}
	t.Skipf("ollama could run none of its small models, which is no protocol break:\n%s", strings.Join(trouble, "\n"))
}
