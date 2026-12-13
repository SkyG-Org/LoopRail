package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/gittest"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
)

// atTerminal has the commands take stdin and stdout for terminals.
func atTerminal(t *testing.T) {
	t.Helper()
	real := promptTerminals
	promptTerminals = func(io.Reader, io.Writer) bool { return true }
	t.Cleanup(func() { promptTerminals = real })
}

// typed runs the command args with stdin holding typed.
func typed(t *testing.T, typed string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(context.Background(), args, strings.NewReader(typed), &out, &errOut)
	return code, out.String(), errOut.String()
}

const offerChoices = "[u] update the files   [d] show the diff   [c] cancel"

func TestValidateOfferUpdates(t *testing.T) {
	atTerminal(t)
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	code, out, errOut := typed(t, "u\n", "validate", path)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q\n%s", code, errOut, out)
	}
	for _, want := range []string{
		path + " is spec 0.10.0; this looprail reads 1.x.\nIt can be updated to " + lastGuide + ":\n",
		"1 automatic, 0 by hand",
		offerChoices,
		"updated " + path + " to spec " + lastGuide + ", with a copy in " + path + ".0.10.0.bak",
		path + " is valid",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if !strings.Contains(readText(t, path), "spec_version = \""+lastGuide+"\" # the old spec") {
		t.Error("the file was not updated")
	}
}

func TestValidateOfferDiffThenCancel(t *testing.T) {
	atTerminal(t)
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	code, out, errOut := typed(t, "d\nc\n", "validate", path)
	if code != 2 || strings.Count(out, offerChoices) != 2 || !strings.Contains(out, "+spec_version = \""+lastGuide+"\" # the old spec") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "Nothing was changed.") || !strings.Contains(errOut, "looprail: "+path+" is not valid") {
		t.Errorf("no cancel, or not the errors of today:\n%s\nstderr:\n%s", out, errOut)
	}
	if readText(t, path) != oldHello {
		t.Error("the file changed after c")
	}
}

func TestValidateNoTerminalAsksNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	code, out, errOut := typed(t, "u\n", "validate", path)
	if code != 2 || out != "" || !strings.Contains(errOut, "Run looprail migrate "+path+" to update it to spec "+lastGuide+".\n") {
		t.Errorf("exit %d, stdout %q\n%s", code, out, errOut)
	}
	if readText(t, path) != oldHello {
		t.Error("the file changed with no terminal")
	}

	atTerminal(t)
	code, out, _ = typed(t, "u\n", "validate", "--json", path)
	if code != 2 || strings.Contains(out, offerChoices) || strings.Contains(out, "looprail migrate") || readText(t, path) != oldHello {
		t.Errorf("--json: exit %d\n%s", code, out)
	}
}

