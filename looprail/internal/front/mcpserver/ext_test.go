package mcpserver

import (
	"encoding/json"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// Only a top-level structuredContent makes an answer a status answer, which
// carries its data once for each client: one that names the key in its text
// or deeper in it is another answer, whose JSON copy only a text-only
// client loses.
func TestToolResultCarriesTheDataOnce(t *testing.T) {
	copied := `{"content":[{"type":"text","text":"\"structuredContent\""},{"type":"text","text":"{\"a\":1}"}],"_meta":{"x":{"structuredContent":1}}}`
	status := `{"content":[{"type":"text","text":"{\"a\":1}"},{"type":"text","text":"looprail-run: r running 0/1\n"}],"structuredContent":{"a":1}}`
	for _, tc := range []struct {
		name, raw            string
		plain, textOnly, ui  bool
		blocks               int
		structured, dataText bool
	}{
		{"another answer, text only", copied, true, true, false, 1, false, false},
		{"another answer, old protocol", copied, true, false, false, 2, false, true},
		{"another answer, structured", copied, false, false, false, 2, false, true},
		{"a status answer, text only", status, true, true, false, 2, false, true},
		{"a status answer, old protocol", status, true, false, false, 2, false, true},
		{"a status answer, App UI", status, false, false, true, 2, true, true},
		{"a status answer, structured", status, false, false, false, 1, true, false},
		{"an empty listing, structured", `{"content":[{"type":"text","text":"{\"runs\":[]}"}],"structuredContent":{"runs":[]}}`, false, false, false, 0, true, false},
		{"another answer of one JSON block, text only", `{"content":[{"type":"text","text":"{\"a\":1}"}]}`, true, true, false, 1, false, true},
	} {
		got, err := toolResult(json.RawMessage(tc.raw), tc.plain, tc.textOnly, tc.ui)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var res struct {
			Content    []struct{ Text string } `json:"content"`
			Structured json.RawMessage         `json:"structuredContent"`
		}
		if err := json.Unmarshal(got, &res); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		dataText := false
		for _, block := range res.Content {
			dataText = dataText || isJSONObject(block.Text)
		}
		if len(res.Content) != tc.blocks || (res.Structured != nil) != tc.structured || dataText != tc.dataText {
			t.Errorf("%s: %s", tc.name, got)
		}
	}
}

// A client gets a run's log message at warning and above until it sends
// logging/setLevel, then at the level it set and above. A level the MCP
// spec does not name changes nothing.
func TestRunLogsFollowTheLevelTheClientSet(t *testing.T) {
	for _, tc := range []struct {
		set            []string
		warning, error bool
	}{
		{nil, true, true},
		{[]string{"debug"}, true, true},
		{[]string{"error"}, false, true},
		{[]string{"critical"}, false, false},
		{[]string{"critical", "loud"}, false, false},
		{[]string{"critical", "warning"}, true, true},
	} {
		c := &extConn{}
		for _, level := range tc.set {
			c.setLevel(json.RawMessage(`{"level":"` + level + `"}`))
		}
		if c.logs("warning") != tc.warning || c.logs("error") != tc.error || c.logs("") {
			t.Errorf("after setLevel %v: warning %v, error %v, none %v", tc.set, c.logs("warning"), c.logs("error"), c.logs(""))
		}
	}
	for state, want := range map[supervisor.State]string{
		supervisor.AwaitingInputs: "warning", supervisor.NeedsInput: "warning",
		supervisor.Failed: "error", supervisor.Interrupted: "error",
		supervisor.Running: "", supervisor.Passed: "", supervisor.Cancelled: "",
	} {
		if got := runLogLevel(state); got != want {
			t.Errorf("%s logs at %q, want %q", state, got, want)
		}
	}
}
