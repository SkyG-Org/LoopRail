package install

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// checkFixture is a project and a home with every harness found, pi and
// grok on its PATH.
type checkFixture struct {
	project, home, path string
}

func newCheckFixture(t *testing.T) checkFixture {
	t.Helper()
	f := checkFixture{project: t.TempDir(), home: t.TempDir(), path: t.TempDir()}
	for _, name := range []string{"grok", "pi"} {
		if err := os.WriteFile(filepath.Join(f.path, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f checkFixture) options(global bool, command ...string) Options {
	if len(command) == 0 {
		command = []string{"looprail"}
		if global {
			command = []string{"/opt/bin/looprail"}
		}
	}
	return Options{Dir: f.project, Home: f.home, Global: global, Path: f.path, Getenv: func(string) string { return "" }, Command: command}
}

func (f checkFixture) install(t *testing.T, o Options) {
	t.Helper()
	if r := Install(o); r.Failed() {
		t.Fatalf("install: %+v", r.Files)
	}
}

// outdated is the check's files by path, as "status reason".
func outdated(t *testing.T, o Options) (map[string]string, Report) {
	t.Helper()
	r := Check(o)
	out := map[string]string{}
	for _, f := range r.Files {
		out[f.Path] = strings.TrimSpace(f.Status + " " + f.Reason)
	}
	return out, r
}

func wantCurrent(t *testing.T, what string, o Options) {
	t.Helper()
	files, r := outdated(t, o)
	if !*r.Installed || *r.Outdated || len(files) != 0 {
		t.Errorf("%s: installed %v, outdated %v: %v", what, *r.Installed, *r.Outdated, files)
	}
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCheckAfterInstallIsCurrent(t *testing.T) {
	for _, global := range []bool{false, true} {
		f := newCheckFixture(t)
		o := f.options(global)
		if _, r := outdated(t, o); *r.Installed || *r.Outdated {
			t.Errorf("global %v: nothing installed, but installed %v, outdated %v", global, *r.Installed, *r.Outdated)
		}
		f.install(t, o)
		wantCurrent(t, "after install", o)
		for _, it := range newPlan(o).items {
			data := read(t, it.file.Path)
			if it.marker != nil && readMarker([]byte(data)) == "" {
				t.Errorf("global %v: %s has no marker:\n%s", global, it.file.Path, data)
			}
			if it.marker == nil {
				if _, ok := readManifest(f.home).Files[it.file.Path]; !ok {
					t.Errorf("global %v: the manifest does not list %s", global, it.file.Path)
				}
			}
		}
	}
}

func TestCheckSkillKeepsFrontMatterFirst(t *testing.T) {
	f := newCheckFixture(t)
	o := f.options(false)
	f.install(t, o)
	skill := read(t, filepath.Join(f.project, ".claude/skills/looprail/SKILL.md"))
	if !strings.HasPrefix(skill, "---\nname: looprail\n") || !strings.Contains(skill, "\n---\n<!-- looprail-install: sha256:") {
		t.Errorf("SKILL.md:\n%s", skill)
	}
	toml := read(t, filepath.Join(f.project, ".codex/config.toml"))
	if !strings.Contains(toml, "[mcp_servers.looprail]\n# looprail-install: sha256:") {
		t.Errorf("config.toml:\n%s", toml)
	}
	f.install(t, f.options(true))
	yml := read(t, filepath.Join(f.home, ".config/goose/config.yaml"))
	if !strings.Contains(yml, "extensions:\n  # looprail-install: sha256:") {
		t.Errorf("config.yaml:\n%s", yml)
	}
}

// TestCheckLegacyInstall is an install an older build made, with no
// markers and no manifest: every file counts as outdated, even one whose
// body is what this build writes.
func TestCheckLegacyInstall(t *testing.T) {
	f := newCheckFixture(t)
	p := func(rel string) string { return filepath.Join(f.project, rel) }
	put(t, p(".mcp.json"), `{"mcpServers": {"looprail": {"command": "looprail", "args": ["mcp"]}}}`)
	put(t, p(".claude/skills/looprail/SKILL.md"), Skill)
	put(t, p(".codex/config.toml"), "[mcp_servers.looprail]\ncommand = \"looprail\"\nargs = [\"mcp\"]\n")
	files, r := outdated(t, f.options(false))
	if !*r.Installed || !*r.Outdated || r.Update != "looprail install" {
		t.Fatalf("installed %v, outdated %v, update %q", *r.Installed, *r.Outdated, r.Update)
	}
	for _, rel := range []string{".mcp.json", ".claude/skills/looprail/SKILL.md", ".codex/config.toml"} {
		if files[p(rel)] != "outdated "+ReasonNoMarker {
			t.Errorf("%s: %q", rel, files[p(rel)])
		}
	}
	if files[p(".pi/mcp.json")] != Missing {
		t.Errorf(".pi/mcp.json: %q", files[p(".pi/mcp.json")])
	}
	f.install(t, f.options(false))
	wantCurrent(t, "after install", f.options(false))
}

// TestCheckCodexInlineEntry is a Codex entry written as an inline table,
// which holds no marker: the manifest holds its checksum, so install makes
// it current and keeps its form.
func TestCheckCodexInlineEntry(t *testing.T) {
	f := newCheckFixture(t)
	o := f.options(false)
	codex := filepath.Join(f.project, ".codex/config.toml")
	inline := "[mcp_servers]\nlooprail = { command = \"looprail\", args = [\"mcp\"] }\n"
	put(t, codex, inline)
	if files, _ := outdated(t, o); files[codex] != "outdated "+ReasonNoMarker {
		t.Errorf("before install: %q", files[codex])
	}
	f.install(t, o)
	wantCurrent(t, "after install", o)
	if got := read(t, codex); got != inline {
		t.Errorf("install rewrote the inline entry:\n%s", got)
	}
}

func TestCheckFindsEdits(t *testing.T) {
	f := newCheckFixture(t)
	o := f.options(false)
	f.install(t, o)
	skill := filepath.Join(f.project, ".claude/skills/looprail/SKILL.md")
	stamped := read(t, skill)

	put(t, skill, string(stripMarker([]byte(stamped))))
	if files, _ := outdated(t, o); files[skill] != "outdated "+ReasonNoMarker {
		t.Errorf("removed marker: %q", files[skill])
	}

	put(t, skill, stamped+"my own line\n")
	if files, _ := outdated(t, o); files[skill] != "outdated "+ReasonEdited {
		t.Errorf("edited body: %q", files[skill])
	}

	put(t, skill, string(stamp(skill, []byte("an older skill\n"))))
	if files, _ := outdated(t, o); files[skill] != "outdated "+ReasonOlder {
		t.Errorf("older build: %q", files[skill])
	}

	codex := filepath.Join(f.project, ".codex/config.toml")
	put(t, codex, strings.Replace(read(t, codex), `command = "looprail"`, `command = "/mine/looprail"`, 1))
	if files, _ := outdated(t, o); files[codex] != "outdated "+ReasonEdited {
		t.Errorf("edited TOML entry: %q", files[codex])
	}

	f.install(t, o)
	wantCurrent(t, "after install", o)
	if read(t, skill) != stamped {
		t.Error("install did not bring the skill back")
	}
}

// TestCheckCommandChanges is two binaries sharing a global install, and a
// dev build: each registers its own path, so each finds the other's install
// outdated, by its content alone.
func TestCheckCommandChanges(t *testing.T) {
	f := newCheckFixture(t)
	a, b := f.options(true, "/a/looprail"), f.options(true, "/b/looprail-dev")
	f.install(t, a)
	wantCurrent(t, "a", a)
	files, r := outdated(t, b)
	if !*r.Outdated {
		t.Fatal("b finds a's install current")
	}
	for _, rel := range []string{".claude.json", ".codex/config.toml", ".config/goose/config.yaml", ".claude/settings.json"} {
		if got := files[filepath.Join(f.home, rel)]; got != "outdated "+ReasonOlder {
			t.Errorf("%s: %q", rel, got)
		}
	}
	f.install(t, b)
	wantCurrent(t, "b", b)
	settings := read(t, filepath.Join(f.home, ".claude/settings.json"))
	if strings.Count(settings, "hook post-tool-use") != 1 {
		t.Errorf("a binary not named looprail added a second hook:\n%s", settings)
	}
}

// TestCheckProjectCopied is a project installed on one machine and copied
// to another, whose manifest does not list its JSON files.
func TestCheckProjectCopied(t *testing.T) {
	f := newCheckFixture(t)
	o := f.options(false)
	f.install(t, o)
	if err := os.RemoveAll(StateDir(f.home)); err != nil {
		t.Fatal(err)
	}
	files, r := outdated(t, o)
	if !*r.Installed || !*r.Outdated {
		t.Fatalf("installed %v, outdated %v", *r.Installed, *r.Outdated)
	}
	for path, got := range files {
		if filepath.Ext(path) != ".json" || got != "outdated "+ReasonNoMarker {
			t.Errorf("%s: %q", path, got)
		}
	}
	f.install(t, o)
	wantCurrent(t, "after install", o)
}

func TestCheckAndInstallRemoveOnlyMarkedFiles(t *testing.T) {
	f := newCheckFixture(t)
	o := f.options(false)
	f.install(t, o)
	dir := filepath.Join(f.project, ".pi/extensions/looprail")
	old := filepath.Join(dir, "old.ts")
	put(t, old, string(stamp(old, []byte("export {};\n"))))
	mine := filepath.Join(dir, "mine.ts")
	put(t, mine, "export {};\n")
	files, r := outdated(t, o)
	if !*r.Outdated || files[old] != ToRemove || files[mine] != "" {
		t.Fatalf("outdated %v: %v", *r.Outdated, files)
	}
	r = Install(o)
	removed := false
	for _, file := range r.Files {
		if file.Path == old && file.Status == Removed {
			removed = true
		}
	}
	if !removed {
		t.Errorf("install did not report removing %s: %+v", old, r.Files)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("install left the file with the marker")
	}
	if _, err := os.Stat(mine); err != nil {
		t.Errorf("install removed a file without the marker: %v", err)
	}
	wantCurrent(t, "after install", o)
}

// TestCheckAndInstallRemoveRetiredPaths checks that a file the manifest
// lists, in a folder this build no longer writes into, is removed when it
// carries the marker, and that a config this build no longer writes is
// left with a note and forgotten.
func TestCheckAndInstallRemoveRetiredPaths(t *testing.T) {
	f := newCheckFixture(t)
	o := f.options(false)
	f.install(t, o)
	skill := filepath.Join(f.project, ".old/skills/looprail/SKILL.md")
	put(t, skill, string(stamp(skill, []byte("old skill\n"))))
	mine := filepath.Join(f.project, ".old/skills/looprail/notes.md")
	put(t, mine, "my notes\n")
	config := filepath.Join(f.project, ".old/mcp.json")
	put(t, config, `{"mcpServers": {"looprail": {"command": "looprail", "args": ["mcp"]}}}`)
	err := saveManifest(f.home, func(m Manifest) {
		m.Files[skill] = ManifestEntry{Sum: "sha256:x", Kind: KindSkill, Scope: f.project, Harnesses: []string{"Old"}}
		m.Files[mine] = ManifestEntry{Sum: "sha256:x", Kind: KindSkill, Scope: f.project, Harnesses: []string{"Old"}}
		m.Files[config] = ManifestEntry{Sum: "sha256:x", Kind: KindMCP, Scope: f.project, Harnesses: []string{"Old"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	files, r := outdated(t, o)
	if !*r.Outdated || files[skill] != ToRemove || files[mine] != "" || files[config] != "" || len(files) != 1 {
		t.Fatalf("outdated %v: %v", *r.Outdated, files)
	}
	if !slices.ContainsFunc(r.Notes, func(n string) bool { return strings.HasPrefix(n, config+" ") }) {
		t.Errorf("check says nothing of %s: %v", config, r.Notes)
	}
	r = Install(o)
	if !slices.ContainsFunc(r.Notes, func(n string) bool { return strings.HasPrefix(n, config+" ") }) {
		t.Errorf("install says nothing of %s: %v", config, r.Notes)
	}
	if _, err := os.Stat(skill); err == nil {
		t.Error("install left the retired file with the marker")
	}
	for _, kept := range []string{mine, config} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("install removed %s: %v", kept, err)
		}
	}
	m := readManifest(f.home)
	for _, gone := range []string{skill, config} {
		if _, ok := m.Files[gone]; ok {
			t.Errorf("the manifest still lists %s", gone)
		}
	}
	wantCurrent(t, "after install", o)
}

// TestCheckStrayMarkedFileIsNotAnInstall checks that a marked file left in
// a looprail folder, with no registration and no manifest entry, does not
// make the scope installed.
func TestCheckStrayMarkedFileIsNotAnInstall(t *testing.T) {
	f := newCheckFixture(t)
	o := f.options(false)
	old := filepath.Join(f.project, ".pi/extensions/looprail/old.ts")
	put(t, old, string(stamp(old, []byte("export {};\n"))))
	files, r := outdated(t, o)
	if *r.Installed || *r.Outdated || files[old] != ToRemove {
		t.Errorf("installed %v, outdated %v: %v", *r.Installed, *r.Outdated, files)
	}
}

// TestInstallFailsWhenTheManifestCannotBeWritten checks that install
// reports the manifest failed, so an auto-update is not taken for done.
func TestInstallFailsWhenTheManifestCannotBeWritten(t *testing.T) {
	f := newCheckFixture(t)
	put(t, StateDir(f.home), "not a folder\n")
	r := Install(f.options(false))
	if !r.Failed() || !slices.ContainsFunc(r.Files, func(file File) bool {
		return file.Kind == KindManifest && file.Status == Failed && file.Path == manifestPath(f.home)
	}) {
		t.Errorf("install did not report the manifest failed: %+v", r.Files)
	}
}

// TestCheckKeepsAHarnessNotFound checks that a harness install no longer
// finds keeps its files: its folder is not checked.
func TestCheckKeepsAHarnessNotFound(t *testing.T) {
	f := newCheckFixture(t)
	f.install(t, f.options(false))
	o := f.options(false)
	o.Path = t.TempDir()
	files, _ := outdated(t, o)
	for path, got := range files {
		if strings.Contains(path, ".pi") {
			t.Errorf("%s: %q", path, got)
		}
	}
}

func TestCheckReadsOnly(t *testing.T) {
	f := newCheckFixture(t)
	p := filepath.Join(f.project, ".mcp.json")
	put(t, p, `{"mcpServers": {"looprail": {"command": "/old", "args": ["mcp"]}}}`)
	Check(f.options(false))
	Check(f.options(true))
	if got := read(t, p); !strings.Contains(got, "/old") {
		t.Errorf("check changed %s", p)
	}
	entries, _ := os.ReadDir(f.project)
	home, _ := os.ReadDir(f.home)
	if len(entries) != 1 || len(home) != 0 {
		t.Errorf("check wrote files: %v %v", entries, home)
	}
}
