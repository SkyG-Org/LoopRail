package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// addNode adds n to the built tree, under its parent, and takes it out
// when t ends. No real alias exists yet, so the tests register their own.
func addNode(t *testing.T, n *node) {
	t.Helper()
	built()
	n.path = n.name
	siblings := &cmdTree.roots
	if n.parent != "" {
		n.up = cmdTree.byPath[n.parent]
		n.path = n.up.path + " " + n.name
		siblings = &n.up.children
	}
	nodes, before := cmdTree.nodes, *siblings
	cmdTree.nodes = append(slices.Clone(nodes), n)
	*siblings = append(slices.Clone(before), n)
	cmdTree.byPath[n.path] = n
	t.Cleanup(func() {
		cmdTree.nodes, *siblings = nodes, before
		delete(cmdTree.byPath, n.path)
	})
}

// deprecatedTree registers zz-group zz-new, which prints its arguments and
// exits 3, with the alias zz-old and the removed alias zz-gone;
// zz-retired, replaced by zz-group zz-new, and zz-moved, replaced by it
// until a date; and the quiet zz-quiet, with the alias zz-hush.
func deprecatedTree(t *testing.T) {
	addNode(t, &node{name: "zz-group", summary: "A test group."})
	addNode(t, &node{
		name: "zz-new", parent: "zz-group", summary: "A test command.",
		run: func(c *call) int {
			fmt.Fprintln(c.stdout, "ran", strings.Join(c.args, " "))
			return 3
		},
		aliases: []alias{{path: "zz-old", until: "2027-03-01"}, {path: "zz-gone", removed: true}},
	})
	addNode(t, &node{name: "zz-retired", summary: "A replaced test command.", replacedBy: "zz-group zz-new", run: func(*call) int { return 0 }})
	addNode(t, &node{name: "zz-moved", summary: "A replaced test command with a date.", replacedBy: "zz-group zz-new", until: "2027-03-01", run: func(*call) int { return 0 }})
	addNode(t, &node{name: "zz-quiet", summary: "A quiet test command.", quiet: true, run: func(*call) int { return 0 }, aliases: []alias{{path: "zz-hush", until: "2027-03-01"}}})
}

// deprecationRun runs args with a home of its own, with stderr a terminal
// when terminal is set, and is the exit code, stdout, stderr and the
// command event.
func deprecationRun(t *testing.T, home string, terminal bool, args ...string) (int, string, string, telemetry.CommandEvent) {
	t.Helper()
	var out, errOut bytes.Buffer
	saved := deprecationTerminal
	deprecationTerminal = func(w io.Writer) bool { return terminal && w == &errOut }
	t.Cleanup(func() { deprecationTerminal = saved })
	env := environ{vars: []string{"HOME=" + home}, wd: t.TempDir()}
	var ev telemetry.CommandEvent
	code := dispatch(context.Background(), env, args, strings.NewReader(""), &out, &errOut, &ev)
	return code, out.String(), errOut.String(), ev
}

const zzHint = `looprail: "zz-old" is now "zz-group zz-new"; the old name works until 2027-03-01.` + "\n"

// An alias runs its command, and at a terminal hints at the new name once
// a day for each old name.
func TestAliasHintsOnceADayAtATerminal(t *testing.T) {
	deprecatedTree(t)
	home := t.TempDir()
	code, out, errOut, _ := deprecationRun(t, home, true, "zz-old", "a")
	if code != 3 || out != "ran a\n" || errOut != zzHint {
		t.Fatalf("first call: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	code, out, errOut, _ = deprecationRun(t, home, true, "zz-old", "a")
	if code != 3 || out != "ran a\n" || errOut != "" {
		t.Errorf("second call: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	code, _, errOut, _ = deprecationRun(t, home, true, "zz-retired")
	if want := `looprail: "zz-retired" is now "zz-group zz-new".` + "\n"; code != 0 || errOut != want {
		t.Errorf("replaced command: exit %d, stderr %q, want %q", code, errOut, want)
	}
	code, _, errOut, _ = deprecationRun(t, home, true, "zz-moved")
	if want := `looprail: "zz-moved" is now "zz-group zz-new"; the old name works until 2027-03-01.` + "\n"; code != 0 || errOut != want {
		t.Errorf("replaced command with a date: exit %d, stderr %q, want %q", code, errOut, want)
	}
}

// Piped, an alias prints what the command prints and nothing else, and a
// quiet command never hints, even at a terminal.
func TestAliasHintIsOffPipedAndForQuietCommands(t *testing.T) {
	deprecatedTree(t)
	home := t.TempDir()
	wantCode, wantOut, wantErr, _ := deprecationRun(t, home, false, "zz-group", "zz-new", "a")
	code, out, errOut, _ := deprecationRun(t, home, false, "zz-old", "a")
	if code != wantCode || out != wantOut || errOut != wantErr {
		t.Errorf("piped alias: exit %d, stdout %q, stderr %q; the command gives %d, %q, %q", code, out, errOut, wantCode, wantOut, wantErr)
	}
	if code, _, errOut, _ := deprecationRun(t, home, true, "zz-hush"); code != 0 || errOut != "" {
		t.Errorf("quiet alias: exit %d, stderr %q", code, errOut)
	}
}

// The command event names the current command, with the old name only
// when one called it.
func TestAliasIsRecordedInTheCommandEvent(t *testing.T) {
	deprecatedTree(t)
	home := t.TempDir()
	for _, c := range []struct {
		args  []string
		alias string
	}{
		{[]string{"zz-old"}, "zz-old"},
		{[]string{"zz-gone"}, "zz-gone"},
		{[]string{"zz-retired"}, "zz-retired"},
		{[]string{"zz-group", "zz-new"}, ""},
	} {
		_, _, _, ev := deprecationRun(t, home, false, c.args...)
		if ev.Command != "zz-group" || ev.Alias != c.alias {
			t.Errorf("%q: command %q, alias %q", c.args, ev.Command, ev.Alias)
		}
		b, _ := json.Marshal(ev)
		if strings.Contains(string(b), `"alias"`) != (c.alias != "") {
			t.Errorf("%q: event %s", c.args, b)
		}
	}
}

// A removed alias runs nothing, exits 2 and names the new command.
func TestRemovedAliasNamesTheNewCommand(t *testing.T) {
	deprecatedTree(t)
	code, out, errOut, _ := deprecationRun(t, t.TempDir(), true, "zz-gone", "a")
	if want := `looprail: "zz-gone" is now "zz-group zz-new"` + "\n"; code != 2 || out != "" || errOut != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, out, errOut, want)
	}
}

// help and help --json of an old name show the current command.
func TestHelpOfAnAliasShowsTheCurrentCommand(t *testing.T) {
	deprecatedTree(t)
	home := t.TempDir()
	_, want, _, _ := deprecationRun(t, home, false, "help", "zz-group", "zz-new")
	_, wantJSON, _, _ := deprecationRun(t, home, false, "help", "--json", "zz-group", "zz-new")
	for _, old := range []string{"zz-old", "zz-gone"} {
		code, out, errOut, _ := deprecationRun(t, home, false, "help", old)
		if code != 0 || out != want || !strings.HasPrefix(out, "looprail zz-group zz-new ") || errOut != "" {
			t.Errorf("help %s: exit %d, stdout %q, stderr %q", old, code, out, errOut)
		}
		code, out, _, _ = deprecationRun(t, home, false, "help", "--json", old)
		if code != 0 || out != wantJSON {
			t.Errorf("help --json %s: exit %d, stdout %q, want %q", old, code, out, wantJSON)
		}
	}
}
