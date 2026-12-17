package kinds

import (
	"context"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func parseFile(t *testing.T, text string) *spec.File {
	t.Helper()
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+text), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// operatorAgent is the TOML of an operator on the named agent ops, whose one llm
// row starts the fake with these flags.
func operatorAgent(t *testing.T, flags ...string) string {
	t.Helper()
	return "\n[operator]\nagent = { name = \"ops\" }\n\n[agents.ops]\nlifetime = \"run\"\n\n[[agents.ops.llm]]\ncommand = " + fakeAgent(t, flags...) + "\n"
}

func TestAnOutsideSessionHidesTheFilesSecrets(t *testing.T) {
	t.Setenv("OUTSIDE_TOKEN", "s3cret-value")
	f := parseFile(t, operatorAgent(t, "-reply", "ok")+`
[[step.post]]
kind = "api"
description = "Posts."
method = "POST"
url = "https://example.com/notes"
headers = { Authorization = "Bearer {{ env.OUTSIDE_TOKEN }}" }
`)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := StartOutside(ctx, OutsideSpec{File: f, Agent: &spec.Agent{Name: "ops"}, Name: "operator",
		Cwd: t.TempDir(), RunDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.Hide("the token is s3cret-value"); got != "the token is [env.OUTSIDE_TOKEN]" {
		t.Errorf("hidden %q", got)
	}
	turn, err := s.Prompt(ctx, "hello")
	if err != nil || !strings.Contains(turn.Text, "ok") {
		t.Errorf("turn %+v, %v", turn, err)
	}
}

func TestSecretEnvAndHideEnvHideAsTheSessionDoes(t *testing.T) {
	t.Setenv("OUTSIDE_TOKEN", "s3cret-value")
	f := parseFile(t, `
[[step.post]]
kind = "api"
description = "Posts."
method = "POST"
url = "https://example.com/notes"
headers = { Authorization = "Bearer {{ env.OUTSIDE_TOKEN }} {{ env.OUTSIDE_UNSET }}" }
`)
	if got := SecretEnv(f); len(got) != 1 || got["OUTSIDE_TOKEN"] != "s3cret-value" {
		t.Errorf("secret env %v", got)
	}
	hide := HideEnv([]string{"OUTSIDE_TOKEN", "OUTSIDE_UNSET"})
	if got := hide("the token is s3cret-value"); got != "the token is [env.OUTSIDE_TOKEN]" {
		t.Errorf("hidden %q", got)
	}
	if got := HideEnv(nil)("s3cret-value"); got != "s3cret-value" {
		t.Errorf("nothing to hide hid %q", got)
	}
}

// A value given after the step started, as a token renewed mid-step, is
// hidden from then on, and a variable's value stays hidden as the variable.
func TestSecretsHideTheValuesGivenWhileTheStepRuns(t *testing.T) {
	more := map[string]string{"t0ken-1": "oauth.tracker.access_token", "env-value": "oauth.tracker.client_secret"}
	sec := newSecrets(map[string]string{"SECRET": "env-value"}).and(func() map[string]string { return maps.Clone(more) })
	if got := sec.Hide("t0ken-1 t0ken-2 env-value"); got != "[oauth.tracker.access_token] t0ken-2 [env.SECRET]" {
		t.Errorf("hidden %q", got)
	}
	more["t0ken-2"] = "oauth.tracker.access_token"
	if got := sec.Hide("t0ken-1 t0ken-2"); got != "[oauth.tracker.access_token] [oauth.tracker.access_token]" {
		t.Errorf("after a renewal, hidden %q", got)
	}
}

// TestHidingWriterHidesASecretSplitAcrossWrites writes a secret in two
// pieces and a last line with no line end, and finds both hidden once the
// writer is closed.
func TestHidingWriterHidesASecretSplitAcrossWrites(t *testing.T) {
	var b strings.Builder
	w := HidingWriter(&b, func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.T]") })
	for _, p := range []string{"token s3", "cret\nand s3cret"} {
		if _, err := w.Write([]byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	if got := b.String(); got != "token [env.T]\n" {
		t.Errorf("before Close %q", got)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != "token [env.T]\nand [env.T]" {
		t.Errorf("after Close %q", got)
	}
}
