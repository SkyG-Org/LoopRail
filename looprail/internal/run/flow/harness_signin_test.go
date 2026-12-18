package flow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	protocol "github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// harnessFront stops at every question, and is the person at the
// authorize form: it approves the fake's device code once the form shows
// its link.
type harnessFront struct {
	stopFront
	authFile string

	mu    sync.Mutex
	forms []protocol.Authorize
}

func (f *harnessFront) Authorize(ctx context.Context, form protocol.Authorize) (protocol.AuthorizeChoice, error) {
	f.mu.Lock()
	f.forms = append(f.forms, form)
	f.mu.Unlock()
	if h, i := form.ActingHarness(); i >= 0 && h.Link == acptest.DeviceLink {
		acptest.Approve(f.authFile)
	}
	<-ctx.Done()
	return protocol.AuthorizeChoice{}, ctx.Err()
}

func (f *harnessFront) Authorized(string) {}

func (f *harnessFront) steps() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, form := range f.forms {
		if len(form.Harnesses) > 0 && !strings.Contains(strings.Join(out, ","), "["+form.Step+"]") {
			out = append(out, "["+form.Step+"]")
		}
	}
	return out
}

// A harness that is not signed in is signed in to through the form before
// the first step, or, when it refuses only at the prompt, under the step
// that it refused, which then runs its row again; an unattended run fails
// before any step when an agent has no row that may run.
func TestHarnessesAreSignedInToBeforeAndDuringTheSteps(t *testing.T) {
	dir := t.TempDir()
	run := func(refuse string, unattended bool) (int, *harnessFront, error) {
		t.Helper()
		work := t.TempDir()
		authFile := filepath.Join(work, "signed-in")
		argv, _ := json.Marshal(acptest.Command(t, "TestFakeAgent", refuse, "-auth-file", authFile, "-auth-methods", acptest.AuthDevice, "-reply", "done {}"))
		path := filepath.Join(work, "h.toml")
		if err := os.WriteFile(filepath.Join(work, "brief.md"), []byte("Do it."), 0o600); err != nil {
			t.Fatal(err)
		}
		text := "[metadata]\nspec_version = \"1.0.0\"\nname = \"h\"\n\n[agents.coder]\nlifetime = \"step\"\n[[agents.coder.llm]]\ncommand = " + string(argv) +
			"\n\n[[step.work]]\nkind = \"agent\"\ndescription = \"Works.\"\nagent = { name = \"coder\" }\nbrief = \"brief.md\"\n"
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := spec.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		front := &harnessFront{authFile: authFile}
		code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(work, "run"), Mode: Fresh, Front: front, Output: &bytes.Buffer{},
			Unattended: unattended, AuthDir: filepath.Join(dir, "auth")})
		return code, front, err
	}

	code, front, err := run("-auth-required", false)
	if code != 0 || err != nil || strings.Join(front.steps(), ",") != "[]" {
		t.Errorf("before the steps: %d %v, forms under %v", code, err, front.steps())
	}
	code, front, err = run("-auth-on-prompt", false)
	if code != 0 || err != nil || strings.Join(front.steps(), ",") != "[work]" {
		t.Errorf("at the prompt: %d %v, forms under %v", code, err, front.steps())
	}
	code, front, err = run("-auth-required", true)
	var setup *SetupError
	if code != 2 || !errors.As(err, &setup) || !strings.Contains(err.Error(), "no row of coder can run") || len(front.steps()) != 0 {
		t.Errorf("unattended: %d %v, forms under %v", code, err, front.steps())
	}
	records, _ := harnessauth.StoreIn(filepath.Join(dir, "auth")).All()
	if len(records) != 3 {
		t.Errorf("records %+v", records)
	}
}
