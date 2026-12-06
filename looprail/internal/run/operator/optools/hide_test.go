package optools

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/redact/redacttest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// TestTheReadToolsHideEverySecret commits a file that holds every shape of
// secret, with one of them the run's own, and finds none of them in what a
// tool that reads the file, or a process that holds them in its command
// line, returns.
func TestTheReadToolsHideEverySecret(t *testing.T) {
	t.Setenv(redacttest.SecretName, redacttest.SecretValue)
	t.Setenv(operator.SecretsEnv, redacttest.SecretName)
	f := newFixture(t)
	gitInit(t, f.project)
	writeFile(t, filepath.Join(f.project, "src", "secrets.txt"), redacttest.Fixture)
	gitRun(t, f.project, "add", "src/secrets.txt")
	gitRun(t, f.project, "commit", "-q", "-m", "secrets")

	args := append([]string{"-c", "sleep 60; :", "optools-secrets"}, strings.Split(redacttest.Fixture, "\n")...)
	proc := exec.Command("sh", args...)
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		proc.Process.Kill()
		proc.Wait()
	})

	c := connect(t, f.runDir)
	file := "src/secrets.txt"
	for _, call := range []struct {
		tool string
		args map[string]any
	}{
		{"fs.read", map[string]any{"path": file}},
		{"fs.read", map[string]any{"path": file, "from": 8, "to": 8}},
		{"fs.grep", map[string]any{"pattern": ".", "path": "src"}},
		{"fs.grep", map[string]any{"pattern": "MIIE"}},
		{"git.show", map[string]any{"rev": "HEAD"}},
		{"git.show", map[string]any{"rev": "HEAD", "path": file}},
		{"git.grep", map[string]any{"pattern": "."}},
		{"git.diff", map[string]any{"from": "HEAD~1", "to": "HEAD"}},
		{"git.blame", map[string]any{"path": file}},
		{"os.processes", map[string]any{"pattern": "optools-secrets"}},
	} {
		text := c.text(call.tool, call.args)
		for _, v := range redacttest.Values {
			if strings.Contains(text, v) {
				t.Errorf("%s %v shows %q:\n%s", call.tool, call.args, v, text)
			}
		}
		if call.tool != "fs.grep" && !strings.Contains(text, "[env."+redacttest.SecretName+"]") && call.args["from"] == nil {
			t.Errorf("%s %v does not hide the run's secret by its name:\n%s", call.tool, call.args, text)
		}
	}
}

// text calls a tool that must succeed and returns its result's text.
func (c *client) text(lrpName string, args any) string {
	c.t.Helper()
	text, isErr := c.try(lrpName, args)
	if isErr {
		c.t.Fatalf("%s %v: %s", lrpName, args, text)
	}
	return text
}

func TestHideJSONHidesValuesAndKeepsKeys(t *testing.T) {
	in := map[string]any{"api_token": `say "hi" API_TOKEN: tokvalue-0987654321`, "n": 1, "list": []string{"sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789", "<&>"}}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	got := hideJSON(b, nil)
	var out map[string]any
	if err := json.Unmarshal(got, &out); err != nil {
		t.Fatalf("hideJSON made %s: %v", got, err)
	}
	if out["api_token"] != `say "hi" API_TOKEN: [redacted]` || out["list"].([]any)[0] != "[redacted]" || out["list"].([]any)[1] != "<&>" || out["n"] != 1.0 {
		t.Errorf("hideJSON = %s", got)
	}
	if plain := []byte(`{"a":"b"}`); string(hideJSON(plain, nil)) != string(plain) {
		t.Errorf("hideJSON changed %s", plain)
	}
}
