package supervisor

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
)

// TestARunTheServerStartsNotifiesAsStd checks the runner of a run the MCP
// server starts gets the settings run resolves in the server's Env, not in
// the process's, and says it was started with --std.
func TestARunTheServerStartsNotifiesAsStd(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	sink := filepath.Join(t.TempDir(), "sink.jsonl")
	env := func(notifyList string) []string {
		return []string{"HOME=" + home, notify.EnvNotify + "=" + notifyList, notify.EnvNotifyCommand + "=notify-me", notify.EnvTestSink + "=" + sink}
	}
	got := New(Config{Env: env("done")}).notifySettings(&run{id: "r1"})
	want, _ := notify.ParseList("done")
	if got.Started != notify.StartedStd || !slices.Equal(got.Events, want) || got.TestSink != sink || got.WebURL != "" || got.Command != "notify-me" {
		t.Errorf("got %+v", got)
	}
	if got := New(Config{Env: env("off")}).notifySettings(&run{id: "r2"}); got.On() || got.Command != "" {
		t.Errorf("%s=off still runs the command: %+v", notify.EnvNotify, got)
	}
	if got := New(Config{Env: env("nope")}).notifySettings(&run{id: "r3"}); got.On() {
		t.Errorf("a wrong %s still notifies: %+v", notify.EnvNotify, got)
	}
}
