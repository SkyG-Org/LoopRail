package rundir

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestMismatchBriefs(t *testing.T) {
	cp := &Checkpoint{Hash: "h", Briefs: map[string]string{"a.md": "1", "gone.md": "2"}}
	tests := []struct {
		briefs map[string]string
		want   string
	}{
		{map[string]string{"a.md": "1", "gone.md": "2"}, ""},
		{map[string]string{"a.md": "9", "gone.md": "2"}, "the brief a.md changed since the checkpoint"},
		{map[string]string{"a.md": "1"}, "the looprail no longer reads the brief gone.md"},
		{map[string]string{"a.md": "1", "gone.md": "2", "new.md": "3"}, "the checkpoint has no hash of the brief new.md"},
	}
	for _, tt := range tests {
		if got := cp.Mismatch(Checkpoint{Hash: "h", Briefs: tt.briefs}); got != tt.want {
			t.Errorf("briefs %v: %q, want %q", tt.briefs, got, tt.want)
		}
	}
	old := &Checkpoint{Hash: "h"}
	want := "the checkpoint was saved by an older looprail that did not record briefs, so use --fresh"
	if got := old.Mismatch(Checkpoint{Hash: "h", Briefs: map[string]string{"a.md": "1"}}); got != want {
		t.Errorf("old checkpoint: %q, want %q", got, want)
	}
	if got := old.Mismatch(Checkpoint{Hash: "h", Briefs: map[string]string{}}); got != "" {
		t.Errorf("old checkpoint, no briefs: %q", got)
	}
}

