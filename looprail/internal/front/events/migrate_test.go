package events

import "testing"

// The migrate event gives every front end the same counts and labels, and
// offers to update only what is automatic once a step is left by hand.
func TestTheMigrateEventsWords(t *testing.T) {
	m := &Migrate{Files: []MigrateFile{{Automatic: 14}, {Automatic: 6}}}
	if got := m.Files[0].Counts(); got != "14 automatic, 0 by hand" {
		t.Errorf("counts %q", got)
	}
	labels := func() []string {
		var out []string
		for _, a := range m.Actions() {
			out = append(out, "["+a.Key+"] "+a.Label)
		}
		return out
	}
	if got := labels(); m.ByHand() || got[0] != "[u] update the files and start the run" || got[1] != "[d] show the diff" || got[2] != "[c] cancel" {
		t.Errorf("by hand %v, actions %q", m.ByHand(), got)
	}
	m.Files[1].ByHand = 1
	if got := labels(); !m.ByHand() || got[0] != "[u] update what is automatic and stop" {
		t.Errorf("by hand %v, actions %q", m.ByHand(), got)
	}
}
