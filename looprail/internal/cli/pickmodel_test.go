package cli

import (
	"fmt"
	"strings"
	"testing"
)

func TestRunAsksForAModelTheHarnessOffers(t *testing.T) {
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "pick"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = %s, model = "huge" }
brief = "brief.md"

[step.code.outputs]
message = { type = "string", description = "The message." }
`, agentVector(t, "-models", "small,big", "-reply", `{"message":"done"}`)))
	writeBrief(t, wf[:strings.LastIndex(wf, "/")]+"/brief.md", "Say done.\n")

	s := start(t, nil, "run", "--std", wf)
	ev := s.until()
	s.want(ev, map[string]any{"event": "question", "step": "code"})
	ask, _ := ev["ask"].(string)
	for _, want := range []string{"WARNING", `"huge"`, "1) small", "2) big"} {
		if !strings.Contains(ask, want) {
			t.Errorf("question has no %q: %s", want, ask)
		}
	}
	s.send(fmt.Sprintf(`{"answer":%q,"text":"2"}`, ev["id"]))
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
}

func TestRunRefusesWhenNoModelIsPicked(t *testing.T) {
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "pick"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = %s, model = "huge" }
brief = "brief.md"
`, agentVector(t, "-models", "small,big")))
	writeBrief(t, wf[:strings.LastIndex(wf, "/")]+"/brief.md", "x\n")
	s := start(t, strings.NewReader(""), "run", "--std", wf+"")
	_ = s.until()
	if code := s.exit(); code != 2 || !strings.Contains(s.stderr.String(), "model huge is not offered") {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
}
