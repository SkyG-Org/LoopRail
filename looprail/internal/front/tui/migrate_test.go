package tui

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

const (
	offerEvent = `{"event":"migrate","file":"ship.toml","from_version":"0.10.0","to_version":"1.0.0","files":[` +
		`{"path":"ship.toml","version":"0.10.0","automatic":14,"by_hand":0,"diff":"--- ship.toml\n+++ ship.toml\n@@ -1 +1 @@\n-spec_version = \"0.10.0\"\n+spec_version = \"1.0.0\"\n","tracked":true,"writable":true},` +
		`{"path":"review.toml","version":"0.10.0","step":"code/review","automatic":6,"by_hand":0,"diff":"--- review.toml\n+++ review.toml\n","tracked":true,"dirty":true,"backup":"review.toml.bak","writable":false}]}`
	byHandEvent = `{"event":"migrate","file":"ship.toml","from_version":"0.10.0","to_version":"1.0.0","files":[` +
		`{"path":"ship.toml","version":"0.10.0","automatic":6,"by_hand":1,"tracked":true,"writable":true,` +
		`"places":[{"fix":"llm-removed-provider","text":"Replace an llm row of a removed provider.","field":"agents.reviewer.llm[0].provider","line":12}]}]}`
	starting = `{"event":"run","state":"starting"}`
)

// The offer comes before the design: the box draws it on every line the
// view would have, each file with its counts, and its three choices; d
// shows the first file's diff and Esc goes back. Once the reply is sent,
// the design brings back the run view.
func TestTheOfferIsAScreenOfItsOwnUntilTheDesignComes(t *testing.T) {
	d := drive(t, 120, starting, offerEvent)
	d.after(time.Second)
	if !d.a.boxed || d.a.st.Focus != "requests" {
		t.Fatalf("the box has the keys %v, the focus is on %q", d.a.boxed, d.a.st.Focus)
	}
	screen := d.screen()
	for _, want := range []string{"Update the looprail before it runs", "ship.toml loads files as old as spec 0.10.0; this looprail reads 1.x.",
		"ship.toml    14 automatic, 0 by hand  the looprail", "review.toml  6 automatic, 0 by hand  run by step code/review",
		"tracked by git, with uncommitted changes · backed up to review.toml.bak first", "review.toml cannot be written",
		"[u] update the files and start the run", "[d] show the diff", "[c] cancel", "u update the files and start the run"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the offer shows no %q:\n%s", want, screen)
		}
	}
	if rows := len(d.a.dock(120, 28)); rows < 26 {
		t.Errorf("the offer takes %d of 28 rows, want them all", rows)
	}
	d.press("d")
	if screen := d.screen(); !strings.Contains(screen, "Diff 1 of 2 · ship.toml") || !strings.Contains(screen, `+spec_version = "1.0.0"`) {
		t.Errorf("d shows no diff of the first file:\n%s", screen)
	}
	d.press(">")
	if screen := d.screen(); !strings.Contains(screen, "Diff 2 of 2 · review.toml") {
		t.Errorf("> shows no diff of the next file:\n%s", screen)
	}
	d.press("esc")
	if screen := d.screen(); !strings.Contains(screen, "[c] cancel") || strings.Contains(screen, "Diff ") {
		t.Errorf("esc does not go back to the offer:\n%s", screen)
	}
	d.press("u")
	if d.requests().sent["migrate"] == "" {
		t.Fatal("u sent no reply")
	}
	d.feed(designed)
	if rows := len(d.a.dock(120, 28)); rows > 24 {
		t.Errorf("after the design the box still takes %d of 28 rows", rows)
	}
	if screen := d.screen(); !strings.Contains(screen, "approve") {
		t.Errorf("after the design the screen shows no run view:\n%s", screen)
	}
}

