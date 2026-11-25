package tui

import (
	"strings"
	"testing"
)

const setupEvents = `{"event":"design","looprail":"change","path":"/w/change.toml","steps":[{"step":"code","kind":"agent","agents":["coder"]}],"agents":[{"name":"coder","lifetime":"run","llm":[{"provider":"claude-agent-acp","model":"opus"},{"command":["/bin/my-harness","--token","s3cret"]}],"files":["/w/change.toml"]}],"limits":{"agent.claude-agent-acp":2,"shell":4}}`

func TestSetupListsTheAgentsWithTheirHarnessAndModelAndTheLimitsWithTheirUse(t *testing.T) {
	f := follows(t, setupEvents, running,
		`{"event":"limits","limits":{"agent.claude-agent-acp":{"max":3,"in_use":3,"waiting":2},"shell":{"max":4,"in_use":1,"waiting":0},"agent.other":{"in_use":1}}}`)
	r, _ := f.end()
	setup := r.shows("setup")
	for _, want := range []string{
		"coder (run)",
		"1. harness claude-agent-acp · model opus",
		"2. harness /bin/my-harness · model the harness's default",
		"agent.claude-agent-acp: cap 3 (from --limit) · 3 in use · 2 waiting",
		"agent.other: no cap · 1 in use · 0 waiting",
		"shell: cap 4 (from the file) · 1 in use · 0 waiting",
	} {
		if !strings.Contains(setup, want) {
			t.Errorf("the setup shows no %q:\n%s", want, setup)
		}
	}
	if strings.Contains(setup, "s3cret") || strings.Contains(setup, "--token") {
		t.Errorf("the setup shows a command's arguments:\n%s", setup)
	}
}

func TestSetupShowsTheDesignsCapsBeforeTheRunCounts(t *testing.T) {
	f := follows(t, setupEvents)
	r, _ := f.end()
	if setup := r.shows("setup"); !strings.Contains(setup, "shell: cap 4 (from the file) · 0 in use · 0 waiting") {
		t.Errorf("the setup:\n%s", setup)
	}
}

func TestSetupIsClosedWithoutADesign(t *testing.T) {
	f := follows(t, running)
	r, _ := f.end()
	if setup := r.shows("setup"); setup != "" {
		t.Errorf("the setup of a run with no design:\n%s", setup)
	}
}
