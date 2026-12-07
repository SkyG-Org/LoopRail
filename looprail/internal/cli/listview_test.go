package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

const teamLooprail = `
[metadata]
spec_version = "1.1.0"
name = "team"
description = "Codes, triages and reviews."

[inputs.static]
ticket = { description = "The ticket.", schema = { type = "integer", minimum = 1 } }
depth = { description = "How hard.", schema = { type = "string", enum = ["fast", "deep"] }, default = "fast" }

[[step.code]]
kind = "agent"
description = "Codes."
brief = "b.md"
agent = { name = "coder" }

[[step.review]]
kind = "agent"
description = "Reviews."
brief = "b.md"
agent = { name = "reviewer" }

[[step.d]]
kind = "decision-model"
description = "Decides."
state = "s"
decision-model = { name = "triage" }

[step.d.questions.ok]
type = "yes-no"

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"
model = "opus"

[[agents.coder.llm]]
provider = "codex"
model = "gpt-5.5"

[agents.reviewer]
lifetime = "step"

[[agents.reviewer.llm]]
provider = "claude"
model = "sonnet"

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-1.14.0"

[[decision-models.triage.llm]]
provider = "google"
model = "gemini-decision-1"
`

const brokenLooprail = "[metadata]\nspec_version = \"1.1.0\"\nname = \"broken\"\n\n[[step.a]]\nkind = \"nope\"\n"

// listProject is a project with hello's good, team and a broken file, and a
// home with another good, whose name clashes. The tests run in the project.
func listProject(t *testing.T) listFixture {
	f := newListFixture(t)
	f.add(t, f.project, "good.toml", goodLooprail)
	f.add(t, f.project, "team.toml", teamLooprail)
	f.add(t, f.project, "b.md", "Do it.")
	f.add(t, f.project, "broken.toml", brokenLooprail)
	f.add(t, f.home, "good.toml", goodLooprail)
	t.Chdir(f.project)
	return f
}

func newTestListView(t *testing.T, f listFixture) listView {
	t.Helper()
	v := newListView(f.project, f.home, false, &ui.Out{}, func() ([]listEntry, []catalog.Clash, error) {
		return loadLooprails(f.project, f.home, false)
	})
	v.width = 140
	return v
}

func screen(v listView) string { return stripANSI(v.View()) }

// selectRow moves the keys to the row of the file.
func selectRow(t *testing.T, v listView, file string) listView {
	t.Helper()
	for i, k := range v.shown {
		if filepath.Base(v.all[k].File) == file && (file != "good.toml" || v.all[k].Scope == catalog.ScopeProject) {
			v.sel = i
			return v
		}
	}
	t.Fatalf("no row for %s", file)
	return v
}

func lineWith(s, part string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, part) {
			return l
		}
	}
	return ""
}

func TestListTableRowsAndKeys(t *testing.T) {
	f := listProject(t)
	v := newTestListView(t, f)
	s := screen(v)
	for part, want := range map[string][]string{
		"team ":   {"project", "2 · 1 req", "A─A─D", "ready"},
		"broken ": {"not valid"},
		"good ":   {"2 · 1 req", "S", "name clash"},
	} {
		line := lineWith(s, part)
		for _, w := range want {
			if !strings.Contains(line, w) {
				t.Errorf("row %q: %q has no %q", part, line, w)
			}
		}
	}
	v = selectRow(t, v, "team.toml")
	v.all[v.shown[v.sel]].live = 2
	if line := lineWith(screen(v), "team "); !strings.Contains(line, "running 2") {
		t.Errorf("a looprail with two live runs shows %q", line)
	}
	v.all[v.shown[v.sel]].live = 0
	v = typeKeys(v, "space")
	s = screen(v)
	for _, want := range []string{"Codes, triages and reviews.", "Inputs · 2", "ticket  integer", "required", "default fast", "Steps · 3", "decision-model"} {
		if !strings.Contains(s, want) {
			t.Errorf("open row has no %q:\n%s", want, s)
		}
	}
	v = typeKeys(v, "space", "/", "triag", "enter")
	if len(v.shown) != 1 || v.all[v.shown[0]].Name != "team" {
		t.Errorf("filter triag shows %d rows", len(v.shown))
	}
	v = typeKeys(v, "esc", "f")
	if len(v.shown) != 3 || !strings.Contains(screen(v), "scope project") {
		t.Errorf("scope project shows %d rows", len(v.shown))
	}
	v = typeKeys(v, "f")
	if len(v.shown) != 1 || v.all[v.shown[0]].Scope != catalog.ScopeGlobal {
		t.Errorf("scope global shows %d rows", len(v.shown))
	}
	v = typeKeys(v, "f", "s", "s")
	if first := v.all[v.shown[0]]; first.status() != statusReady || v.all[v.shown[len(v.shown)-1]].status() != statusBroken {
		t.Errorf("sort by status starts with %s", first.Name)
	}
	v = typeKeys(v, "e")
	if !v.done || v.next != listEdit || v.file != v.all[v.shown[0]].File {
		t.Errorf("e: done %v next %v file %s", v.done, v.next, v.file)
	}
}

