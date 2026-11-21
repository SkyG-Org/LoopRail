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

const forEachLooprail = `[metadata]
spec_version = "0.1.0"
name = "checks"
[[step.list]]
kind = "shell"
description = "Lists the checks."
run = ["true"]
[step.list.outputs]
checks = { type = "list", description = "The checks.", items = { name = { type = "string" } } }
[[step.check]]
kind = "shell"
description = "Runs one check."
needs = ["list"]
for_each = "{{ steps.list.outputs.checks }}"
run = ["echo {{ each.name }}"]
`

func loadForEach(t *testing.T) *spec.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "checks.toml")
	if err := os.WriteFile(path, []byte(forEachLooprail), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestForEachStepIsNestedOnTheLivePageOnly(t *testing.T) {
	f := loadForEach(t)
	live, err := Live(f, ".")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(live), `nest" transform`) || !strings.Contains(string(live), ` data-foreach`) || !strings.Contains(string(live), `href="#icon-foreach"`) {
		t.Error("the live page does not draw the for_each step as a nested box with its icon")
	}
	static, err := HTML(f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(static), " nest\"") || !strings.Contains(string(static), `href="#icon-foreach"`) {
		t.Error("the static page nests the for_each step, or leaves its icon out")
	}
}

func TestForEachItemsAreBoxesWithTheirOwnDetails(t *testing.T) {
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	page, err := Live(loadForEach(t), ".")
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("testdata/foreach.js")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "fixture.html")
	fixture := strings.Replace(string(page), "<head>", "<head><script>"+string(script)+"</script>", 1)
	if err := os.WriteFile(file, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	// The deadline and --no-zygote: see TestResponsiveRunNavigation.
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, "--headless", "--no-sandbox", "--no-zygote", "--disable-gpu", "--disable-dev-shm-usage", "--no-proxy-server", "--disable-extensions", "--user-data-dir="+filepath.Join(dir, "profile"),
		"--window-size=1440,1000", "--virtual-time-budget=20000", "--dump-dom", "file://"+file)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "LD_LIBRARY_PATH=") })
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), `data-test="passed"`) {
		start, end := strings.Index(string(out), "<body"), strings.Index(string(out), "<svg")
		if start >= 0 && end > start {
			t.Fatalf("interaction failed: %s", out[start:end])
		}
		t.Fatalf("browser did not complete checks: %.2000s", out)
	}
}