// With a step left by hand the offer lists the place with its guide step,
// and u stops after the update.
func TestAPlaceLeftByHandIsListedAndUpdateReadsAsStop(t *testing.T) {
	d := drive(t, 120, starting, byHandEvent)
	d.after(time.Second)
	screen := d.screen()
	for _, want := range []string{"left by hand:", "line 12, agents.reviewer.llm[0].provider: Replace an llm row", "(guide step llm-removed-",
		"[u] update what is automatic and stop"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the offer shows no %q:\n%s", want, screen)
		}
	}
}

// An offer taller than the screen keeps its choices on the last line, and
// the arrows scroll down to the files it could not show.
func TestATallOfferScrollsAndKeepsItsChoices(t *testing.T) {
	var files []string
	for i := range 40 {
		files = append(files, fmt.Sprintf(`{"path":"f%02d.toml","version":"0.10.0","automatic":1,"by_hand":0,"writable":true}`, i))
	}
	tall := `{"event":"migrate","file":"f00.toml","from_version":"0.10.0","to_version":"1.0.0","files":[` + strings.Join(files, ",") + `]}`
	d := drive(t, 120, starting, tall)
	d.after(time.Second)
	screen := d.screen()
	for _, want := range []string{"f00.toml", "↑/↓ scroll", "[c] cancel"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the tall offer shows no %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "f39.toml") {
		t.Fatalf("the offer fits the screen, the test needs a taller one:\n%s", screen)
	}
	d.press("G")
	if screen := d.screen(); !strings.Contains(screen, "f39.toml") || !strings.Contains(screen, "[c] cancel") {
		t.Errorf("G does not scroll to the last file with the choices in sight:\n%s", screen)
	}
}

func TestUpdateAndCancelSendTheMigrateReply(t *testing.T) {
	for key, want := range map[string]bool{"u": true, "c": false} {
		replies, _ := answering(t, []string{starting, offerEvent}, 1, press(key))
		got, _ := replies[0]["migrate"].(map[string]any)
		if got["update"] != want || len(got) != 1 {
			t.Errorf("%s sent %v, want update %v", key, replies[0], want)
		}
	}
}