func TestListBrokenFileCannotStart(t *testing.T) {
	f := listProject(t)
	v := selectRow(t, newTestListView(t, f), "broken.toml")
	v = typeKeys(v, "enter")
	s := screen(v)
	if v.form != nil || !strings.Contains(s, "broken.toml is not valid, so it cannot start") || !strings.Contains(s, `step.a.kind`) {
		t.Errorf("a broken file opened a form, or shows no errors:\n%s", s)
	}
}

func TestListFormStartsTheRun(t *testing.T) {
	f := listProject(t)
	v := selectRow(t, newTestListView(t, f), "team.toml")
	v = typeKeys(v, "enter", "ctrl+s")
	if v.done || !strings.Contains(screen(v), "Not started: ticket needs fixing.") || !strings.Contains(screen(v), "✗ ticket is required") {
		t.Fatalf("started with no ticket:\n%s", screen(v))
	}
	v = typeKeys(v, "x", "ctrl+s")
	if v.done || !strings.Contains(screen(v), "✗ ticket") {
		t.Fatalf("started with ticket x:\n%s", screen(v))
	}
	v = typeKeys(v, "ctrl+u", "7", "down", "right", "down", "right", "down", "space")
	want := `$ looprail run team '{"depth":"deep","ticket":7}' --web --yes --unattended`
	if s := screen(v); !strings.Contains(s, want) {
		t.Errorf("the command is not %s:\n%s", want, s)
	}
	v = typeKeys(v, "ctrl+s")
	if !v.done || v.next != listStart {
		t.Fatalf("not started: %s", screen(v))
	}
	if want := []string{"run", "team", `{"depth":"deep","ticket":7}`, "--web", "--yes", "--unattended"}; !slices.Equal(v.launch.args, want) {
		t.Errorf("args %q, want %q", v.launch.args, want)
	}
}

func TestListClashStartsByPath(t *testing.T) {
	f := listProject(t)
	v := selectRow(t, newTestListView(t, f), "good.toml")
	v = typeKeys(v, "space")
	if !strings.Contains(screen(v), "! clash good is also the name of "+filepath.Join(catalog.LooprailsDir(f.home), "good.toml")) {
		t.Errorf("no clash line:\n%s", screen(v))
	}
	v = typeKeys(v, "space", "enter", "Ada", "down", "down", "right", "right", "ctrl+s")
	want := []string{"run", filepath.Join(".agents", "looprails", "good.toml"), `{"loud":false,"who":"Ada"}`, "--detach"}
	if !v.done || !slices.Equal(v.launch.args, want) || !v.launch.detach {
		t.Errorf("args %q, want %q\n%s", v.launch.args, want, screen(v))
	}
}

// overridesOf opens team's form and its overrides.
func overridesOf(t *testing.T) listView {
	t.Helper()
	f := listProject(t)
	v := selectRow(t, newTestListView(t, f), "team.toml")
	v = typeKeys(v, "enter", "7", "ctrl+o")
	if !v.form.ov.open || !strings.Contains(screen(v), "Overrides · team") {
		t.Fatalf("overrides not open:\n%s", screen(v))
	}
	return v
}

