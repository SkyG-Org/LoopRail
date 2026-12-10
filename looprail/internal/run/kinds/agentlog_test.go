package kinds

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// stepRecords is the records of step in the run folder, oldest first, of
// the kinds given, or of every kind.
func stepRecords(t *testing.T, runDir, step string, kinds ...string) []logs.Record {
	t.Helper()
	recs, err := logs.Tail(runDir, 1<<20, logs.NoNested())
	if err != nil {
		t.Fatal(err)
	}
	var out []logs.Record
	for _, r := range recs {
		if r.Step != step {
			continue
		}
		if len(kinds) > 0 && !slices.Contains(kinds, r.Kind) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// blockText joins the text of the records of a block.
func blockText(recs []logs.Record, block string) string {
	var b strings.Builder
	for _, r := range recs {
		if r.Block == block {
			b.WriteString(r.Text)
		}
	}
	return b.String()
}

const editStart = `raw:{"sessionUpdate":"tool_call","toolCallId":"e-1","title":"Edit main.go","kind":"edit","status":"in_progress"}`

const editEnd = `raw:{"sessionUpdate":"tool_call_update","toolCallId":"e-1","status":"completed",` +
	`"content":[{"type":"diff","path":"/work/main.go","oldText":"a\nb\n","newText":"a\nc\nd\n"}]}`

func TestAgentStepKeepsWhatItsAgentDoesAsRecords(t *testing.T) {
	r := runAgents(t, codeStep, map[string][]string{"CODE": {"-models", "big",
		"-think", "I should edit main.go and check it.",
		"-before", acptest.Script("say:Let me ", "say:edit ", "say:main.go ", "say:now.\n", editStart, editEnd, "say:Edited.\n"),
		"-reply", `{"message":"fixed it"}`}})
	if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	for _, name := range []string{"harness.log", "tasks.jsonl"} {
		if _, err := os.Stat(filepath.Join(r.runDir, "steps", "code", "1", name)); !os.IsNotExist(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	recs := stepRecords(t, r.runDir, "code", logs.KindThought, logs.KindMessage, logs.KindCall, logs.KindResult, logs.KindFile, logs.KindStderr)
	byKind := map[string][]logs.Record{}
	for _, rec := range recs {
		byKind[rec.Kind] = append(byKind[rec.Kind], rec)
	}

	thoughts := byKind[logs.KindThought]
	if len(thoughts) == 0 || blockText(thoughts, thoughts[0].Block) != "I should edit main.go and check it." || thoughts[0].Source != logs.SourceAgent {
		t.Errorf("thoughts %+v", thoughts)
	}

	stderr := byKind[logs.KindStderr]
	if len(stderr) == 0 || stderr[0].Text != "fake agent: started" || stderr[0].Source != logs.SourceHarness {
		t.Errorf("stderr %+v", stderr)
	}
	if !strings.Contains(r.output, "fake agent: started") {
		t.Errorf("the harness's stderr did not reach the output: %q", r.output)
	}

	// The message streamed in four chunks is one block, between the call
	// before it and the edit after it.
	var order []string
	blocks := map[string]bool{}
	for _, rec := range recs {
		if rec.Kind == logs.KindStderr || rec.Kind == logs.KindThought {
			continue
		}
		if rec.Kind == logs.KindMessage && blocks[rec.Block] {
			continue
		}
		blocks[rec.Block] = true
		text := rec.Text
		if rec.Kind == logs.KindMessage {
			text = blockText(recs, rec.Block)
		}
		order = append(order, rec.Kind+" "+text)
	}
	want := []string{
		"message Working on it.\n",
		"call Read files",
		"message Let me edit main.go now.\n",
		"call Edit main.go",
		"result done: Edit main.go (+2 -1)",
		"file /work/main.go",
		"message Edited.\nDone.\n{\"message\":\"fixed it\"}",
	}
	if strings.Join(order, "|") != strings.Join(want, "|") {
		t.Errorf("records\n%q\nwant\n%q", order, want)
	}

	var call, result logs.Record
	for _, rec := range recs {
		if rec.Kind == logs.KindCall && rec.Text == "Edit main.go" {
			call = rec
		}
		if rec.Kind == logs.KindResult {
			result = rec
		}
	}
	var cd logs.AgentCallData
	var rd logs.AgentResultData
	if err := json.Unmarshal(call.Data, &cd); err != nil || cd.ID != "e-1" || cd.Name != "edit" {
		t.Errorf("call %+v: %v", call, err)
	}
	if err := json.Unmarshal(result.Data, &rd); err != nil || rd.ID != "e-1" || rd.Added != 2 || rd.Removed != 1 {
		t.Errorf("result %+v: %v", result, err)
	}
	if strings.Contains(string(result.Data), `"error"`) {
		t.Errorf("a call that did not fail has an error: %s", result.Data)
	}
	if call.Block == "" || call.Block != result.Block {
		t.Errorf("the call's block %q and its result's %q", call.Block, result.Block)
	}

	files := byKind[logs.KindFile]
	var fd logs.FileData
	if len(files) != 1 || json.Unmarshal(files[0].Data, &fd) != nil || !fd.Edited || fd.Read {
		t.Errorf("files %+v", files)
	}
}

const secretStep = `
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "code" }
brief = "brief.md"

[step.code.outputs]
message = { description = "The message.", schema = { type = "string" } }
` + codeAgent

func TestAgentRecordsHideTheSecretsOfItsMCPServers(t *testing.T) {
	const secret = "s3cr3t-token-value"
	t.Setenv("LOOPRAIL_TEST_TOKEN", secret)
	t.Setenv(MCPServersEnv, `[{"name":"srv","command":"srv-mcp","env":["LOOPRAIL_TEST_TOKEN"]}]`)
	r := runAgents(t, secretStep, map[string][]string{"CODE": {
		"-think", "The token is " + secret + ", which I must not print.",
		"-reply", fmt.Sprintf(`I used %s. {"message":"done"}`, secret)}})
	if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	recs := stepRecords(t, r.runDir, "code")
	hidden := false
	for _, rec := range recs {
		if strings.Contains(rec.Text, secret) || strings.Contains(string(rec.Data), secret) {
			t.Errorf("record %+v holds the secret", rec)
		}
		hidden = hidden || strings.Contains(rec.Text, "[env.LOOPRAIL_TEST_TOKEN]")
	}
	if !hidden {
		t.Errorf("no record names the hidden value: %+v", recs)
	}
}

func TestAFailedToolCallsResultHoldsItsErrorWithTheSecretsHidden(t *testing.T) {
	const secret = "s3cr3t-token-value"
	t.Setenv("LOOPRAIL_TEST_TOKEN", secret)
	t.Setenv(MCPServersEnv, `[{"name":"srv","command":"srv-mcp","env":["LOOPRAIL_TEST_TOKEN"]}]`)
	// A long error whose secret straddles the cut: hidden before it is cut,
	// none of the secret is left.
	pad := strings.Repeat("a", logs.ErrorLimit-10)
	failed := acptest.Script(
		`raw:{"sessionUpdate":"tool_call","toolCallId":"s-1","title":"looprail-state: state_set","kind":"other","status":"in_progress"}`,
		`raw:{"sessionUpdate":"tool_call_update","toolCallId":"s-1","status":"failed",`+
			`"content":[{"type":"content","content":{"type":"text","text":"no step of this session is running\n"}},`+
			`{"type":"content","content":{"type":"text","text":"token `+secret+`"}}]}`,
		`raw:{"sessionUpdate":"tool_call","toolCallId":"s-2","title":"looprail-state: state_get","kind":"other","status":"in_progress"}`,
		`raw:{"sessionUpdate":"tool_call_update","toolCallId":"s-2","status":"failed"}`,
		`raw:{"sessionUpdate":"tool_call","toolCallId":"s-3","title":"looprail-state: state_append","kind":"other","status":"in_progress"}`,
		`raw:{"sessionUpdate":"tool_call_update","toolCallId":"s-3","status":"failed",`+
			`"content":[{"type":"content","content":{"type":"text","text":"`+pad+secret+`"}}]}`,
	)
	r := runAgents(t, secretStep, map[string][]string{"CODE": {"-before", failed, "-reply", `{"message":"done"}`}})
	if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	results := stepRecords(t, r.runDir, "code", logs.KindResult)
	if len(results) != 3 {
		t.Fatalf("results %+v", results)
	}
	var rd logs.AgentResultData
	if err := json.Unmarshal(results[0].Data, &rd); err != nil || rd.ID != "s-1" {
		t.Fatalf("result %+v: %v", results[0], err)
	}
	if want := "no step of this session is running\n\ntoken [env.LOOPRAIL_TEST_TOKEN]"; rd.Error != want {
		t.Errorf("the error is %q, want %q", rd.Error, want)
	}
	if results[0].Text != "failed: looprail-state: state_set" {
		t.Errorf("the result's text is %q", results[0].Text)
	}
	if results[1].Text != "failed: looprail-state: state_get" || strings.Contains(string(results[1].Data), `"error"`) {
		t.Errorf("a failed call with no text has an error: %+v, %s", results[1], results[1].Data)
	}
	var long logs.AgentResultData
	if err := json.Unmarshal(results[2].Data, &long); err != nil {
		t.Fatalf("result %+v: %v", results[2], err)
	}
	end, _ := strings.CutPrefix(long.Error, pad)
	if long.Error != pad+"[env.LO..." {
		t.Errorf("the long error ends in %q, want %q", end, "[env.LO...")
	}
	if strings.Contains(string(results[2].Data), secret[:4]) {
		t.Errorf("the cut error holds the start of the secret: %q", end)
	}
}

func TestASummarySessionIsKeptInTheLogOfTheAgentStepWhoseSessionAnswers(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	replies := strings.Join([]string{`{"message": "done"}`, "TestLogin fails because the change dropped a nil check."}, acptest.ReplySeparator)
	r := runSessions(t, fmt.Sprintf(coder, "run")+namedCodeThenCI,
		map[string][]string{"CODE": {"-calls", calls, "-replies", replies, "-think", "Thinking hard."}}, nil)
	if r.code == 0 || len(r.asks) != 1 {
		t.Fatalf("exit %d, asks %+v\n%s", r.code, r.asks, r.output)
	}
	msgs := stepRecords(t, r.runDir, "code", logs.KindMessage)
	text := ""
	for _, m := range msgs {
		text += m.Text
	}
	if !strings.Contains(text, `{"message": "done"}`) || !strings.Contains(text, "TestLogin fails because the change dropped a nil check.") {
		t.Errorf("code's messages %q", text)
	}
	if n := len(stepRecords(t, r.runDir, "code", logs.KindThought)); n < 2 {
		t.Errorf("code's thoughts: %d records, want the step's and the summary's", n)
	}
	if recs := stepRecords(t, r.runDir, "ci", logs.KindMessage, logs.KindThought); len(recs) != 0 {
		t.Errorf("ci holds the summary session's records: %+v", recs)
	}
}
