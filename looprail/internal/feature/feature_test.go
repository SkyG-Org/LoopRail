package feature

import (
	"bytes"
	"os"
	"testing"
)

func TestRelease(t *testing.T) {
	for v, want := range map[string]bool{
		"2026.12.2+e67c989":       true,
		" 2026.12.2+e67c989\n":    true,
		"":                        false,
		"dev":                     false,
		"2026.12.2-dev+e67c989":   false,
		"2026.12.2+e67c989-dirty": false,
		"2026.12.2-dev":           false,
	} {
		if got := Release(v); got != want {
			t.Errorf("Release(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestEnvOffAndDoNotTrack(t *testing.T) {
	for v, want := range map[string]bool{"off": true, " FALSE ": true, "0": true, "on": false, "": false, "no": false} {
		if got := EnvOff(v); got != want {
			t.Errorf("EnvOff(%q) = %v, want %v", v, got, want)
		}
	}
	for v, want := range map[string]bool{"1": true, " True": true, "0": false, "": false, "yes": false} {
		if got := DoNotTrack(v); got != want {
			t.Errorf("DoNotTrack(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestDevNullIsNotATerminal(t *testing.T) {
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if Terminal(f) || Terminal(&bytes.Buffer{}) {
		t.Fatal("a non-terminal counts as a terminal")
	}
}
