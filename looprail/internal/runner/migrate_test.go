package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// lastGuide is the version an updated file declares: that of the last
// migration guide, which may be below the current spec.
var lastGuide = migrate.Migrators()[len(migrate.Migrators())-1].To

const oldParent = `[metadata]
spec_version = "0.10.0"
name = "parent"
description = "Runs the child."

[[step.hello]]
kind = "shell"
description = "Says hello."
run = ["echo hello"]

[[step.child]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
needs = ["hello"]
`

const oldChild = `[metadata]
spec_version = "0.10.0"
name = "child"
description = "Says hi."

[[step.hi]]
kind = "shell"
description = "Says hi."
run = ["echo hi"]
`

const oldOllama = `[metadata]
spec_version = "0.10.0"
name = "child"
description = "Asks a local model."

[agents.local]
lifetime = "step"
llm = [
  { provider = "claude", model = "sonnet" },
  { provider = "ollama", model = "qwen3:8b" },
]

[[step.ask]]
kind = "agent"
description = "Asks."
agent = { name = "local" }
prompt = "Say hi."
`

// plainFront is a front end that asks nothing and has every input given.
type plainFront struct{ changed int }

func (p *plainFront) Ask(context.Context, engine.Question) (engine.Answer, error) {
	return engine.Answer{}, context.Canceled
}
func (p *plainFront) Changed(engine.Event, []engine.StepState) { p.changed++ }
func (p *plainFront) Resume(context.Context, flow.CheckpointInfo) (bool, error) {
	return false, nil
}
func (p *plainFront) Collect(context.Context, []spec.Input, map[string]any, []spec.InputError, func(map[string]any) []spec.InputError) error {
	return nil
}

// askingFront is a front end that answers the offer to update the files
// with update, and starts the run at the confirmation.
type askingFront struct {
	plainFront
	update    bool
	migrate   *events.Migrate
	confirmed bool
	migrated  *events.Migrated
	older     *events.Migrate
}

func (a *askingFront) Migrate(_ context.Context, ev events.Migrate, try func(events.MigrateChoice) []events.Error) error {
	a.migrate = &ev
	if !a.update {
		return events.ErrDeclined
	}
	if errs := try(events.MigrateChoice{Update: true}); len(errs) > 0 {
		return &migrateRefused{errs[0].Message}
	}
	return nil
}

func (a *askingFront) Migrated(ev events.Migrated) { a.migrated = &ev }

func (a *askingFront) OlderSpec(_ string, ev events.Migrate) { a.older = &ev }

func (a *askingFront) Confirm(_ context.Context, _ events.Confirm, try func(events.ConfirmChoice) []events.Error) error {
	a.confirmed = true
	try(events.ConfirmChoice{Start: true})
	return nil
}

type migrateRefused struct{ msg string }

func (e *migrateRefused) Error() string { return e.msg }

