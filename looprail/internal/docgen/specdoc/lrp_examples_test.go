package specdoc

import (
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/lrp"
)

var tomlBlockRe = regexp.MustCompile("(?s)```toml\n(.*?)```")

// lrpFiles returns the TOML blocks of an LRP's examples, in order.
func lrpFiles(t *testing.T, number int) []string {
	t.Helper()
	for _, p := range embeddedLRPs(t).Proposals() {
		if p.Number != number {
			continue
		}
		var out []string
		for _, m := range tomlBlockRe.FindAllStringSubmatch(p.Body, -1) {
			out = append(out, m[1])
		}
		return out
	}
	t.Fatalf("no %s", lrp.ID(number))
	return nil
}

// LRP-0024's two files load as written, and fail at load as its text says.
func TestLRP0024ExamplesLoad(t *testing.T) {
	files := lrpFiles(t, 24)
	if len(files) != 2 {
		t.Fatalf("LRP-0024 has %d TOML examples, want build.toml and release.toml", len(files))
	}
	build, release := files[0], files[1]
	withBuild := map[string]string{"build.toml": build}
	swap := func(text, from, to string) string {
		t.Helper()
		if !strings.Contains(text, from) {
			t.Fatalf("the example has no %q", from)
		}
		return strings.Replace(text, from, to, 1)
	}
	got, err := checkExamples([]example{
		{Name: "build", TOML: "\n" + build},
		{Name: "release", TOML: "\n" + release, Files: withBuild},
		{
			Name: "no output", TOML: "\n" + swap(release, "outputs.archive }}", "outputs.nope }}"), Files: withBuild,
			Rule: "no-such-output", Err: `step "child" has no output "nope"`,
		},
		{
			Name: "not a value", TOML: "\n" + swap(release, "== 'full'", "== 'slow'"), Files: withBuild,
			Rule: "when-enum-value", Err: `"slow" is not one of the values of steps.child.outputs.mode (fast, full)`,
		},
		{
			Name: "from no step", TOML: "\n" + swap(build, "{{ steps.build.outputs.path }}", "{{ steps.gone.outputs.path }}"),
			Rule: "no-such-step", Err: `no step is named "gone"`,
		},
		{
			Name: "from no output", TOML: "\n" + swap(build, "{{ steps.build.outputs.path }}", "{{ steps.build.outputs.nope }}"),
			Rule: "no-such-output", Err: `step "build" has no output "nope"`,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Errorf("failures %v, want the four invalid examples", got)
	}
}