func TestMismatchSpecVersions(t *testing.T) {
	cp := &Checkpoint{Hash: "h", SpecVersion: "0.1.0", Briefs: map[string]string{},
		Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}}
	tests := []struct {
		name string
		now  Checkpoint
		want string
	}{
		{"same", Checkpoint{Hash: "h", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}}, ""},
		{"edited", Checkpoint{Hash: "x", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}},
			"the looprail file changed since the checkpoint"},
		{"new version", Checkpoint{Hash: "x", SpecVersion: "0.2.0", Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}},
			"the looprail changed from spec 0.1.0 to 0.2.0 since the checkpoint"},
		{"no version", Checkpoint{Hash: "x", Files: map[string]string{"a.toml": "1", "b.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}},
			"the looprail file changed since the checkpoint"},
		{"referenced", Checkpoint{Hash: "h", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "9", "b.toml": "8"}, SpecVersions: map[string]string{"a.toml": "0.2.0", "b.toml": "0.1.0"}},
			"the referenced looprail a.toml changed from spec 0.1.0 to 0.2.0 since the checkpoint; the referenced looprail b.toml changed since the checkpoint"},
	}
	for _, tt := range tests {
		tt.now.Briefs = map[string]string{}
		if got := cp.Mismatch(tt.now); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestCheckpointWithoutSpecVersionsLoads(t *testing.T) {
	dir := t.TempDir()
	old := `{"loop": "x", "hash": "h", "files": {"a.toml": "1"}, "briefs": {}, "inputs": {}, "saved": "2026-01-02T03:04:05Z"}`
	if err := os.WriteFile(filepath.Join(dir, CheckpointFile), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := ReadCheckpoint(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := Checkpoint{Hash: "x", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "2"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}, Briefs: map[string]string{}, Inputs: map[string]any{}}
	want := "the looprail file changed since the checkpoint; the referenced looprail a.toml changed since the checkpoint"
	if got := cp.Mismatch(now); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestCheckpointRecordsSpecVersions(t *testing.T) {
	dir := t.TempDir()
	w := &CheckpointWriter{Dir: dir, Head: Checkpoint{Looprail: "x", Hash: "h", SpecVersion: "0.1.0", Files: map[string]string{"a.toml": "1"}, SpecVersions: map[string]string{"a.toml": "0.1.0"}}}
	if err := w.Save(w.Head.Checkpoint); err != nil {
		t.Fatal(err)
	}
	cp, err := ReadCheckpoint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cp.SpecVersion != "0.1.0" || cp.SpecVersions["a.toml"] != "0.1.0" {
		t.Errorf("read back spec version %q and %v", cp.SpecVersion, cp.SpecVersions)
	}
}

// agentA and agentB are the named agents of the briefed looprails: each lives for a
// step and has one llm row. The parent and its children define a shared name alike.
const (
	agentA = `
[agents.a]
lifetime = "step"

[[agents.a.llm]]
command = ["a"]
model = "m1"
`
	agentB = `
[agents.b]
lifetime = "step"

[[agents.b.llm]]
command = ["b"]
model = "m2"
`
	agentsAB = agentA + agentB
)

const briefedParent = `
[metadata]
spec_version = "1.0.0"
name = "parent"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "a" }
brief = "main.md"

[[step.fix]]
kind = "agent"
description = "Runs fix."
needs = ["code"]
agent = { name = "a" }
brief = "failover.md"
failover = "agent"

[[step.slugs]]
kind = "shell"
description = "Runs slugs."
run = ["""echo '{"items":[{"slug":"x"}]}' > $LOOPRAIL_OUTPUTS"""]

[step.slugs.outputs]
items = { description = "The items.", schema = { type = "array" } }

[[step.plain]]
kind = "looprail"
description = "Runs plain."
looprail = "plain/child.toml"
for_each = "{{ steps.slugs.outputs.items }}"
needs = ["slugs"]

[[step.over]]
kind = "looprail"
description = "Runs over."
looprail = "over/child.toml"
for_each = "{{ steps.slugs.outputs.items }}"
needs = ["slugs"]

[[step.over.override]]
match = { slug = "x" }
agent = { name = "b" }
` + agentsAB

const briefedChild = `
[metadata]
spec_version = "1.0.0"
name = "child"

[inputs.static]
slug = { description = "The slug.", schema = { type = "string" } }

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "a" }
brief = "brief.md"
` + agentA

func TestHeadRecordsEveryBrief(t *testing.T) {
	dir := t.TempDir()
	// write gives the path as the briefs are keyed, symlinks resolved, as
	// the temporary folder can sit under one (macOS's /var).
	write := func(rel, text string) string {
		t.Helper()
		path := filepath.Join(dir, rel)
		writeFile(t, path, text)
		return spec.Resolved(path)
	}
	wf := write("parent.toml", briefedParent)
	write("plain/child.toml", briefedChild)
	write("over/child.toml", briefedChild)
	briefs := []struct{ kind, path string }{
		{"main", write("main.md", "Change it.\n")},
		{"failover", write("failover.md", "Fix it.\n")},
		{"child", write("plain/brief.md", "Change {{ inputs.slug }}.\n")},
		{"overridden child", write("over/brief.md", "Change {{ inputs.slug }}.\n")},
	}
	head := func() Checkpoint {
		t.Helper()
		f, err := spec.Load(wf)
		if err == nil {
			err = f.LoadRuns(dir)
		}
		if err != nil {
			t.Fatal(err)
		}
		return Head(f, map[string]any{})
	}

	was := head()
	if len(was.Briefs) != len(briefs) {
		t.Errorf("Head records %d briefs, want %d: %v", len(was.Briefs), len(briefs), was.Briefs)
	}
	for _, b := range briefs {
		if was.Briefs[b.path] == "" {
			t.Errorf("Head records no hash of the %s brief %s: %v", b.kind, b.path, was.Briefs)
		}
	}
	w := &CheckpointWriter{Dir: t.TempDir(), Head: was}
	if err := w.Save(engine.Checkpoint{}); err != nil {
		t.Fatal(err)
	}
	saved, err := ReadCheckpoint(w.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Mismatch(head()); got != "" {
		t.Errorf("an unchanged run: %q", got)
	}

	for _, b := range briefs {
		text, err := os.ReadFile(b.path)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, b.path, "Change it differently.\n")
		want := fmt.Sprintf("the brief %s changed since the checkpoint", b.path)
		if got := saved.Mismatch(head()); got != want {
			t.Errorf("the %s brief changed: %q, want %q", b.kind, got, want)
		}
		writeFile(t, b.path, string(text))
	}

	path := filepath.Join(w.Dir, CheckpointFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw := map[string]any{}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	delete(raw, "briefs")
	if data, err = json.Marshal(raw); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(data))
	old, err := ReadCheckpoint(w.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := "the checkpoint was saved by an older looprail that did not record briefs, so use --fresh"; old.Mismatch(head()) != want {
		t.Errorf("a checkpoint without briefs: %q, want %q", old.Mismatch(head()), want)
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	nestedParent = `
[metadata]
spec_version = "1.0.0"
name = "parent"

[[step.kid]]
kind = "looprail"
description = "Runs the child."
looprail = "kid/child.toml"
`
	nestedChild = `
[metadata]
spec_version = "1.0.0"
name = "child"

[[step.grand]]
kind = "looprail"
description = "Runs the grandchild."
looprail = "kid/grand/grand.toml"
`
	nestedGrand = `
[metadata]
spec_version = "1.0.0"
name = "grand"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "a" }
brief = "brief.md"
` + agentA
)

// headOf loads the looprail wf of the project dir and gives its Head.
func headOf(t *testing.T, dir, wf string) Checkpoint {
	t.Helper()
	f, err := spec.Load(wf)
	if err == nil {
		err = f.LoadRuns(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	return Head(f, map[string]any{})
}

func TestHeadRecordsNestedLooprails(t *testing.T) {
	dir := t.TempDir()
	wf := filepath.Join(dir, "parent.toml")
	writeFile(t, wf, nestedParent)
	writeFile(t, filepath.Join(dir, "kid/child.toml"), nestedChild)
	grand := filepath.Join(dir, "kid/grand/grand.toml")
	writeFile(t, grand, nestedGrand)
	brief := filepath.Join(dir, "kid/grand/brief.md")
	writeFile(t, brief, "Change it.\n")

	was := headOf(t, dir, wf)
	for _, ref := range []string{"kid/child.toml", "kid/grand/grand.toml"} {
		if was.Files[ref] == "" || was.SpecVersions[ref] != "1.0.0" {
			t.Errorf("Head records %s with hash %q and spec %q: %v %v", ref, was.Files[ref], was.SpecVersions[ref], was.Files, was.SpecVersions)
		}
	}
	if len(was.Files) != 2 {
		t.Errorf("Head records the files %v, want the child and the grandchild", was.Files)
	}
	key := spec.Resolved(brief)
	if len(was.Briefs) != 1 || was.Briefs[key] == "" {
		t.Errorf("Head records the briefs %v, want the grandchild's %s", was.Briefs, key)
	}
	if got := was.Mismatch(headOf(t, dir, wf)); got != "" {
		t.Errorf("an unchanged run: %q", got)
	}

	writeFile(t, brief, "Change it differently.\n")
	if got, want := was.Mismatch(headOf(t, dir, wf)), fmt.Sprintf("the brief %s changed since the checkpoint", key); got != want {
		t.Errorf("the grandchild's brief changed: %q, want %q", got, want)
	}
	writeFile(t, brief, "Change it.\n")
	writeFile(t, grand, strings.Replace(nestedGrand, `spec_version = "1.0.0"`, `spec_version = "1.1.0"`, 1))
	want := "the referenced looprail kid/grand/grand.toml changed from spec 1.0.0 to 1.1.0 since the checkpoint"
	if got := was.Mismatch(headOf(t, dir, wf)); got != want {
		t.Errorf("the grandchild's file changed: %q, want %q", got, want)
	}
}

// symlinked is a project folder holding the briefed looprails, and a
// symlink to it.
func symlinked(t *testing.T) (real, link string) {
	t.Helper()
	real = t.TempDir()
	writeFile(t, filepath.Join(real, "parent.toml"), briefedParent)
	writeFile(t, filepath.Join(real, "plain/child.toml"), briefedChild)
	writeFile(t, filepath.Join(real, "over/child.toml"), briefedChild)
	for _, b := range []string{"main.md", "failover.md", "plain/brief.md", "over/brief.md"} {
		writeFile(t, filepath.Join(real, b), "Change it.\n")
	}
	link = filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	return real, link
}

func TestBriefsMatchThroughASymlink(t *testing.T) {
	real, link := symlinked(t)
	viaReal := headOf(t, real, filepath.Join(real, "parent.toml"))
	viaLink := headOf(t, link, filepath.Join(link, "parent.toml"))
	if !maps.Equal(viaReal.Briefs, viaLink.Briefs) {
		t.Errorf("the briefs through the real path %v and the symlink %v differ", viaReal.Briefs, viaLink.Briefs)
	}
	if got := viaLink.Mismatch(viaReal); got != "" {
		t.Errorf("from the symlink to the real path: %q", got)
	}
	if got := viaReal.Mismatch(viaLink); got != "" {
		t.Errorf("from the real path to the symlink: %q", got)
	}
}

// An older build keyed the briefs by filepath.Abs alone, through the
// symlink. Such a checkpoint still matches.
func TestUnresolvedBriefKeysStillMatch(t *testing.T) {
	real, link := symlinked(t)
	now := headOf(t, real, filepath.Join(real, "parent.toml"))
	old := now
	old.Briefs = map[string]string{}
	for path, h := range now.Briefs {
		rel, err := filepath.Rel(spec.Resolved(real), path)
		if err != nil {
			t.Fatal(err)
		}
		old.Briefs[filepath.Join(link, rel)] = h
	}
	if got := old.Mismatch(now); got != "" {
		t.Errorf("a checkpoint with briefs keyed through the symlink: %q", got)
	}
}
