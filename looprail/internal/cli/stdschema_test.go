package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone/systemonetest"
)

// everyKindLooprail runs a step of each kind: %[1]s is the looprail step's
// file, %[2]s the api server, %[3]s the MCP server and %[4]s the decision
// provider's endpoint; the named agents follow it.
const everyKindLooprail = `
[metadata]
spec_version = "1.2.7"
name = "kinds"

[[step.sh]]
kind = "shell"
description = "Runs sh."
run = ["echo n=1 >> $LOOPRAIL_OUTPUTS"]

[step.sh.outputs]
n = { description = "A count.", schema = { type = "integer" } }

[[step.gate]]
kind = "shell-gate"
description = "Runs gate."
needs = ["sh"]
run = ["true"]
accept_exit = [0]

[[step.code]]
kind = "agent"
description = "Runs code."
needs = ["gate"]
agent = { name = "coder" }
brief = "brief.md"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
needs = ["code"]
agent = { name = "reviewer" }
brief = "brief.md"
accept = "ok"

[[step.approve]]
kind = "human"
description = "Runs approve."
needs = ["review"]
ask = "Ship it?"

[[step.hold]]
kind = "wait"
description = "Waits for its folder, which is there."
needs = ["approve"]
until = { file = "." }

[[step.nested]]
kind = "looprail"
description = "Runs nested."
needs = ["approve"]
looprail = %[1]q

[[step.post]]
kind = "api"
description = "Runs post."
needs = ["nested"]
method = "POST"
url = %[2]q
body = { title = "hello" }

[[step.call]]
kind = "mcp"
description = "Runs call."
needs = ["post"]
url = %[3]q
tool = "ping"

[[step.triage]]
kind = "decision-model"
description = "Runs triage."
needs = ["call"]
decision-model = { name = "triage" }
state = "I was charged twice this month."

[step.triage.questions.urgent]
type = "yes-no"
instructions = "Does it need an answer today?"

[[decision-models.triage.llm]]
provider = "local"
model = "jev-latest"

[decision-providers.local]
format = "system-one"
endpoint = %[4]q
auth_env = "LOCAL_KEY"

[[step.count]]
kind = "script"
description = "Runs count."
runtime = "sh"
script = "echo '{\"ok\":true}'"

[runtimes.sh]
command = ["sh"]
`

// The lines of a run of a step of each kind match the --std protocol's
// schema as event, both as stdout carries them and as the run folder's
// events.jsonl records them.
func TestStdEventsOfEveryKindMatchTheSchema(t *testing.T) {
	root, err := events.Schema()
	if err != nil {
		t.Fatal(err)
	}
	event, err := (&jsonschema.Schema{Ref: "#/$defs/" + events.EventDef, Defs: root.Defs}).Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"n1"}`)
	}))
	t.Cleanup(api.Close)
	server := mcp.NewServer(&mcp.Implementation{Name: "stub", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "ping"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, struct {
		Pong bool `json:"pong"`
	}, error) {
		return nil, struct {
			Pong bool `json:"pong"`
		}{true}, nil
	})
	tools := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(tools.Close)
	t.Setenv("LOCAL_KEY", "local-secret")
	decide := systemonetest.New(t, systemonetest.Options{Key: "local-secret"})

	child := writeChild(t, t.TempDir(), `
[metadata]
spec_version = "1.0.0"
name = "inner"

[[step.hello]]
kind = "shell"
description = "Says hello."
run = ["echo hello"]
`)
	wf := writeLooprail(t, fmt.Sprintf(everyKindLooprail, child, api.URL, tools.URL, decide.URL)+
		namedAgent("coder", agentVector(t, "-models", "m1", "-reply", `{}`), "m1")+
		namedAgent("reviewer", agentVector(t, "-models", "m1", "-reply", `{"verdict":"ok"}`), "m1"))
	writeBrief(t, filepath.Join(filepath.Dir(wf), "brief.md"), "Do it.\n")

	dir := filepath.Join(t.TempDir(), "run")
	s := start(t, nil, "run", "--std", "--dir", dir, wf)
	if ev := s.until(); ev["event"] != "question" || ev["step"] != "approve" {
		t.Fatalf("%v, want approve's question\nstderr: %s", ev, s.stderr)
	}
	s.send(`{"answer":"approve","text":"yes"}`)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d: %v\nstderr: %s", code, s.steps(), s.stderr)
	}

	f, err := os.Open(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var kinds []string
	names := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		var line map[string]any
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatalf("%s: %v", sc.Bytes(), err)
		}
		names[fmt.Sprint(line["event"])] = true
		if err := event.Validate(line); err != nil {
			t.Errorf("%s: %v", sc.Bytes(), err)
		}
		if line["event"] == "design" {
			for _, st := range line["steps"].([]any) {
				kinds = append(kinds, st.(map[string]any)["kind"].(string))
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	for _, k := range spec.Kinds {
		if !slices.Contains(kinds, k) {
			t.Errorf("the run has no %s step: %v", k, kinds)
		}
	}
	for _, name := range []string{"design", "run", "step", "question", "done"} {
		if !names[name] {
			t.Errorf("the run wrote no %s event", name)
		}
	}
	for _, ev := range append(append(s.seen, s.design...), s.followed...) {
		if err := event.Validate(ev); err != nil {
			t.Errorf("stdout's %v: %v", ev, err)
		}
	}
}
