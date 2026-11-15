package rundir

import "testing"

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
		if got := cp.Mismatch("h", nil, tt.briefs, nil); got != tt.want {
			t.Errorf("briefs %v: %q, want %q", tt.briefs, got, tt.want)
		}
	}
	old := &Checkpoint{Hash: "h"}
	want := "the checkpoint was saved by an older looprail that did not record briefs, so use --fresh"
	if got := old.Mismatch("h", nil, map[string]string{"a.md": "1"}, nil); got != want {
		t.Errorf("old checkpoint: %q, want %q", got, want)
	}
	if got := old.Mismatch("h", nil, map[string]string{}, nil); got != "" {
		t.Errorf("old checkpoint, no briefs: %q", got)
	}
}
