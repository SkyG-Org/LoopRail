package feature

import (
	"bytes"
	"os"
	"strings"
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

func TestTheRegistryIsValid(t *testing.T) {
	if err := CheckFlags(Flags); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFlagsRefusesABadLine(t *testing.T) {
	for _, tc := range []struct {
		flags []Flag
		want  string
	}{
		{[]Flag{{Name: "Gen", Doc: "d", Stage: Preview}}, "not [a-z][a-z0-9_]*"},
		{[]Flag{{Name: "9x", Doc: "d", Stage: Preview}}, "not [a-z][a-z0-9_]*"},
		{[]Flag{{Name: "x-y", Doc: "d", Stage: Preview}}, "not [a-z][a-z0-9_]*"},
		{[]Flag{{Name: "x", Stage: Preview}}, "has no doc"},
		{[]Flag{{Name: "x", Doc: "d"}}, "not preview or retired"},
		{[]Flag{{Name: "x", Doc: "d", Stage: Retired}}, "does not say why"},
		{[]Flag{{Name: "x", Doc: "d", Stage: Preview}, {Name: "x", Doc: "d", Stage: Preview}}, "registered twice"},
	} {
		if err := CheckFlags(tc.flags); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("CheckFlags(%+v) = %v, want %q", tc.flags, err, tc.want)
		}
	}
	if err := CheckFlags([]Flag{{Name: "x_2", Doc: "d", Stage: Preview}, {Name: "y", Doc: "d", Stage: Retired, Why: "w"}}); err != nil {
		t.Errorf("good flags: %v", err)
	}
	if got := Env("x_2"); got != "LOOPRAIL_FEATURE_X_2" {
		t.Errorf("Env = %q", got)
	}
}