// oldFiles writes the parent and its child, of spec 0.10.0, in a folder
// the test works in, and returns it.
func oldFiles(t *testing.T, child string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for name, text := range map[string]string{"parent.toml": oldParent, "child.toml": child} {
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runOld(t *testing.T, opts Options, front Front) (int, string, Folder) {
	t.Helper()
	opts.Path = cmp.Or(opts.Path, "parent.toml")
	opts.Dir = filepath.Join(t.TempDir(), "run")
	opts.Inputs = "{}"
	var stderr strings.Builder
	var ran Folder
	code, _ := Run(t.Context(), opts, strings.NewReader(oldParent), front, &stderr, &stderr, &ran)
	return code, stderr.String(), ran
}

func fileIs(t *testing.T, name, want string) {
	t.Helper()
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s is\n%s", name, got)
	}
}

// An update a person asks for rewrites the file and the one it runs, and
// the run goes on to the confirmation and runs.
func TestMigrateAskUpdatesAndRuns(t *testing.T) {
	oldFiles(t, oldChild)
	front := &askingFront{update: true}
	code, stderr, ran := runOld(t, Options{Migrate: MigrateAsk, Confirm: true}, front)
	if code != 0 || ran.Dir == "" {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if front.migrate == nil || !front.confirmed {
		t.Fatalf("offered %v, confirmed %v", front.migrate, front.confirmed)
	}
	ev := front.migrate
	if ev.File != "parent.toml" || ev.From != "0.10.0" || ev.To != lastGuide || len(ev.Files) != 2 ||
		ev.Files[1].Path != "child.toml" || ev.Files[1].Step != "child" || ev.Files[0].Automatic != 1 || ev.Files[0].Writable == nil || !*ev.Files[0].Writable || ev.Files[0].Diff == "" {
		t.Errorf("event %+v", ev)
	}
	fileIs(t, "parent.toml", strings.Replace(oldParent, "0.10.0", lastGuide, 1))
	fileIs(t, "child.toml", strings.Replace(oldChild, "0.10.0", lastGuide, 1))
	if m := front.migrated; m == nil || m.ByHand != 0 || len(m.Files) != 2 || m.Files[1].Backup != "child.toml.0.10.0.bak" {
		t.Errorf("migrated %+v", m)
	}
	fileIs(t, "child.toml.0.10.0.bak", oldChild)
}

// An update with a step left by hand writes the automatic part, runs no
// step, and names the place left.
func TestMigrateAskWithAStepByHandStops(t *testing.T) {
	oldFiles(t, oldOllama)
	front := &askingFront{update: true}
	code, stderr, ran := runOld(t, Options{Migrate: MigrateAsk, Confirm: true}, front)
	if code != 2 || ran.Dir != "" || front.confirmed || front.changed > 0 {
		t.Fatalf("exit %d, ran %q, confirmed %v, stderr:\n%s", code, ran.Dir, front.confirmed, stderr)
	}
	if !strings.Contains(stderr, "child.toml:") || !strings.Contains(stderr, "agents.local.llm[1]") || !strings.Contains(stderr, "llm-removed-provider") {
		t.Errorf("stderr names no place:\n%s", stderr)
	}
	fileIs(t, "parent.toml", strings.Replace(oldParent, "0.10.0", lastGuide, 1))
	fileIs(t, "child.toml", strings.Replace(oldOllama, "0.10.0", lastGuide, 1))
}

// runOldTel runs as runOld does, in ctx, and gives the run's telemetry and
// how it ended.
func runOldTel(ctx context.Context, t *testing.T, opts Options, front Front) (int, string, *runTelemetry, string) {
	t.Helper()
	opts.Path = cmp.Or(opts.Path, "parent.toml")
	opts.Dir = filepath.Join(t.TempDir(), "run")
	opts.Inputs = "{}"
	var stderr strings.Builder
	tel := newRunTelemetry(opts.Via)
	code := runFile(ctx, opts, strings.NewReader(oldParent), front, &stderr, &stderr, nil, tel)
	return code, stderr.String(), tel, endOf(ctx, tel.report, code)
}

// invalidFile says tel holds an invalid_file error.
func invalidFile(tel *runTelemetry) bool {
	return slices.ContainsFunc(tel.errors, func(e telemetry.ErrorEvent) bool { return e.Class == telemetry.ClassInvalidFile })
}

// A cancelled offer ends the run cancelled, changes no file, and records
// no invalid_file error.
func TestMigrateCancelChangesNothing(t *testing.T) {
	oldFiles(t, oldChild)
	front := &askingFront{}
	code, stderr, tel, end := runOldTel(t.Context(), t, Options{Migrate: MigrateAsk}, front)
	if code != CancelledExit || front.migrate == nil {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if end != rundir.EndCancelled || invalidFile(tel) {
		t.Errorf("the run ended %q, with errors %+v", end, tel.errors)
	}
	fileIs(t, "parent.toml", oldParent)
	fileIs(t, "child.toml", oldChild)
}

// interruptFront is a front end interrupted while it offers the update.
type interruptFront struct {
	plainFront
	cancel context.CancelFunc
}

func (i *interruptFront) Migrate(ctx context.Context, _ events.Migrate, _ func(events.MigrateChoice) []events.Error) error {
	i.cancel()
	return ctx.Err()
}

// An interrupt while the offer waits says nothing of the file, so it
// records no invalid_file error.
func TestMigrateInterruptedRecordsNoInvalidFile(t *testing.T) {
	oldFiles(t, oldChild)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	code, stderr, tel, _ := runOldTel(ctx, t, Options{Migrate: MigrateAsk}, &interruptFront{cancel: cancel})
	if code != 2 || invalidFile(tel) {
		t.Errorf("exit %d, errors %+v, stderr:\n%s", code, tel.errors, stderr)
	}
	fileIs(t, "parent.toml", oldParent)
}

// An offer that fails, as nobody was asked or the update could not be
// written, records an invalid_file error.
func TestMigrateFailedOfferRecordsInvalidFile(t *testing.T) {
	for name, tc := range map[string]struct {
		opts       Options
		unwritable bool
	}{
		"nobody asked":  {Options{}, false},
		"write refused": {Options{Migrate: MigrateAsk}, true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := oldFiles(t, oldChild)
			if tc.unwritable {
				if err := os.Chmod(filepath.Join(dir, "child.toml"), 0o444); err != nil {
					t.Fatal(err)
				}
				if f, err := os.OpenFile("child.toml", os.O_WRONLY, 0); err == nil {
					f.Close()
					t.Skip("the files can be written all the same, as root")
				}
			}
			front := &askingFront{update: true}
			code, stderr, tel, _ := runOldTel(t.Context(), t, tc.opts, front)
			if code != 2 || !invalidFile(tel) {
				t.Errorf("exit %d, errors %+v, stderr:\n%s", code, tel.errors, stderr)
			}
			if tc.unwritable && front.migrate == nil {
				t.Error("the update was not offered")
			}
			fileIs(t, "parent.toml", oldParent)
		})
	}
}

// When the top looprail is current and only a looprail it runs is older,
// the offer's from_version is the older one's.
func TestMigrateFromIsTheOldestFileToUpdate(t *testing.T) {
	oldFiles(t, oldChild)
	current := strings.Replace(oldParent, "0.10.0", spec.Version, 1)
	if err := os.WriteFile("parent.toml", []byte(current), 0o644); err != nil {
		t.Fatal(err)
	}
	front := &askingFront{}
	runOld(t, Options{Migrate: MigrateAsk}, front)
	ev := front.migrate
	if ev == nil || ev.From != "0.10.0" || ev.To != lastGuide || len(ev.Files) != 1 || ev.Files[0].Path != "child.toml" {
		t.Errorf("event %+v", ev)
	}
}

// fakeGit puts first on PATH a git that writes each call to a file and
// fails, and returns that file.
func fakeGit(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	script := "#!/bin/sh\necho \"$@\" >> '" + log + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// An offer that cannot write runs no git, makes no file beside the
// looprails, and says nothing of git or of writing the files.
func TestMigrateRefusedOfferTouchesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		opts  Options
		front Front
		asks  bool
	}{
		"never":       {Options{}, &askingFront{}, false},
		"no migrater": {Options{Migrate: MigrateAsk}, &olderFront{}, false},
		"asked":       {Options{Migrate: MigrateAsk}, &askingFront{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := oldFiles(t, oldChild)
			log := fakeGit(t)
			runOld(t, tc.opts, tc.front)
			_, err := os.Stat(log)
			if ran := err == nil; ran != tc.asks {
				t.Errorf("git ran %v, want %v", ran, tc.asks)
			}
			if tmp, _ := filepath.Glob(filepath.Join(dir, ".*.tmp")); len(tmp) > 0 {
				t.Errorf("left %v", tmp)
			}
			if tc.asks {
				return
			}
			var ev *events.Migrate
			switch f := tc.front.(type) {
			case *askingFront:
				ev = f.older
			case *olderFront:
				ev = f.older
			}
			if ev == nil || len(ev.Files) != 2 {
				t.Fatalf("no error of an older spec: %+v", ev)
			}
			data, err := json.Marshal(ev)
			if err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{`"tracked"`, `"dirty"`, `"writable"`, `"backup"`} {
				if strings.Contains(string(data), field) {
					t.Errorf("the event holds %s: %s", field, data)
				}
			}
		})
	}
}

// olderFront is a front end that cannot offer the update, and shows why
// the run did not start.
type olderFront struct {
	plainFront
	older *events.Migrate
}

func (o *olderFront) OlderSpec(_ string, ev events.Migrate) { o.older = &ev }

// For a looprail on stdin, a looprail step's child keeps an absolute path,
// is listed once however many steps run it, and stays in the plan as
// failed when it cannot be planned; the offer names the version the
// looprail on stdin is written at, that of its last guide.
func TestPlanMigrationOfStdin(t *testing.T) {
	dir := oldFiles(t, oldChild)
	abs := filepath.Join(dir, "child.toml")
	step := func(name, path string) string {
		return "\n[[step." + name + "]]\nkind = \"looprail\"\ndescription = \"Runs a child.\"\nlooprail = " + strconv.Quote(path) + "\n"
	}
	for name, tc := range map[string]struct {
		steps string
		want  func(t *testing.T, files []migrate.File)
	}{
		"an absolute path": {step("a", abs), func(t *testing.T, files []migrate.File) {
			if len(files) != 2 || files[1].Path != abs {
				t.Errorf("files %+v, want the child at %s", files, abs)
			}
		}},
		"two steps": {step("a", "child.toml") + step("b", "./child.toml"), func(t *testing.T, files []migrate.File) {
			want := []migrate.RunBy{{File: "-", Step: "a"}, {File: "-", Step: "b"}}
			if len(files) != 2 || !slices.Equal(files[1].RunBy, want) {
				t.Errorf("files %+v, want the child once, run by %v", files, want)
			}
		}},
		"a missing child": {step("a", "missing.toml"), func(t *testing.T, files []migrate.File) {
			if len(files) != 2 || files[1].Path != "missing.toml" || files[1].Status != migrate.Failed || files[1].Error == "" ||
				!slices.Equal(files[1].RunBy, []migrate.RunBy{{File: "-", Step: "a"}}) {
				t.Errorf("files %+v, want the missing child failed", files)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			data := []byte(strings.SplitN(oldParent, "\n[[step.child]]", 2)[0] + tc.steps)
			res := planMigration(data, spec.Source{}, nil)
			if res == nil {
				t.Fatal("no plan")
			}
			tc.want(t, res.Files)
			if ev := MigrateEvent(res, "-"); ev.To != "1.1.0" {
				t.Errorf("migrate event to %q, want 1.1.0, the version the looprail on stdin is written at", ev.To)
			}
		})
	}
}

// With nobody to ask, nothing is written, and stderr says what would be,
// and how.
func TestMigrateNobodyAskedChangesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		opts  Options
		front Front
		want  string
	}{
		"never":         {Options{}, &askingFront{update: true}, "looprail migrate --write parent.toml"},
		"unattended":    {Options{Migrate: MigrateAsk, Unattended: true}, &askingFront{update: true}, "looprail migrate --write parent.toml"},
		"no migrater":   {Options{Migrate: MigrateAsk}, &plainFront{}, "looprail migrate --write parent.toml"},
		"continued":     {Options{Migrate: MigrateAsk, Mode: flow.Continue}, &askingFront{update: true}, "looprail run --fresh"},
		"stdin":         {Options{Migrate: MigrateAuto, Path: "-"}, &askingFront{update: true}, "cannot be rewritten"},
		"auto, by hand": {Options{Migrate: MigrateAuto}, &askingFront{update: true}, "nothing was written"},
	} {
		t.Run(name, func(t *testing.T) {
			child := oldChild
			if name == "auto, by hand" {
				child = oldOllama
			}
			oldFiles(t, child)
			code, stderr, _ := runOld(t, tc.opts, tc.front)
			if code != 2 {
				t.Errorf("exit %d", code)
			}
			if a, ok := tc.front.(*askingFront); ok && (a.migrate != nil || a.older == nil || len(a.older.Files) != 2) {
				t.Errorf("the front end was asked %v, or got no error of an older spec: %+v", a.migrate != nil, a.older)
			}
			top := "parent.toml"
			if name == "stdin" {
				top = "-"
			}
			for _, want := range []string{tc.want, top + " (spec 0.10.0): 1 automatic, 0 by hand", "child.toml (spec 0.10.0, run by step child)"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr)
				}
			}
			fileIs(t, "parent.toml", oldParent)
			fileIs(t, "child.toml", child)
		})
	}
}

