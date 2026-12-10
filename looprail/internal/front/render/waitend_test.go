package render

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// The Expert page's waitEnd, in ts/expert/core/live.ts, says how a wait
// step ended in the words of model.WaitEnd, which the TUI, the Simple page
// and MCP say it with, for each way a wait ends.
func TestTheExpertPageSaysHowAWaitEndedAsTheModelDoes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not found; nix develop provides it")
		}
		t.Skip("node not found; run the test in nix develop")
	}
	load, err := filepath.Abs(filepath.Join("..", "ts", "load.js"))
	if err != nil {
		t.Fatal(err)
	}
	ends := [][3]string{
		{model.Passed, "", ""},
		{model.Failed, model.OutcomeTimedOut, "timed out after 90m"},
		{model.Failed, "", "until.api: answered 401\nmore"},
		{model.Failed, "", ""},
		{model.Failed, "limited", "a limit"},
		{model.Running, "", ""},
	}
	in, err := json.Marshal(ends)
	if err != nil {
		t.Fatal(err)
	}
	const script = `const { waitEnd } = require(process.argv[1]).load('common/format', 'expert/core/live').live;
console.log(JSON.stringify(JSON.parse(process.argv[2]).map((e) => waitEnd('wait', e[0], e[1] || undefined, e[2] || undefined))));`
	out, err := exec.Command(node, "-e", script, load, string(in)).Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("node printed %s: %v", out, err)
	}
	want := make([]string, len(ends))
	for i, e := range ends {
		want[i] = model.WaitEnd(e[0], e[1], e[2])
	}
	if !slices.Equal(got, want) {
		t.Errorf("the Expert page says %q, the model %q", got, want)
	}
}
