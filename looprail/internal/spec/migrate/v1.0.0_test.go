package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

// TestMigrateCorpus migrates every file of the corpus, the repo's looprails
// at 0.10.0. Only the lines of the places a fix names change, a second run
// changes nothing, and once the places left by hand are done as the
// hand-moved copy did them, the file loads to the same schemas and agents as
// that copy.
func TestMigrateCorpus(t *testing.T) {
	const corpus, moved = "testdata/1.0.0/corpus", "testdata/1.0.0/moved"
	var files []string
	err := filepath.WalkDir(corpus, func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			rel, _ := filepath.Rel(corpus, path)
			files = append(files, rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != corpusFiles {
		t.Fatalf("found %d files under %s, not corpusFiles, %d: %s", len(files), corpus, corpusFiles, corpusHint)
	}
	for _, rel := range files {
		t.Run(rel, func(t *testing.T) {
			src := read(t, filepath.Join(corpus, rel))
			orig := parse(t, rel, src)
			d := parse(t, rel, src)
			changes, byHand, err := Run(d, []Migrator{v1_0_0})
			if err != nil {
				t.Fatal(err)
			}
			checkChangedLines(t, orig, d, slices.Concat(changes, byHand))

			again := parse(t, rel, d.Bytes())
			if more, _, err := Run(again, []Migrator{v1_0_0}); err != nil || len(more) > 0 || again.String() != d.String() {
				t.Errorf("a second run changed %v: %v", more, err)
			}

			_, err = load(t, rel, d.Bytes())
			for _, e := range loadFields(err) {
				if !slices.ContainsFunc(byHand, func(c Change) bool { return strings.HasPrefix(e, c.Key) }) {
					t.Errorf("load error at no place left by hand: %s", e)
				}
			}
			hand := parse(t, rel, read(t, filepath.Join(moved, rel)))
			for _, c := range byHand {
				doByHand(t, d, hand, c)
			}
			got, err := load(t, rel, d.Bytes())
			if err != nil {
				t.Fatalf("done by hand, it does not load: %v", err)
			}
			want, err := load(t, rel, hand.Bytes())
			if err != nil {
				t.Fatalf("the hand-moved copy does not load: %v", err)
			}
			if pinned[rel] {
				unpin(got, want)
			}
			compareLoaded(t, got, want)
		})
	}
}

// corpusFiles is how many files testdata/1.0.0/corpus holds, so that a
// file lost from it fails the corpus tests rather than going untested.
const corpusFiles = 43

// corpusHint says what to do when the corpus count is wrong.
const corpusHint = "a released migrator's test data is frozen, so restore a corpus file that went; when you add one, with its hand-moved copy under testdata/1.0.0/moved, raise corpusFiles"

// pinned are the files whose hand-moved copy chose a model for an inline
// agent that left it to the harness, which the migrator does not choose.
var pinned = map[string]bool{
	"looprail/internal/front/render/testdata/looprails/ahead.toml":  true,
	"looprail/internal/front/render/testdata/looprails/fanout.toml": true,
	"looprail/internal/front/render/testdata/looprails/ship.toml":   true,
}

// unpin takes out of want's rows the model each row of got leaves to its
// harness.
func unpin(got, want *spec.File) {
	for _, s := range got.Steps {
		w := slices.IndexFunc(want.Steps, func(o *spec.Step) bool { return o.Field == s.Field })
		if s.Agent == nil || w < 0 || want.Steps[w].Agent == nil {
			continue
		}
		g, h := got.NamedAgent(s.Agent.Name), want.NamedAgent(want.Steps[w].Agent.Name)
		for i := range min(len(g.LLM), len(h.LLM)) {
			if g.LLM[i].Model == "" {
				h.LLM[i].Model = ""
			}
		}
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func parse(t *testing.T, name string, src []byte) *Doc {
	t.Helper()
	d, err := Parse(name, src)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// checkChangedLines fails on a line of orig that the migration took out or
// changed outside every place a change names.
func checkChangedLines(t *testing.T, orig, d *Doc, changes []Change) {
	t.Helper()
	type lines struct{ from, to int }
	var places []lines
	for _, c := range changes {
		if from, to := keyLines(orig, c.key); from > 0 {
			places = append(places, lines{from, to})
		}
	}
	for _, op := range lineOps(splitLines(orig.String()), splitLines(d.String())) {
		if op.kind != '-' {
			continue
		}
		if !slices.ContainsFunc(places, func(p lines) bool { return op.aLine >= p.from && op.aLine <= p.to }) {
			t.Errorf("line %d changed, in no place a change names: %q", op.aLine, op.text)
		}
	}
}

// keyLines is the first and last line, from 1, of the text the key at k and
// everything under it are written in.
func keyLines(d *Doc, k Key) (from, to int) {
	n := d.find(k)
	if n == nil {
		return 0, 0
	}
	lo, hi := len(d.src), -1
	add := func(s span) {
		if s.end > s.start {
			lo, hi = min(lo, s.start), max(hi, s.end-1)
		}
	}
	var walk func(*node)
	walk = func(n *node) {
		for _, df := range n.defs {
			add(df.seg)
			add(df.val)
			add(df.line)
			if df.sec != nil && n.parent != nil {
				add(span{df.sec.start, df.sec.content})
			}
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(n)
	if hi < 0 {
		return 0, 0
	}
	line := func(at int) int { return 1 + strings.Count(string(d.src[:at]), "\n") }
	return line(lo), line(hi)
}

// load loads the file as looprail does, from a folder that holds a brief
// for each brief it names.
func load(t *testing.T, rel string, data []byte) (*spec.File, error) {
	t.Helper()
	data = laterHops(t, rel, data)
	dir := t.TempDir()
	path := filepath.Join(dir, filepath.Base(rel))
	writeFile(t, path, string(data))
	d := parse(t, rel, data)
	briefs := []Key{{"operator", "brief"}}
	for _, s := range steps(d) {
		briefs = append(briefs, s.Add("brief"))
	}
	for _, k := range briefs {
		if b, ok := d.GetString(k); ok {
			writeFile(t, filepath.Join(dir, b), "Do the step.\n")
		}
	}
	return spec.Load(path)
}

// laterHops moves a 1.0.0 file on through the migrators after 1.0.0, since
// the loader reads only the output of the last.
func laterHops(t *testing.T, rel string, data []byte) []byte {
	t.Helper()
	d := parse(t, rel, data)
	if v, _ := d.GetString(Key{"metadata", "spec_version"}); v != "1.0.0" {
		return data
	}
	chain, err := Path("1.0.0", spec.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Run(d, chain); err != nil {
		t.Fatal(err)
	}
	return d.Bytes()
}

// loadFields lists the field each load error names.
func loadFields(err error) []string {
	var errs spec.Errors
	if !errors.As(err, &errs) {
		if err != nil {
			return []string{err.Error()}
		}
		return nil
	}
	var out []string
	for _, e := range errs {
		out = append(out, e.Field)
	}
	return out
}

// doByHand makes the change c leaves by hand as the hand-moved copy hand
// made it.
func doByHand(t *testing.T, d, hand *Doc, c Change) {
	t.Helper()
	switch c.Fix {
	case "llm-removed-provider":
		for _, k := range d.Keys(c.key) {
			if !slices.Contains(hand.Keys(c.key), k) {
				_ = d.Remove(c.key.Add(k))
			}
		}
		for _, k := range hand.Keys(c.key) {
			v, _ := hand.Get(c.key.Add(k))
			_ = d.Set(c.key.Add(k), v)
		}
	case "state-default":
		v, _ := hand.Get(c.key.Add("default"))
		_ = d.Set(c.key.Add("default"), v)
	}
	if err := d.takeErr(); err != nil {
		t.Fatalf("doing %s by hand: %v", c.Fix, err)
	}
}

type decl struct {
	Schema, Default any
}

type agentRows struct {
	Lifetime string
	Rows     []agentRow
}

type agentRow struct {
	Argv   []string
	Model  string
	Config map[string]any
}

// compareLoaded compares the schemas of the inputs, outputs and state of
// two loaded files, and the agent each step, override and operator runs on,
// whatever its name.
func compareLoaded(t *testing.T, got, want *spec.File) {
	t.Helper()
	if g, w := decls(got), decls(want); !reflect.DeepEqual(g, w) {
		t.Errorf("declarations differ:\n got %v\nwant %v", g, w)
	}
	if g, w := agents(t, got), agents(t, want); !reflect.DeepEqual(g, w) {
		t.Errorf("agents differ:\n got %+v\nwant %+v", g, w)
	}
}

func decls(f *spec.File) map[string]decl {
	out := map[string]decl{}
	for _, in := range f.Static {
		out["inputs."+in.Name] = decl{plainValue(in.Written), plainValue(in.Default)}
	}
	for _, s := range f.Steps {
		for name, o := range s.Outputs {
			out[s.Field+".outputs."+name] = decl{plainValue(o.Written), nil}
		}
	}
	for _, s := range f.State {
		out["state."+s.Name] = decl{plainValue(s.Written), plainValue(s.Default)}
	}
	return out
}

func agents(t *testing.T, f *spec.File) map[string]agentRows {
	t.Helper()
	extra := map[string][]string{}
	for name, h := range f.Harnesses {
		extra[name] = h.Command
	}
	of := func(a *spec.Agent) agentRows {
		n := f.NamedAgent(a.Name)
		if n == nil {
			t.Fatalf("no agent %s", a.Name)
		}
		out := agentRows{Lifetime: n.Lifetime}
		for _, l := range n.LLM {
			argv, err := harness.ResolveCommand(l.Provider, l.Command, extra)
			if err != nil {
				t.Fatal(err)
			}
			out.Rows = append(out.Rows, agentRow{argv, l.Model, l.Config})
		}
		return out
	}
	out := map[string]agentRows{}
	for _, s := range f.Steps {
		if s.Agent != nil {
			out[s.Field] = of(s.Agent)
		}
		for i, o := range s.Override {
			out[s.Field+".override"+string(rune('0'+i))] = of(o.Agent)
		}
	}
	if f.Operator != nil && f.Operator.Agent != nil {
		out["operator"] = of(f.Operator.Agent)
	}
	return out
}

const byHandFile = `[metadata]
spec_version = "0.10.0"
name = "byhand"
description = "Leaves three places by hand."

[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "ollama" # a local model
model = "qwen3:8b"
endpoint = "http://localhost:11434"
auth_env = "OLLAMA_KEY"

[state.phase]
type = "enum"
description = "Where the work is."
values = ["plan", "build"]

[[step.check]]
kind = "shell"
description = "Checks."
run = ["./check.sh > $LOOPRAIL_OUTPUTS"]

[step.check.outputs]
clean = { type = "bool", description = "Whether it passed." }

[[step.ask]]
kind = "agent"
description = "Asks."
agent = { name = "local" }
prompt = "Say hi."
`

// TestByHandKept checks that the places left by hand keep their text, and
// that each is named with its line.
func TestByHandKept(t *testing.T) {
	d := parse(t, "byhand.toml", []byte(byHandFile))
	_, byHand, err := Run(d, []Migrator{v1_0_0})
	if err != nil {
		t.Fatal(err)
	}
	var fixes []string
	lines := strings.Split(d.String(), "\n")
	for _, c := range byHand {
		fixes = append(fixes, c.Fix)
		if c.Line < 1 || c.Line > len(lines) || c.Note == "" {
			t.Fatalf("%+v names no line", c)
		}
		if want := map[string]string{
			"state-default":        "[state.phase]",
			"shell-boolean":        "clean = ",
			"llm-removed-provider": "[[agents.local.llm]]",
		}[c.Fix]; !strings.HasPrefix(lines[c.Line-1], want) {
			t.Errorf("%s names line %d, %q, not %q", c.Fix, c.Line, lines[c.Line-1], want)
		}
	}
	if want := []string{"state-default", "shell-boolean", "llm-removed-provider"}; !slices.Equal(fixes, want) {
		t.Errorf("left by hand %v, want %v", fixes, want)
	}
	row := "[[agents.local.llm]]\nprovider = \"ollama\" # a local model\nmodel = \"qwen3:8b\"\nendpoint = \"http://localhost:11434\"\nauth_env = \"OLLAMA_KEY\"\n"
	if !strings.Contains(d.String(), row) {
		t.Errorf("the removed provider's row changed:\n%s", d)
	}
	if d.Has(Key{"state", "phase", "default"}) {
		t.Error("state.phase got a default the author must choose")
	}
}

// TestShellWrites checks that a shell step writes only the state entries
// its run writes a line for, not those it reads or that a longer name, a
// flag or a comparison holds.
func TestShellWrites(t *testing.T) {
	const file = `[metadata]
spec_version = "1.0.0"
name = "writes"
description = "Writes state."

[state.done]
schema = { type = "boolean" }
[state.ok]
schema = { type = "boolean" }
[state.mode]
schema = { type = "boolean" }
[state.count]
schema = { type = "integer" }
[state.list]
schema = { type = "array" }
[state.set]
schema = { type = "boolean" }

[[step.s]]
kind = "shell"
description = "Writes."
state_update = { set = { set = "outputs.x" } }
run = [
  'if [ "$(jq .done $LOOPRAIL_STATE)" == true ]; then echo ok=true >> $LOOPRAIL_STATE_UPDATES; fi',
  './build --mode=fast',
  'echo "modes=1" >> $LOOPRAIL_STATE_UPDATES',
  "echo 'list+=[1]' >> $LOOPRAIL_STATE_UPDATES",
  'printf "count=%d\n" 3 >> $LOOPRAIL_STATE_UPDATES',
]
`
	d := parse(t, "writes.toml", []byte(file))
	if got, want := shellWrites(d, Key{"step", "s", 0}), []string{"ok", "count", "list", "set"}; !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))) {
		t.Errorf("shellWrites = %v, want %v", got, want)
	}

	// Each run also writes list. An assignment that reaches no write is
	// none, a computed name may be any entry, and a block's output is what
	// it holds.
	for _, c := range []struct{ line, want string }{
		{`local ok=1`, "list"},
		{`done=$(cat f)`, "list"},
		{`env mode=x cmd`, "list"},
		{`echo "$K=true" >> $LOOPRAIL_STATE_UPDATES`, "done list mode ok"},
		{`[ mode==fast ] || [ $mode==fast ] && echo ok=true >> $LOOPRAIL_STATE_UPDATES`, "list ok"},
		{`echo 'list+=[1]' >> $LOOPRAIL_STATE_UPDATES`, "list"},
		{`{ echo ok=true; echo done=false; } >> $LOOPRAIL_STATE_UPDATES`, "done list ok"},
	} {
		file := fmt.Sprintf(`[metadata]
spec_version = "1.0.0"
name = "writes"
description = "Writes state."

[state.done]
schema = { type = "boolean" }
[state.ok]
schema = { type = "boolean" }
[state.mode]
schema = { type = "boolean" }
[state.list]
schema = { type = "array" }

[[step.s]]
kind = "shell"
description = "Writes."
run = ['echo list=[] >> $LOOPRAIL_STATE_UPDATES', %q]
`, c.line)
		d := parse(t, "writes.toml", []byte(file))
		if got := strings.Join(slices.Sorted(slices.Values(shellWrites(d, Key{"step", "s", 0}))), " "); got != c.want {
			t.Errorf("%s: shellWrites = %q, want %q", c.line, got, c.want)
		}
	}
}

// TestAgentNamedShares checks that equal inline agents share one named
// agent, different ones get one each, and every change says the session
// now lasts through the on_fail retries.
func TestAgentNamedShares(t *testing.T) {
	for _, name := range []string{"before.toml", "before.json"} {
		d := parse(t, name, read(t, filepath.Join("testdata/1.0.0/agent-named", name)))
		changes, _, err := Run(d, []Migrator{v1_0_0})
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]string{}
		for _, s := range []string{"code", "review", "fix"} {
			names[s], _ = d.GetString(Key{"step", s, 0, "agent", "name"})
		}
		if names["code"] == "" || names["code"] != names["fix"] || names["review"] == names["code"] || names["review"] == "review" {
			t.Errorf("%s: agents %v", name, names)
		}
		if got := d.Keys(Key{"agents"}); !slices.Equal(got, []string{"review", "code", "review-2", "region-override", "operator"}) {
			t.Errorf("%s: agents %v", name, got)
		}
		named := 0
		for _, c := range changes {
			if c.Fix == "agent-named" {
				named++
				if !strings.Contains(c.Note, "on_fail retries") {
					t.Errorf("%s: %s: the note says nothing of the session: %s", name, c.Key, c.Note)
				}
			}
		}
		if named != 5 {
			t.Errorf("%s: %d agents named, want 5", name, named)
		}
		if _, err := load(t, name, d.Bytes()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestCheck checks the guides and migrators of the repo, and that the check
// fails on a step with no fix, a mark that differs, an order that differs,
// and a fix with no pair.
func TestCheck(t *testing.T) {
	pairs := os.DirFS("testdata")
	if err := Check(pairs); err != nil {
		t.Fatal(err)
	}
	fixes := []Fix{v1_0_0.Fixes[0], v1_0_0.Fixes[3]}
	guide := lrp.Migration{To: "1.0.0", From: "0.10.0", Steps: []lrp.Step{{ID: "spec-version", Automatic: true}, {ID: "state-default"}}}
	m := Migrator{To: "1.0.0", From: "0.10.0", Fixes: fixes}
	if err := check([]lrp.Migration{guide}, []Migrator{m}, pairs); err != nil {
		t.Fatalf("a guide and migrator that agree: %v", err)
	}
	unpaired := Fix{ID: "unpaired", Auto: true, Find: v1_0_0.Fixes[0].Find, Apply: v1_0_0.Fixes[0].Apply}
	for _, c := range []struct {
		name   string
		guide  []lrp.Step
		fixes  []Fix
		to     string
		failed string
	}{
		{"a step with no fix", append(slices.Clone(guide.Steps), lrp.Step{ID: "shell-boolean"}), fixes, "1.0.0", "step shell-boolean has no fix"},
		{"a fix with no step", guide.Steps[:1], fixes, "1.0.0", "fix state-default has no step"},
		{"a mark that differs", []lrp.Step{{ID: "spec-version", Automatic: true}, {ID: "state-default", Automatic: true}}, fixes, "1.0.0", "step state-default is automatic, and its fix by hand"},
		{"an order that differs", []lrp.Step{guide.Steps[1], guide.Steps[0]}, fixes, "1.0.0", "lists its steps as [state-default spec-version]"},
		{"a fix with no pair", append(slices.Clone(guide.Steps), lrp.Step{ID: "unpaired", Automatic: true}), append(slices.Clone(fixes), unpaired), "1.0.0", "fix unpaired of 1.0.0 has no before.toml"},
		{"a migrator with no guide", guide.Steps, fixes, "2.0.0", "the migrator to 2.0.0 has no guide"},
	} {
		g := guide
		g.Steps = c.guide
		err := check([]lrp.Migration{g}, []Migrator{{To: c.to, From: m.From, Fixes: c.fixes}}, pairs)
		if err == nil || !strings.Contains(err.Error(), c.failed) {
			t.Errorf("%s: %v, want %q", c.name, err, c.failed)
		}
	}
	wrong := Fix{ID: "spec-version", Auto: true, Find: v1_0_0.Fixes[0].Find, Apply: func(*Doc, Place) string { return "" }}
	err := check([]lrp.Migration{guide}, []Migrator{{To: "1.0.0", From: "0.10.0", Fixes: []Fix{wrong, fixes[1]}}}, pairs)
	if err == nil || !strings.Contains(err.Error(), "turns before.toml into") {
		t.Errorf("a fix that does not give its after file: %v", err)
	}
}
