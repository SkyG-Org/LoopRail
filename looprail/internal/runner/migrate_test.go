package runner

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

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
	if ev.File != "parent.toml" || ev.From != "0.10.0" || ev.To != spec.Version || len(ev.Files) != 2 ||
		ev.Files[1].Path != "child.toml" || ev.Files[1].Step != "child" || ev.Files[0].Automatic != 1 || !ev.Files[0].Writable || ev.Files[0].Diff == "" {
		t.Errorf("event %+v", ev)
	}
	fileIs(t, "parent.toml", strings.Replace(oldParent, "0.10.0", spec.Version, 1))
	fileIs(t, "child.toml", strings.Replace(oldChild, "0.10.0", spec.Version, 1))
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
	fileIs(t, "parent.toml", strings.Replace(oldParent, "0.10.0", spec.Version, 1))
	fileIs(t, "child.toml", strings.Replace(oldOllama, "0.10.0", spec.Version, 1))
}

func TestMigrateCancelChangesNothing(t *testing.T) {
	oldFiles(t, oldChild)
	front := &askingFront{}
	code, stderr, _ := runOld(t, Options{Migrate: MigrateAsk}, front)
	if code != CancelledExit || front.migrate == nil {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	fileIs(t, "parent.toml", oldParent)
	fileIs(t, "child.toml", oldChild)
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
	fileIs(t, "parent.toml", strings.Replace(oldParent, "0.10.0", spec.Version, 1))
	fileIs(t, "child.toml", strings.Replace(oldChild, "0.10.0", spec.Version, 1))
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