// auto updates the files unasked, and the run starts.
func TestMigrateAutoUpdatesAndRuns(t *testing.T) {
	oldFiles(t, oldChild)
	front := &plainFront{}
	code, stderr, ran := runOld(t, Options{Migrate: MigrateAuto}, front)
	if code != 0 || ran.Dir == "" {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	fileIs(t, "parent.toml", strings.Replace(oldParent, "0.10.0", lastGuide, 1))
	fileIs(t, "child.toml", strings.Replace(oldChild, "0.10.0", lastGuide, 1))
}

// The copy the offer names for a file git does not track is the one
// writing the plan makes.
func TestNoteWritesNamesTheBackupWriteMakes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "child.toml")
	if err := os.WriteFile(path, []byte(oldChild), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := migrate.Plan(path, migrate.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ev := MigrateEvent(res, path)
	NoteWrites(&ev)
	if err := migrate.Write(res); err != nil {
		t.Fatal(err)
	}
	f := res.Files[0]
	if len(ev.Files) != 1 || ev.Files[0].Backup == "" || ev.Files[0].Backup != f.Backup {
		t.Fatalf("the offer names %+v, writing made %q", ev.Files, f.Backup)
	}
	fileIs(t, f.Backup, oldChild)
}

// A file that cannot be written is named, and no file changes.
func TestMigrateUnwritableChangesNothing(t *testing.T) {
	dir := oldFiles(t, oldChild)
	if err := os.Chmod(filepath.Join(dir, "child.toml"), 0o444); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile("child.toml", os.O_WRONLY, 0); err == nil {
		f.Close()
		t.Skip("the files can be written all the same, as root")
	}
	code, stderr, _ := runOld(t, Options{Migrate: MigrateAuto}, &plainFront{})
	if code != 2 || !strings.Contains(stderr, "child.toml: ") {
		t.Errorf("exit %d, stderr:\n%s", code, stderr)
	}
	fileIs(t, "parent.toml", oldParent)
}

// warningOf is the warning of ev for path, or nil.
func warningOf(ev *events.Migrate, path string) *events.MigrateWarning {
	for i, w := range ev.Warnings {
		if w.Path == path {
			return &ev.Warnings[i]
		}
	}
	return nil
}

// A file the run loads that is above the spec, or that the update rewrites
// and still does not load, is a warning of the offer and of the error of
// an older spec, apart from the files to update, and stderr names it.
func TestMigrateWarnsOfFilesThatWillNotLoad(t *testing.T) {
	broken := oldChild + "\n[[step.bad]]\nkind = \"nope\"\ndescription = \"Is no kind.\"\n"
	newer := strings.Replace(oldChild, `"0.10.0"`, `"9.0.0"`, 1)
	step := func(name, path string) string {
		return "\n[[step." + name + "]]\nkind = \"looprail\"\ndescription = \"Runs a child.\"\nlooprail = " + strconv.Quote(path) + "\n"
	}
	for name, tc := range map[string]struct {
		opts  Options
		front *askingFront
	}{
		"asked":   {Options{Migrate: MigrateAsk}, &askingFront{}},
		"refused": {Options{}, &askingFront{}},
	} {
		t.Run(name, func(t *testing.T) {
			oldFiles(t, broken)
			if err := os.WriteFile("newer.toml", []byte(newer), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile("parent.toml", []byte(oldParent+step("later", "newer.toml")), 0o644); err != nil {
				t.Fatal(err)
			}
			_, stderr, _ := runOld(t, tc.opts, tc.front)
			ev := cmp.Or(tc.front.migrate, tc.front.older)
			if ev == nil {
				t.Fatalf("no offer and no error of an older spec, stderr:\n%s", stderr)
			}
			for _, f := range ev.Files {
				if f.Path == "newer.toml" {
					t.Errorf("the newer file is a file to update: %+v", ev.Files)
				}
			}
			above := "above " + spec.Version + ": no migrator takes a file back"
			if w := warningOf(ev, "newer.toml"); w == nil || w.Kind != events.WarnNewer || w.Step != "later" || w.Version != "9.0.0" ||
				!slices.Equal(w.Messages, []string{above}) {
				t.Errorf("newer.toml warning %+v of %+v", w, ev.Warnings)
			}
			w := warningOf(ev, "child.toml")
			if w == nil || w.Kind != events.WarnDoesNotLoad || w.Step != "child" || w.Version != "0.10.0" || len(w.Messages) == 0 {
				t.Fatalf("child.toml warning %+v of %+v", w, ev.Warnings)
			}
			if name != "refused" {
				return
			}
			for _, want := range []string{"newer.toml is spec 9.0.0 (run by step later), " + above, "child.toml (run by step child) does not load once updated:\n    " + w.Messages[0]} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr)
				}
			}
		})
	}
}