func TestOfferByHandUpdatesWhatIsAutomaticAndStops(t *testing.T) {
	atTerminal(t)
	dir := t.TempDir()
	child := filepath.Join(dir, "local.toml")
	main := filepath.Join(dir, "main.toml")
	writeFile(t, child, oldOllama)
	writeFile(t, main, oldRunner(child))
	code, out, _ := typed(t, "u\n", "validate", main)
	for _, want := range []string{
		main + " is spec 0.10.0",
		"1 automatic, 1 by hand   (run by step code)",
		child + ":10  agents.local.llm[1]",
		"guide step llm-removed-provider:",
		"[u] update what is automatic and stop   [d] show the diff   [c] cancel",
		"Change the places left by hand",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if code != 2 || strings.Contains(out, " is valid") {
		t.Errorf("exit %d", code)
	}
	if !strings.Contains(readText(t, child), "spec_version = \""+lastGuide+"\"") || !strings.Contains(readText(t, child), `provider = "ollama"`) {
		t.Errorf("the automatic steps were not written, or a step by hand was:\n%s", readText(t, child))
	}
}

// A path that cannot be planned does not keep the offer, or the hint, from
// the files that can: the offer names it, a file above the spec and what
// still fails to load once a file is updated.
func TestOfferNamesWhatItLeavesAndWhatStillFails(t *testing.T) {
	dir := t.TempDir()
	missing, broken, newer := filepath.Join(dir, "missing.toml"), filepath.Join(dir, "broken.toml"), filepath.Join(dir, "newer.toml")
	brokenText := oldHello + "\n[[step.bad]]\nkind = \"nope\"\ndescription = \"Is no kind.\"\n"
	writeFile(t, broken, brokenText)
	writeFile(t, newer, strings.Replace(oldHello, `"0.10.0"`, `"9.0.0"`, 1))
	cannot := missing + " cannot be updated: "
	above := newer + " is spec 9.0.0, above " + spec.Version + ": no migrator takes a file back"

	var out bytes.Buffer
	updated, hint := newMigrateAsk(t.Context(), strings.NewReader("c\n"), &out, &out, false, true).offer(dir, missing, broken, newer)
	if updated || !strings.Contains(hint, cannot) || !strings.Contains(hint, above) || !strings.HasSuffix(hint, "Run looprail migrate "+dir+" to update it to spec "+lastGuide+".\n") {
		t.Errorf("hint: updated %v\n%s", updated, hint)
	}

	atTerminal(t)
	updated, hint = newMigrateAsk(t.Context(), strings.NewReader("c\n"), &out, &out, true, true).offer(dir, missing, broken, newer)
	for _, want := range []string{offerChoices, cannot, above, broken + " does not load once updated:\n", "Nothing was changed."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	if updated || hint != "" || readText(t, broken) != brokenText {
		t.Errorf("after c: updated %v, hint %q, or the file changed", updated, hint)
	}
}

func TestOfferNamesUncommittedAndUnwritableFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes any file")
	}
	gittest.Isolate(t)
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v: %v\n%s", args, err, out)
		}
	}
	tracked := filepath.Join(dir, "tracked.toml")
	locked := filepath.Join(dir, "locked.toml")
	writeFile(t, tracked, oldHello)
	git("init", "-q")
	git("add", "tracked.toml")
	git("commit", "-q", "-m", "x")
	writeFile(t, tracked, oldHello+"\n")
	writeFile(t, locked, oldHello)
	if err := os.Chmod(locked, 0o444); err != nil {
		t.Fatal(err)
	}
	atTerminal(t)
	code, out, _ := typed(t, "c\n", "render", "--out", filepath.Join(dir, "page.html"), dir)
	if strings.Contains(out, offerChoices) {
		t.Errorf("render --out asked:\n%s", out)
	}
	if code != 2 {
		t.Errorf("render --out: exit %d", code)
	}
	code, out, _ = typed(t, "c\n", "render", "--raw", dir)
	if strings.Contains(out, offerChoices) || code != 2 {
		t.Errorf("render --raw: exit %d, asked", code)
	}

	var stdout, stderr bytes.Buffer
	code = renderWith(context.Background(), []string{dir}, &stdout, &stderr, renderHooks{stdin: strings.NewReader("c\n"), open: func(string) error { return nil }})
	out = stdout.String()
	for _, want := range []string{
		offerChoices,
		tracked + " has changes git has not committed.",
		locked + " cannot be written.",
		"Nothing was changed.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if code != 2 || readText(t, locked) != oldHello {
		t.Errorf("render after c: exit %d", code)
	}
}

// The text offer and the runner's offer agree on which file cannot be
// written: a locked file, and a writable file in a locked folder.
func TestOfferWritableMatchesRunner(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes any file")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked.toml")
	writeFile(t, locked, oldHello)
	if err := os.Chmod(locked, 0o444); err != nil {
		t.Fatal(err)
	}
	ro := filepath.Join(dir, "ro")
	inLocked := filepath.Join(ro, "free.toml")
	writeFile(t, inLocked, oldHello)
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o755) })

	r := planAll([]string{locked, inLocked})
	if r == nil {
		t.Fatal("no plan")
	}
	cli := offerEvent(r, locked)
	run := runner.MigrateEvent(r, locked)
	runner.NoteWrites(&run)
	if len(cli.Files) != 2 || len(run.Files) != 2 {
		t.Fatalf("files: cli %d, runner %d", len(cli.Files), len(run.Files))
	}
	for i, f := range cli.Files {
		if f.Writable == nil || run.Files[i].Writable == nil || *f.Writable || *run.Files[i].Writable {
			t.Errorf("%s: cli writable %v, runner %v, want false in both", f.Path, f.Writable, run.Files[i].Writable)
		}
	}

	var out bytes.Buffer
	offerUpdate(t.Context(), strings.NewReader("c\n"), &out, &out, r, locked, "")
	for _, want := range []string{locked + " cannot be written.", inLocked + " cannot be written."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}

	// A file that can be written is writable in the text offer, and the
	// runner's own offer of it, in a run, says so too and writes it.
	free := filepath.Join(t.TempDir(), "free.toml")
	writeFile(t, free, oldHello)
	if ev := offerEvent(planAll([]string{free}), free); len(ev.Files) != 1 || ev.Files[0].Writable == nil || !*ev.Files[0].Writable {
		t.Fatalf("the text offer of %s: %+v", free, ev.Files)
	}
	s := start(t, nil, "run", "--std", "--offer-migrate", "--dir", filepath.Join(t.TempDir(), "run"), free, "{}")
	ev := s.next()
	files, _ := ev["files"].([]any)
	if ev["event"] != "migrate" || len(files) != 1 {
		t.Fatalf("the first event is not the offer of one file: %v", ev)
	}
	if f, _ := files[0].(map[string]any); f["writable"] != true {
		t.Errorf("the runner's offer of %s: %v", free, f)
	}
	s.send(`{"migrate": {"update": true}}`)
	if code := s.exit(); code != 0 || !strings.Contains(readText(t, free), "spec_version = \""+lastGuide+"\"") {
		t.Errorf("the runner did not write %s: exit %d\n%s", free, code, s.stderr)
	}
}

