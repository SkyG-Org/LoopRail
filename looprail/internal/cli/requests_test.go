package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStdAPIStepKeepsTheTokenOut runs an api step whose server echoes the
// token, and checks that no event, line, record or checkpoint holds it.
func TestStdAPIStepKeepsTheTokenOut(t *testing.T) {
	const token = "tok-9f8e7d6c5b4a"
	t.Setenv("WF_API_TOKEN", token)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"id": "n-7", "auth": "`+r.Header.Get("Authorization")+`"}`)
	}))
	defer srv.Close()
	wf := writeLooprail(t, `
[metadata]
spec_version = "1.0.0"
name = "notify"

[inputs.static]
base = { description = "The server.", schema = { type = "string" } }

[[step.post]]
kind = "api"
description = "Posts the note."
method = "POST"
url = "{{ inputs.base }}/notes"
headers = { Authorization = "Bearer {{ env.WF_API_TOKEN }}" }
body = { title = "hello" }

[step.post.outputs]
id = { description = "The id.", schema = { type = "string" } }
auth = { description = "What the server saw.", schema = { type = "string" } }

[[step.show]]
kind = "shell"
description = "Prints what the server saw."
needs = ["post"]
run = ["echo saw {{ steps.post.outputs.auth }}"]

[[step.approve]]
kind = "human"
description = "Asks a person to go on, while the checkpoint holds the outputs."
needs = ["show"]
ask = "Go on?"
`)
	dir := filepath.Join(t.TempDir(), "run")
	inputs, _ := json.Marshal(map[string]any{"base": srv.URL})
	s := start(t, nil, "run", "--std", "--dir", dir, wf, string(inputs))
	s.want(s.until(), map[string]any{"event": "question", "step": "approve"})
	checkpoint, _ := os.ReadFile(filepath.Join(dir, "checkpoint.json"))
	s.send(`{"answer":"approve","text":"yes"}`)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if !strings.Contains(s.stderr.String(), "saw Bearer [env.WF_API_TOKEN]") {
		t.Errorf("stderr %s", s.stderr)
	}
	var status bytes.Buffer
	if code := Run(context.Background(), []string{"status", "--json", "--dir", dir}, nil, &status, io.Discard); code != 0 {
		t.Fatalf("status exit %d", code)
	}
	events, _ := json.Marshal(s.seen)
	texts := map[string]string{"checkpoint": string(checkpoint), "events": string(events), "stderr": s.stderr.String(), "status": status.String()}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(path)
			texts[path] = string(data)
		}
		return nil
	})
	if !strings.Contains(texts["checkpoint"], `"id": "n-7"`) {
		t.Errorf("the checkpoint holds no outputs:\n%s", texts["checkpoint"])
	}
	for where, text := range texts {
		if strings.Contains(text, token) {
			t.Errorf("%s holds the token:\n%s", where, text)
		}
	}
}