func added(v listView) []string {
	flags, _ := v.form.ov.flags(v.form)
	return flags
}

func TestListOverridesModels(t *testing.T) {
	v := overridesOf(t)
	s := screen(v)
	for _, want := range []string{"LOOPRAIL_MODELS", "LOOPRAIL_MCP_SERVERS", "@coder", "Failover · claude opus → codex gpt-5.5", "@reviewer", "claude sonnet · one model"} {
		if !strings.Contains(s, want) {
			t.Errorf("Agents has no %q:\n%s", want, s)
		}
	}
	v = typeKeys(v, "right")
	if got := added(v); !slices.Equal(got, []string{"--set", "@coder", "llm=0"}) {
		t.Errorf("pin coder's first: %q", got)
	}
	v = typeKeys(v, "right")
	if got := added(v); !slices.Equal(got, []string{"--set", "@coder", "llm=1"}) || !strings.Contains(screen(v), "Pin model · codex gpt-5.5") {
		t.Errorf("pin coder's second: %q", got)
	}
	v = typeKeys(v, "right")
	if got := added(v); len(got) != 0 {
		t.Errorf("back to failover: %q", got)
	}
	v = typeKeys(v, "left", "2", "left")
	if got := added(v); !slices.Equal(got, []string{"--set", "@coder", "llm=1", "--set", "@triage", "llm=1"}) {
		t.Errorf("pin triage's second: %q", got)
	}
	if s := screen(v); !strings.Contains(s, " 1 Agents 1 ") || !strings.Contains(s, "[2 Decision models 1]") || !strings.Contains(s, "2 changed") {
		t.Errorf("tabs count no change:\n%s", s)
	}
	v = typeKeys(v, "esc", "ctrl+s")
	if !v.done || !slices.Equal(v.launch.args[len(v.launch.args)-6:], []string{"--set", "@coder", "llm=1", "--set", "@triage", "llm=1"}) {
		t.Errorf("not started with the pins: %q\n%s", v.launch.args, screen(v))
	}
}

func TestListOverridesLimitsAndRun(t *testing.T) {
	v := overridesOf(t)
	v = typeKeys(v, "3", "enter", "0", "enter")
	if !v.form.ov.editing || !strings.Contains(screen(v), `✗ "0" is not a whole number of at least 1`) {
		t.Errorf("a cap of 0 was taken:\n%s", screen(v))
	}
	key := v.form.draft.Ev.Limits[0].Key
	v = typeKeys(v, "ctrl+u", "3", "enter")
	for range v.form.draft.Ev.Limits {
		v = typeKeys(v, "down")
	}
	v = typeKeys(v, "enter", "ctrl+u", "2", "enter")
	kind := v.form.draft.Ev.Kinds[0].Key
	if got := added(v); !slices.Equal(got, []string{"--limit", key + "=3", "--kind-limit", kind + "=2"}) {
		t.Errorf("limits: %q", got)
	}
	if !strings.Contains(screen(v), "shared by every run") {
		t.Errorf("kind limits are not marked shared:\n%s", screen(v))
	}
	v = typeKeys(v, "d")
	if got := added(v); !slices.Equal(got, []string{"--limit", key + "=3"}) {
		t.Errorf("d keeps the kind limit: %q", got)
	}
	v = typeKeys(v, "5", "down", "enter", "nope", "enter")
	if v.form.ov.err == "" {
		t.Error("--notify nope was taken")
	}
	v = typeKeys(v, "ctrl+u", "error,done", "enter", "6", "space", "down", "enter", "runs/x", "enter")
	if got := added(v); !slices.Equal(got, []string{"--limit", key + "=3", "--notify", "error,done", "--migrate", "--dir", "runs/x"}) {
		t.Errorf("notify and run: %q", got)
	}
	v = typeKeys(v, "5", "space")
	if got := added(v); !slices.Contains(got, "--no-notify") || slices.Contains(got, "--notify") {
		t.Errorf("--no-notify: %q", got)
	}
	v = typeKeys(v, "X")
	if got := added(v); len(got) != 0 || v.form.ov.edited(v.form, -1) != 0 {
		t.Errorf("X keeps %q", got)
	}
}