// The backup the text offer's event names is the copy the update makes.
func TestOfferBackupIsTheCopyMade(t *testing.T) {
	gittest.Isolate(t)
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	r := planAll([]string{path})
	ev := offerEvent(r, path)
	if len(ev.Files) != 1 || ev.Files[0].Backup != path+".0.10.0.bak" {
		t.Fatalf("backup: %+v", ev.Files)
	}
	var out bytes.Buffer
	if offerUpdate(t.Context(), strings.NewReader("u\n"), &out, &out, r, path, "") != offerUpdated {
		t.Fatalf("not updated:\n%s", out.String())
	}
	if !strings.Contains(out.String(), ", with a copy in "+ev.Files[0].Backup+"\n") || readText(t, ev.Files[0].Backup) != oldHello {
		t.Errorf("the copy is not %s:\n%s", ev.Files[0].Backup, out.String())
	}
}

// A file run by a step of a step is named by its step path, in the offer
// and in the lines of the files it does not update.
func TestOfferNamesTheStepPath(t *testing.T) {
	atTerminal(t)
	dir := t.TempDir()
	leaf := filepath.Join(dir, "leaf.toml")
	newer := filepath.Join(dir, "newer.toml")
	mid := filepath.Join(dir, "mid.toml")
	main := filepath.Join(dir, "main.toml")
	writeFile(t, leaf, oldHello)
	writeFile(t, newer, strings.Replace(oldHello, `"0.10.0"`, `"9.0.0"`, 1))
	midText := strings.Replace(oldRunner(leaf), "[[step.code]]", "[[step.review]]", 1) +
		fmt.Sprintf("\n[[step.check]]\nkind = \"looprail\"\ndescription = \"Runs another.\"\nlooprail = %q\n", newer)
	writeFile(t, mid, midText)
	writeFile(t, main, oldRunner(mid))
	above := newer + " is spec 9.0.0 (run by step code/check), above " + spec.Version

	_, out, _ := typed(t, "c\n", "validate", main)
	for _, want := range []string{"(run by step code/review)", above} {
		if !strings.Contains(out, want) {
			t.Errorf("offer: no %q in\n%s", want, out)
		}
	}
	_, out, _ = typed(t, "", "migrate", main)
	for _, want := range []string{"(run by step code/review)", above} {
		if !strings.Contains(out, want) {
			t.Errorf("migrate: no %q in\n%s", want, out)
		}
	}
}

func TestRenderAndDoctorOfferUpdates(t *testing.T) {
	atTerminal(t)
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	var stdout, stderr bytes.Buffer
	code := renderWith(context.Background(), []string{path}, &stdout, &stderr, renderHooks{stdin: strings.NewReader("u\n"), open: func(string) error { return nil }})
	if code != 0 || !strings.Contains(stdout.String(), offerChoices) || !strings.Contains(stdout.String(), "wrote ") {
		t.Errorf("render: exit %d, stderr %q\n%s", code, stderr.String(), stdout.String())
	}

	writeFile(t, path, oldHello)
	stdout.Reset()
	stderr.Reset()
	code = runPath(context.Background(), processEnviron(), "doctor", []string{path}, strings.NewReader("c\n"), &stdout, &stderr)
	if code != 2 || !strings.Contains(stdout.String(), offerChoices) || !strings.Contains(stderr.String(), "is not valid") || readText(t, path) != oldHello {
		t.Errorf("doctor after c: exit %d, stderr %q\n%s", code, stderr.String(), stdout.String())
	}
}

// The error of a file the offer cannot write is on stderr, not stdout.
func TestOfferWriteErrorOnStderr(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes any file")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.toml")
	writeFile(t, path, oldHello)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	r := planAll([]string{path})
	if r == nil {
		t.Fatal("no plan")
	}
	var out, errOut bytes.Buffer
	if end := offerUpdate(t.Context(), strings.NewReader("u\n"), &out, &errOut, r, path, ""); end != offerStopped {
		t.Errorf("end %v, want stopped", end)
	}
	if errOut.Len() == 0 || strings.Contains(out.String(), strings.TrimSpace(errOut.String())) {
		t.Errorf("the write error is not on stderr alone:\nstdout:\n%s\nstderr:\n%s", out.String(), errOut.String())
	}
}

// The offer's line for a file above the target or that could not be
// planned is the line of the warning the runner sends for it.
func TestPlanLineIsTheWarningLine(t *testing.T) {
	for _, f := range []migrate.File{
		{Path: "newer.toml", Status: migrate.Newer, From: "9.0.0"},
		{Path: "gone.toml", Status: migrate.Failed, Error: "no such file"},
		{Path: "blank.toml", Status: migrate.Failed},
	} {
		for _, step := range []string{"", "a/b"} {
			w, ok := runner.MigrateWarning(f, step, spec.Version)
			if got := planLine(f, spec.Version, step); !ok || got != w.Line() {
				t.Errorf("%s by %q: planLine %q, warning %q", f.Path, step, got, w.Line())
			}
		}
	}
}