// The child of a looprail on stdin that cannot be planned is a warning of
// the offer, and stderr names it.
func TestMigrateWarnsOfAStdinChildThatCannotBePlanned(t *testing.T) {
	oldFiles(t, oldChild)
	data := oldParent + "\n[[step.gone]]\nkind = \"looprail\"\ndescription = \"Runs a missing child.\"\nlooprail = \"missing.toml\"\n"
	front := &askingFront{}
	var stderr strings.Builder
	var ran Folder
	opts := Options{Path: "-", Dir: filepath.Join(t.TempDir(), "run"), Inputs: "{}", Migrate: MigrateAsk}
	Run(t.Context(), opts, strings.NewReader(data), front, &stderr, &stderr, &ran)
	ev := front.older
	if ev == nil {
		t.Fatalf("no error of an older spec, stderr:\n%s", stderr.String())
	}
	w := warningOf(ev, "missing.toml")
	if w == nil || w.Kind != events.WarnFailed || w.Step != "gone" || len(w.Messages) != 1 || w.Messages[0] == "" {
		t.Fatalf("missing.toml warning %+v of %+v", w, ev.Warnings)
	}
	if want := "missing.toml (run by step gone) cannot be updated: " + w.Messages[0]; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
	}
}

// A file that could not be planned and has no error still says why in its
// warning, so no front end shows a blank reason.
func TestMigrateWarningOfAFailedFileWithNoError(t *testing.T) {
	w, ok := MigrateWarning(migrate.File{Path: "x.toml", Status: migrate.Failed}, "", spec.Version)
	if !ok || w.Kind != events.WarnFailed || !slices.Equal(w.Messages, []string{"no reason was recorded"}) {
		t.Fatalf("warning %+v", w)
	}
	if want := "x.toml cannot be updated: no reason was recorded"; w.Line() != want {
		t.Errorf("line %q, want %q", w.Line(), want)
	}
}
