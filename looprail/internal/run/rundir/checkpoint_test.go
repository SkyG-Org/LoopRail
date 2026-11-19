package rundir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMismatchBriefs(t *testing.T) {
	cp := &Checkpoint{Hash: "h", Briefs: map[string]string{"a.md": "1", "gone.md": "2"}}
	tests := []struct {
		briefs map[string]string
		want   string
	}{
		{map[string]string{"a.md": "1", "gone.md": "2"}, ""},
		{map[string]string{"a.md": "9", "gone.md": "2"}, "the brief a.md changed since the checkpoint"},
		{map[string]string{"a.md": "1"}, "the looprail no longer reads the brief gone.md"},
		{map[string]string{"a.md": "1", "gone.md": "2", "new.md": "3"}, "the checkpoint has no hash of the brief new.md"},
	}
	for _, tt := range tests {
		if got := cp.Mismatch(Checkpoint{Hash: "h", Briefs: tt.briefs}); got != tt.want {
			t.Errorf("briefs %v: %q, want %q", tt.briefs, got, tt.want)
		}
	}
	old := &Checkpoint{Hash: "h"}
	want := "the checkpoint was saved by an older looprail that did not record briefs, so use --fresh"
	if got := old.Mismatch(Checkpoint{Hash: "h", Briefs: map[string]string{"a.md": "1"}}); got != want {
		t.Errorf("old checkpoint: %q, want %q", got, want)
	}
	if got := old.Mismatch(Checkpoint{Hash: "h", Briefs: map[string]string{}}); got != "" {
		t.Errorf("old checkpoint, no briefs: %q", got)
	}
}

func TestMismatchSpecVersions(t *testing.T) {
	cp := &Checkpoint{Hash: "h", SpecVersion: "0.1.0", Briefs: map[string]string{},
		Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}}
	tests := []struct {
		name string
		now  Checkpoint
		want string
	}{
		{"same", Checkpoint{Hash: "h", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}}, ""},
		{"edited", Checkpoint{Hash: "x", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}},
			"the looprail file changed since the checkpoint"},
		{"new version", Checkpoint{Hash: "x", SpecVersion: "0.2.0", Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}},
			"the looprail changed from spec 0.1.0 to 0.2.0 since the checkpoint"},
		{"unversioned", Checkpoint{Hash: "x", Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}},
			"the looprail changed from spec 0.1.0 to unversioned since the checkpoint"},
		{"referenced", Checkpoint{Hash: "h", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "9", "b.toml": "8"}, SpecVersions: map[string]string{"a.toml": "0.2.0", "b.toml": "0.1.0"}},
			"the referenced looprail a.toml changed from spec 0.1.0 to 0.2.0 since the checkpoint; the referenced looprail b.toml changed from unversioned to spec 0.1.0 since the checkpoint"},
	}
	for _, tt := range tests {
		tt.now.Briefs = map[string]string{}
		if got := cp.Mismatch(tt.now); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestCheckpointWithoutSpecVersionsLoads(t *testing.T) {
	dir := t.TempDir()
	old := `{"loop": "x", "hash": "h", "files": {"a.toml": "1"}, "briefs": {}, "inputs": {}, "saved": "2026-01-02T03:04:05Z"}`
	if err := os.WriteFile(filepath.Join(dir, CheckpointFile), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := ReadCheckpoint(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := Checkpoint{Hash: "x", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}, Briefs: map[string]string{}, Inputs: map[string]any{}}
	want := "the looprail changed from unversioned to spec 0.1.0 since the checkpoint; the referenced looprail a.toml changed from unversioned to spec 0.1.0 since the checkpoint"
	if got := cp.Mismatch(now); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestCheckpointRecordsSpecVersions(t *testing.T) {
	dir := t.TempDir()
	w := &CheckpointWriter{Dir: dir, Head: Checkpoint{Looprail: "x", Hash: "h", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "1"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}}}
	if err := w.Save(w.Head.Checkpoint); err != nil {
		t.Fatal(err)
	}
	cp, err := ReadCheckpoint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cp.SpecVersion != "0.1.0" || cp.SpecVersions["a.toml"] != "0.1.0" {
		t.Errorf("read back spec version %q and %v", cp.SpecVersion, cp.SpecVersions)
	}
}
