package render

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

func TestResponsiveRunNavigation(t *testing.T) {
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	dir := t.TempDir()
	leaf := filepath.Join(dir, "leaf.toml")
	// The leaf's needs fan out, skip columns and loop back both ways, so
	// navigation.js checks page.js's layout of each kind of edge against Go's.
	if err := os.WriteFile(leaf, []byte(`[metadata]
spec_version = "0.1.0"
name = "nested-ticket"
[inputs.static]
ticket = { type = "string", description = "The ticket.", default = "1" }
[[step.ci]]
kind = "shell"
description = "Checks a nested ticket."
run = ["echo {{ inputs.ticket }}"]
[[step.lint]]
kind = "shell"
description = "Lints it."
needs = ["ci"]
run = ["true"]
[[step.vet]]
kind = "shell"
description = "Vets it."
needs = ["ci"]
run = ["true"]
[[step.join]]
kind = "shell"
description = "Joins the checks."
needs = ["lint", "vet"]
on_fail = "ci"
run = ["true"]
[[step.docs]]
kind = "shell"
description = "Checks the docs."
needs = ["ci"]
run = ["true"]
[[step.done]]
kind = "shell"
description = "Reports."
needs = ["join", "docs"]
on_fail = "lint"
max_loops = 3
run = ["true"]
`), 0600); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(dir, "child.toml")
	if err := os.WriteFile(child, []byte(`[metadata]
spec_version = "0.1.0"
name = "ticket"
[inputs.static]
title = { type = "string", description = "The ticket's title.", default = "" }
[[step.ci]]
kind = "shell"
description = "Checks a ticket."
run = ["echo {{ inputs.title }}"]
[[step.ticket]]
kind = "looprail"
description = "Runs the nested looprail."
looprail = "leaf.toml"
`), 0600); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(dir, "parent.toml")
	if err := os.WriteFile(parent, []byte(`[metadata]
spec_version = "0.1.0"
name = "wave-tickets"
[[step.w]]
kind = "looprail"
description = "Runs the nested looprail."
looprail = "child.toml"
`), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	page, err := Live(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("testdata/navigation.js")
	if err != nil {
		t.Fatal(err)
	}
	fixture := strings.Replace(string(page), "<head>", "<head><script>"+string(script)+"</script>", 1)
	file := filepath.Join(dir, "fixture.html")
	if err := os.WriteFile(file, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"360,800", "390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			// The deadline only catches a hung browser. It matches browse's:
			// under go test -race the CI runner is starved enough that one
			// size can take over 25 s to dump a page that passes in 2 s.
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			// On the CI runner the zygote's children never ping the browser, so
			// without --no-zygote Chromium can't start its GPU process and aborts.
			args := []string{"--headless", "--no-sandbox", "--no-zygote", "--disable-gpu", "--disable-dev-shm-usage", "--no-proxy-server", "--disable-extensions", "--user-data-dir=" + filepath.Join(dir, "profile-"+size), "--window-size=" + size, "--virtual-time-budget=20000", "--dump-dom"}
			if dest := os.Getenv("LOOPRAIL_SCREENSHOTS"); dest != "" {
				args = append(args, "--screenshot="+filepath.Join(dest, "looprail-"+size+".png"))
			}
			args = append(args, "file://"+file+"?screen="+os.Getenv("LOOPRAIL_SCREEN"))
			cmd := exec.CommandContext(ctx, browser, args...)
			// nix develop's LD_LIBRARY_PATH points a system Chromium at the wrong glibc.
			cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "LD_LIBRARY_PATH=") })
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("browser: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), `data-test="passed"`) {
				start := strings.Index(string(out), "<body")
				end := strings.Index(string(out), "<svg")
				if start >= 0 && end > start {
					t.Fatalf("interaction failed: %s", out[start:end])
				}
				t.Fatalf("browser did not complete checks: %.2000s", out)
			}
		})
	}
}
