package tui

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/muesli/termenv"

	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func endOf(t *testing.T, exit int, outputs map[string]any, steps ...events.Step) string {
	t.Helper()
	m := runmodel.New()
	for _, s := range steps {
		m.Apply(s)
	}
	m.Apply(events.Done{Event: "done", Exit: exit, Outputs: outputs})
	var out bytes.Buffer
	End(&out, m, exit, false)
	return out.String()
}

func built() events.Step {
	return events.Step{Event: "step", Step: "build", Status: "passed", Outputs: map[string]any{"path": "out/app"}}
}

// The end of a run lists the looprail's declared outputs by their names,
// whatever the exit, and the per-step table only for a passed run that
// declares none.
func TestTheEndListsTheDeclaredOutputs(t *testing.T) {
	for _, exit := range []int{0, 1} {
		shown := endOf(t, exit, map[string]any{"artifact": "out/app", "count": 3.0}, built())
		for _, want := range []string{"Outputs", "OUTPUT", "artifact  out/app", "count     3"} {
			if !strings.Contains(shown, want) {
				t.Errorf("exit %d: the end shows no %q:\n%s", exit, want, shown)
			}
		}
		if strings.Contains(shown, "STEP") {
			t.Errorf("exit %d: the end shows the per-step table beside the declared outputs:\n%s", exit, shown)
		}
	}
}

func TestTheEndFallsBackToEveryStepsOutputsOnlyForAPassedRun(t *testing.T) {
	if shown := endOf(t, 0, nil, built()); !strings.Contains(shown, "STEP") || !strings.Contains(shown, "out/app") {
		t.Errorf("a passed run with no [outputs] shows no step table:\n%s", shown)
	}
	if shown := endOf(t, 1, nil, built()); strings.Contains(shown, "Outputs") {
		t.Errorf("a failed run with no [outputs] shows outputs:\n%s", shown)
	}
}

// A value that does not fit a line is shown whole under the table, which
// says which it shortened.
func TestTheEndShowsALongValueWhole(t *testing.T) {
	long := "first line\n" + strings.Repeat("x", 200) + "\nlast line"
	shown := endOf(t, 0, map[string]any{"report": long}, built())
	if !strings.Contains(shown, "x…") || strings.Contains(shown, "…...") || !strings.Contains(shown, "report, whole:") {
		t.Errorf("the end does not say the value was shortened:\n%s", shown)
	}
	for _, want := range []string{"    first line", "    " + strings.Repeat("x", 200), "    last line"} {
		if !strings.Contains(shown, want) {
			t.Errorf("the end shows no whole line %q:\n%s", want, shown)
		}
	}
}

// The end of a run is painted only when the output package decides so, as
// the screen is: CLICOLOR=0 leaves it plain, FORCE_COLOR paints it off a
// terminal, and a caller that asks for no colour gets none.
func TestTheOutputPackageDecidesTheEndsColour(t *testing.T) {
	m := runmodel.New()
	m.Apply(built())
	m.Apply(events.Done{Event: "done"})
	for _, tc := range []struct {
		env     map[string]string
		color   bool
		painted bool
	}{
		{map[string]string{"FORCE_COLOR": "1"}, true, true},
		{map[string]string{"FORCE_COLOR": "1"}, false, false},
		{map[string]string{"CLICOLOR": "0"}, true, false},
		{map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"}, true, false},
	} {
		for _, k := range []string{"NO_COLOR", "FORCE_COLOR", "CLICOLOR"} {
			t.Setenv(k, tc.env[k])
		}
		var out bytes.Buffer
		End(&out, m, 0, tc.color)
		if got := strings.Contains(out.String(), "\x1b["); got != tc.painted {
			t.Errorf("under %v with color %v the end is painted: %v, want %v:\n%q", tc.env, tc.color, got, tc.painted, out.String())
		}
	}
}

// bigEye is the banner of a passed run, plain: the Big Eye robot with the
// box beside its first four lines, a space apart.
var bigEye = []string{
	".----------. +---------------------------+",
	"|''---...__| |  S U C C E S S F U L L Y  |",
	"|    .--.  | |  F I N I S H E D          |",
	"|   (o   ) | +---------------------------+",
	"|    '--'  |",
	"'----------'",
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestThePlainBannerIsTheBigEyeRobotBesideTheBox(t *testing.T) {
	got := banner(term.Painter(false), robotCodes(termenv.TrueColor))
	if strings.Join(got, "\n") != strings.Join(bigEye, "\n") {
		t.Errorf("the plain banner is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(bigEye, "\n"))
	}
	if shown := endOf(t, 0, nil); !strings.Contains(shown, strings.Join(bigEye, "\n")) || strings.Contains(shown, "\x1b[") {
		t.Errorf("a passed run without colour does not end with the plain banner:\n%s", shown)
	}
}

// Painted, the banner reads as the plain one with its escapes taken out,
// each span ends in a reset so none leaks into the box, and the parts are
// the logo's colours.
func TestThePaintedBannerIsTheLogosColours(t *testing.T) {
	for _, tc := range []struct {
		profile      termenv.Profile
		grey, orange string
	}{
		{termenv.TrueColor, "\x1b[38;2;169;167;171m", "\x1b[38;2;242;116;43m"},
		{termenv.ANSI256, "\x1b[38;5;248m", "\x1b[38;5;208m"},
		{termenv.ANSI, "\x1b[37m", "\x1b[33m"},
		{termenv.Ascii, "\x1b[37m", "\x1b[33m"},
	} {
		got := banner(term.Painter(true), robotCodes(tc.profile))
		if plain := sgr.ReplaceAllString(strings.Join(got, "\n"), ""); plain != strings.Join(bigEye, "\n") {
			t.Errorf("profile %v: the painted banner strips to\n%s", tc.profile, plain)
		}
		reset := "\x1b[0m"
		for _, want := range []string{
			tc.grey + ".----------." + reset,
			tc.orange + "|" + reset + tc.grey + "''---...__|" + reset + " " + term.Green + "|  " + reset,
			tc.orange + "|" + reset + "    " + term.Bold + ".--." + reset + "  " + tc.orange + "|" + reset,
			term.Bold + "(" + reset + tc.orange + "o" + reset + "   " + term.Bold + ")" + reset,
			tc.orange + "'----------'" + reset,
		} {
			if !strings.Contains(strings.Join(got, "\n"), want) {
				t.Errorf("profile %v: the painted banner has no %q:\n%q", tc.profile, want, got)
			}
		}
	}
}
