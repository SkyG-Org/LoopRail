package supervisor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/feature"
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
	got, _, _ := New(Config{Env: env("done")}).runSettings(&run{id: "r1"})
	want, _ := notify.ParseList("done")
	if got.Started != notify.StartedStd || !slices.Equal(got.Events, want) || got.TestSink != sink || got.WebURL != "" || got.Command != "notify-me" {
		t.Errorf("got %+v", got)
	}
	if got, _, _ := New(Config{Env: env("off")}).runSettings(&run{id: "r2"}); got.On() || got.Command != "" {
		t.Errorf("%s=off still runs the command: %+v", notify.EnvNotify, got)
	}
	if got, _, _ := New(Config{Env: env("nope")}).runSettings(&run{id: "r3"}); got.On() {
		t.Errorf("a wrong %s still notifies: %+v", notify.EnvNotify, got)
	}
}

// TestARunTheServerStartsFollowsTheGenFlag checks the runner of a run the
// MCP server starts gets features.gen as the server's Env and its config
// file say, read again for each run: off with neither, on from the file,
// and off again under LOOPRAIL_FEATURE_GEN=off.
func TestARunTheServerStartsFollowsTheGenFlag(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	env := []string{"HOME=" + home}
	if _, gen, _ := New(Config{Env: env}).runSettings(&run{id: "r1"}); gen {
		t.Error("gen is on with no config file and no variable")
	}
	dir := filepath.Join(home, ".looprail")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[features]\ngen = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(Config{Env: env})
	if _, gen, _ := s.runSettings(&run{id: "r2"}); !gen {
		t.Error("gen is off with features.gen = true in the file")
	}
	if _, gen, _ := New(Config{Env: append(env, feature.Env(feature.Gen)+"=off")}).runSettings(&run{id: "r3"}); gen {
		t.Errorf("gen is on under %s=off", feature.Env(feature.Gen))
	}
	if _, gen, _ := New(Config{Env: []string{"HOME=" + t.TempDir(), feature.Env(feature.Gen) + "=on"}}).runSettings(&run{id: "r4"}); !gen {
		t.Errorf("gen is off under %s=on", feature.Env(feature.Gen))
	}
}