// A run that ends at the offer says so at its end, with each place left by
// hand, and the printer writes a line for the offer.
func TestARunThatEndsAtTheOfferSaysSo(t *testing.T) {
	migrated := `{"event":"migrated","file":"ship.toml","to_version":"1.0.0","files":[{"path":"ship.toml","by_hand":1}],"by_hand":1}`
	for _, tc := range []struct {
		events      []string
		exit        int
		want, never string
	}{
		{[]string{offerEvent}, 130, "the offer to update ship.toml and 1 more file from spec 0.10.0 to 1.0.0 was cancelled: nothing was written", "check the files"},
		{[]string{offerEvent}, 2, "the run ended at the offer to update ship.toml and 1 more file from spec 0.10.0 to 1.0.0 before the update was confirmed; check the files", "nothing was written"},
		{[]string{byHandEvent, migrated}, 2, "ship.toml: line 12, agents.reviewer.llm[0].provider: Replace an llm row", "nothing was written"},
	} {
		want := tc.want
		dir := t.TempDir()
		w, err := rundir.OpenEvents(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range append(append([]string{starting}, tc.events...), fmt.Sprintf(`{"event":"done","exit":%d}`, tc.exit)) {
			if err := w.Write([]byte(l)); err != nil {
				t.Fatal(err)
			}
		}
		w.Close()
		run, err := Ended(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		End(&out, run, tc.exit, false)
		if !strings.Contains(out.String(), want) {
			t.Errorf("exit %d: the end shows no %q:\n%s", tc.exit, want, out.String())
		}
		if strings.Contains(out.String(), tc.never) {
			t.Errorf("exit %d: the end says %q:\n%s", tc.exit, tc.never, out.String())
		}
	}
	var out bytes.Buffer
	p := newPrinter(&out, time.Now)
	d := drive(t, 120, starting, offerEvent)
	p.Changed(d.a.st.Run, d.a.st.Change)
	if want := "run  offers to update ship.toml and 1 more file from spec 0.10.0 to 1.0.0: 20 automatic, 0 by hand"; !strings.Contains(out.String(), want) {
		t.Errorf("the printer wrote no %q:\n%s", want, out.String())
	}
	two := &events.Migrate{File: "a.toml", From: "0.10.0", To: "1.0.0", Files: []events.MigrateFile{{Path: "a.toml"}, {Path: "b.toml"}, {Path: "c.toml"}}}
	if got, want := offerFiles(two), "a.toml and 2 more files from spec 0.10.0 to 1.0.0"; got != want {
		t.Errorf("the offer names %q, want %q", got, want)
	}
}

// An offer replaced by one with no files while a diff shows has no file to
// move to: the keys that move between files go back to the offer.
func TestAnOfferWithNoFilesMovesToNoDiff(t *testing.T) {
	for _, key := range []string{">", "<", "tab", "shift+tab", "left", "right"} {
		d := drive(t, 120, starting, offerEvent)
		d.after(time.Second)
		d.press("d")
		d.feed(`{"event":"migrate","file":"ship.toml","from_version":"0.10.0","to_version":"1.0.0","files":[]}`)
		d.press(key)
		if screen := d.screen(); strings.Contains(screen, "Diff ") || !strings.Contains(screen, "[c] cancel") {
			t.Errorf("%s does not go back to the offer:\n%s", key, screen)
		}
	}
}

// On a narrow screen a long path wraps onto the lines below, in the first
// line of the offer and in its file's line, instead of being cut.
func TestALongPathInTheOfferWraps(t *testing.T) {
	long := "looprails/a/rather/deeply/nested/folder/of/the/repository/ship.toml"
	m := &events.Migrate{File: long, From: "0.10.0", To: "1.0.0", Files: []events.MigrateFile{{Path: long, Automatic: 3, Writable: new(true)}}}
	body := offerBody(m, 40)
	var lines []string
	for _, l := range body[:len(body)-1] { // the last line is the choices
		l = plain(l)
		if n := len([]rune(l)); n > 40 {
			t.Errorf("a line is %d wide, past 40: %q", n, l)
		}
		lines = append(lines, strings.TrimSpace(l))
	}
	// Where a line breaks drops its space, so the lines are read without any.
	joined := strings.ReplaceAll(strings.Join(lines, ""), " ", "")
	for _, want := range []string{long + "loadsfilesasoldasspec0.10.0", long + "3automatic"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the offer shows no whole %q:\n%s", want, strings.Join(lines, "\n"))
		}
	}
}

// The files that will not load once updated are listed after the files
// to update, each with why.
func TestTheOfferListsTheFilesThatWillNotLoad(t *testing.T) {
	ev := `{"event":"migrate","file":"ship.toml","from_version":"0.10.0","to_version":"1.0.0","files":[` +
		`{"path":"ship.toml","version":"0.10.0","automatic":2,"by_hand":0}],"warnings":[` +
		`{"path":"deploy.toml","step":"ship","kind":"newer","version":"9.0.0","messages":["above 1.0.0: no migrator takes a file back"]},` +
		`{"path":"ship.toml","kind":"does_not_load","version":"0.10.0","messages":["step.bad: kind nope is no kind"]}]}`
	d := drive(t, 120, starting, ev)
	d.after(time.Second)
	screen := d.screen()
	for _, want := range []string{"Still does not load once updated:",
		"! deploy.toml is spec 9.0.0 (run by step ship), above 1.0.0: no migrator takes a file back",
		"! ship.toml does not load once updated:", "step.bad: kind nope is no kind"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the offer shows no %q:\n%s", want, screen)
		}
	}
	if files, warn := strings.Index(screen, "2 automatic"), strings.Index(screen, "Still does not load"); files < 0 || warn < files {
		t.Errorf("the warnings are not after the files:\n%s", screen)
	}
}
