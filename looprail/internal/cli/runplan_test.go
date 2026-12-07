package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
)

// countPlans has opts plan through migrate.Plan, and counts the plans of
// each path.
func countPlans(opts *runOptions) map[string]int {
	plans := map[string]int{}
	opts.planned = &runPlan{plan: func(path string, o migrate.Options) (*migrate.Result, error) {
		plans[path]++
		return migrate.Plan(path, o)
	}}
	return plans
}

func TestRunPlansTheUpdateOnce(t *testing.T) {
	ctx := context.Background()

	t.Run("no mode flag, then the web page", func(t *testing.T) {
		atTerminal(t)
		noCI(t)
		path := filepath.Join(t.TempDir(), "broken.toml")
		writeFile(t, path, brokenLooprail)
		opts := runOptions{path: path}
		plans := countPlans(&opts)
		var out bytes.Buffer
		if code, ok := offerBeforeMode(ctx, opts, strings.NewReader(""), &out, &out); !ok {
			t.Fatalf("offerBeforeMode stopped the run with %d:\n%s", code, out.String())
		}
		opts.web = true
		if opensForUpdate(opts) {
			t.Error("the page opens for an update no plan makes")
		}
		if plans[path] != 1 {
			t.Errorf("planned %s %d times, want once", path, plans[path])
		}
	})

	t.Run("--web", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hello.toml")
		writeFile(t, path, oldHello)
		opts := runOptions{path: path, web: true}
		plans := countPlans(&opts)
		if _, ok := offerBeforeMode(ctx, opts, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}); !ok {
			t.Fatal("offerBeforeMode stopped run --web")
		}
		if !opensForUpdate(opts) {
			t.Error("the page does not open for the update")
		}
		if plans[path] > 1 {
			t.Errorf("planned %s %d times, want at most once", path, plans[path])
		}
	})

	t.Run("--tui", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hello.toml")
		writeFile(t, path, oldHello)
		opts := runOptions{path: path, tui: true}
		plans := countPlans(&opts)
		if _, ok := offerBeforeMode(ctx, opts, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}); !ok {
			t.Fatal("offerBeforeMode stopped run --tui")
		}
		var stderr bytes.Buffer
		if code := runTUI(ctx, opts, strings.NewReader(""), &bytes.Buffer{}, &stderr); code != 2 {
			t.Errorf("exit %d, want 2", code)
		}
		if !strings.Contains(stderr.String(), "is of an older spec major") {
			t.Errorf("no update named in\n%s", stderr.String())
		}
		if plans[path] > 1 {
			t.Errorf("planned %s %d times, want at most once", path, plans[path])
		}
	})
}
