package runner

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// A looprail that sets a deprecated field gets a looprail: warning: line on
// stderr as the run starts, and still runs.
func TestRunWarnsOfADeprecatedField(t *testing.T) {
	table := spec.DeprecatedTable
	t.Cleanup(func() { spec.DeprecatedTable = table })
	spec.DeprecatedTable = maps.Clone(table)
	spec.DeprecatedTable["step.run"] = spec.Deprecated{Version: "0.1.0", LRP: 7, Use: "a script"}
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.toml")
	const looprail = `
[metadata]
spec_version = "1.0.0"
name = "hello"

[[step.hello]]
kind = "shell"
description = "Greets them."
run = ["true"]
`
	if err := os.WriteFile(path, []byte(looprail), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Path: path, Dir: filepath.Join(dir, "run"), Inputs: "{}"}
	var stderr strings.Builder
	code := runFile(context.Background(), opts, nil, &plainFront{}, &stderr, &stderr, nil, newRunTelemetry(opts.Via))
	want := "looprail: warning: step.hello.run is deprecated since 0.1.0 (LRP-0007); use a script\n"
	if code != 0 || !strings.Contains(stderr.String(), want) {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}