func TestListOverridesSteps(t *testing.T) {
	v := overridesOf(t)
	v = typeKeys(v, "4", "enter", "soon", "enter")
	if !strings.Contains(v.form.ov.err, `"soon" is not a duration`) {
		t.Errorf("idle_limit soon: %q", v.form.ov.err)
	}
	v = typeKeys(v, "ctrl+u", "10m", "enter", "down", "enter", "PATH=/x", "enter")
	if !strings.Contains(v.form.ov.err, "PATH") {
		t.Errorf("env PATH: %q", v.form.ov.err)
	}
	v = typeKeys(v, "ctrl+u", "GH_TOKEN=s3cret")
	if s := screen(v); strings.Contains(s, "s3cret") || !strings.Contains(s, "GH_TOKEN=••••••") {
		t.Errorf("the secret shows while typed:\n%s", s)
	}
	v = typeKeys(v, "enter", "down", "down", "down", "enter", "FOO=a b", "enter")
	flags, secrets := v.form.ov.flags(v.form)
	if want := []string{"--set", "*", "idle_limit=10m", "--set", "code", "env.FOO=a b"}; !slices.Equal(flags, want) {
		t.Errorf("flags %q, want %q", flags, want)
	}
	if want := map[string][]string{"*": {"env.GH_TOKEN=s3cret"}}; len(secrets) != 1 || !slices.Equal(secrets["*"], want["*"]) {
		t.Errorf("secrets %v", secrets)
	}
	if s := screen(v); strings.Contains(s, "s3cret") || !strings.Contains(s, "--set-file /dev/fd/<pipe>") {
		t.Errorf("the secret shows, or its pipe does not:\n%s", s)
	}
	v = typeKeys(v, "esc")
	if s := screen(v); strings.Contains(s, "s3cret") || !strings.HasSuffix(v.form.launch().command(), `--set '*' idle_limit=10m --set code 'env.FOO=a b' --set-file /dev/fd/<pipe>`) {
		t.Errorf("the form's command:\n%s", s)
	}
	v = typeKeys(v, "ctrl+s")
	if !v.done || strings.Contains(strings.Join(v.launch.args, " "), "s3cret") || v.launch.secrets["*"][0] != "env.GH_TOKEN=s3cret" {
		t.Errorf("start: done %v, args %q\n%s", v.done, v.launch.args, screen(v))
	}

	// The overrides last for one run: the next form starts from the file.
	v.done, v.form = false, nil
	v = typeKeys(v, "enter")
	if n := v.form.ov.edited(v.form, -1); n != 0 {
		t.Errorf("the next run keeps %d overrides", n)
	}
}

// A secret reaches run through a pipe, never its arguments.
func TestListSecretsGoThroughAPipe(t *testing.T) {
	l := launch{args: []string{"run", "team", "--tui"}, secrets: map[string][]string{"*": {"env.GH_TOKEN=s3cret"}}}
	args, done, err := pipeSecrets(l)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if strings.Contains(strings.Join(args, " "), "s3cret") || args[len(args)-2] != "--set-file" || !strings.HasPrefix(args[len(args)-1], "/dev/fd/") {
		t.Fatalf("args %q", args)
	}
	data, err := os.ReadFile(args[len(args)-1])
	if err != nil {
		t.Fatal(err)
	}
	var got map[string][]string
	if err := json.Unmarshal(data, &got); err != nil || got["*"][0] != "env.GH_TOKEN=s3cret" {
		t.Errorf("the pipe holds %s", data)
	}
}

func TestSetPinsADecisionModelFromTheCommandLine(t *testing.T) {
	f := listProject(t)
	team := filepath.Join(catalog.LooprailsDir(f.project), "team.toml")
	if code, _, errOut := runCLI(t, "validate", "--set", "@triage", "llm=1", team); code != 0 {
		t.Errorf("exit %d: %s", code, errOut)
	}
	if code, out, errOut := runCLI(t, "validate", "--set", "@triage", "llm=2", team); code != 2 || !strings.Contains(out+errOut, "llm=2, but the decision model has 2 llm rows, from 0 to 1") {
		t.Errorf("exit %d: %s%s", code, out, errOut)
	}
}
