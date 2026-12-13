package cli

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.yaml.in/yaml/v3"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/install/pi"
)

type installFixture struct {
	project, home string
}

// newInstallFixture is an empty project and home, with a PATH that holds
// only a fake grok and pi, so every harness install knows is found.
func newInstallFixture(t *testing.T) installFixture {
	f := newBareInstallFixture(t)
	bin := t.TempDir()
	for _, name := range []string{"grok", "pi"} {
		writeFile(t, filepath.Join(bin, name), "#!/bin/sh\n")
		if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	return f
}

// newBareInstallFixture has a PATH with nothing on it, so grok and pi are
// not found.
func newBareInstallFixture(t *testing.T) installFixture {
	f := installFixture{project: t.TempDir(), home: t.TempDir()}
	t.Setenv("HOME", f.home)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GROK_HOME", "")
	t.Setenv("PI_CODING_AGENT_DIR", "")
	return f
}

// extensionFiles is where install writes the pi extension under dir:
// each embedded file, by its path.
func extensionFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(pi.Files, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(pi.Files, rel)
		out[filepath.Join(dir, "looprail", filepath.FromSlash(rel))] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wantExtension(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	files := extensionFiles(t, dir)
	if len(files) < 2 {
		t.Fatalf("the embedded extension has %d files", len(files))
	}
	for path, content := range files {
		want[path] = "created extension pi"
		if got := string(readBytes(t, path)); got != string(install.Stamped(path, []byte(content))) {
			t.Errorf("%s differs from the embedded file", path)
		}
	}
}

type piEntry struct {
	Command  string
	Args     []string
	Exposure string
}

func piMCPEntry(t *testing.T, path string) piEntry {
	t.Helper()
	var doc struct {
		MCPServers map[string]piEntry `json:"mcpServers"`
	}
	if err := json.Unmarshal(readBytes(t, path), &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return doc.MCPServers["looprail"]
}

func (f installFixture) install(t *testing.T, args ...string) install.Report {
	t.Helper()
	var out, errOut lockedBuffer
	code := runInstall(append([]string{"--json", "--project", f.project}, args...), nil, &out, &errOut, selfCommand(t), selfCommand(t))
	var r install.Report
	if err := json.Unmarshal([]byte(out.String()), &r); err != nil {
		t.Fatalf("exit %d: %v: %s %s", code, err, out.String(), errOut.String())
	}
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out.String(), errOut.String())
	}
	return r
}

type registration struct {
	Command string
	Args    []string
}

func jsonEntry(t *testing.T, path string) registration {
	t.Helper()
	var doc struct {
		MCPServers map[string]registration `json:"mcpServers"`
	}
	if err := json.Unmarshal(readBytes(t, path), &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return doc.MCPServers["looprail"]
}

func tomlEntry(t *testing.T, path string) registration {
	t.Helper()
	var doc struct {
		MCPServers map[string]registration `toml:"mcp_servers"`
	}
	if _, err := toml.Decode(string(readBytes(t, path)), &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return doc.MCPServers["looprail"]
}

type gooseExtension struct {
	Enabled bool     `yaml:"enabled"`
	Type    string   `yaml:"type"`
	Name    string   `yaml:"name"`
	Cmd     string   `yaml:"cmd"`
	Args    []string `yaml:"args"`
	Timeout int      `yaml:"timeout"`
}

func gooseEntry(t *testing.T, path string) registration {
	t.Helper()
	var doc struct {
		Extensions map[string]gooseExtension `yaml:"extensions"`
	}
	if err := yaml.Unmarshal(readBytes(t, path), &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	e := doc.Extensions["looprail"]
	if !e.Enabled || e.Type != "stdio" || e.Name != "looprail" || e.Timeout == 0 {
		t.Errorf("%s: goose extension %+v", path, e)
	}
	return registration{Command: e.Cmd, Args: e.Args}
}

func readBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func wantRegistration(t *testing.T, scopeArgs ...string) registration {
	self := selfCommand(t)
	return registration{Command: self[0], Args: append(append(self[1:], "mcp"), scopeArgs...)}
}

// tree is every file under dir with its bytes.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		out[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func statuses(r install.Report) map[string]string {
	out := map[string]string{}
	for _, f := range r.Files {
		out[f.Path] = f.Status + " " + f.Kind + " " + strings.Join(f.Harnesses, ",")
	}
	return out
}

func TestInstallProjectScope(t *testing.T) {
	f := newInstallFixture(t)
	r := f.install(t)
	p := func(rel string) string { return filepath.Join(f.project, rel) }
	want := map[string]string{
		p(".mcp.json"):                        "created mcp Claude Code",
		p(".codex/config.toml"):               "created mcp Codex",
		p(".grok/config.toml"):                "created mcp Grok",
		p(".pi/mcp.json"):                     "created mcp pi",
		p(".claude/skills/looprail/SKILL.md"): "created skill Claude Code",
		p(".grok/skills/looprail/SKILL.md"):   "created skill Grok",
		p(".claude/settings.json"):            "created settings Claude Code",
		p(".agents/skills/looprail/SKILL.md"): "created skill Codex,goose,pi",
	}
	wantExtension(t, p(".pi/extensions"), want)
	if got := statuses(r); !reflect.DeepEqual(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
	if len(r.Skipped) != 0 {
		t.Errorf("skipped %v", r.Skipped)
	}
	reg := wantRegistration(t)
	if got := jsonEntry(t, p(".mcp.json")); !reflect.DeepEqual(got, reg) {
		t.Errorf(".mcp.json %+v, want %+v", got, reg)
	}
	if got, want := piMCPEntry(t, p(".pi/mcp.json")), (piEntry{reg.Command, reg.Args, "direct"}); !reflect.DeepEqual(got, want) {
		t.Errorf(".pi/mcp.json %+v, want %+v", got, want)
	}
	for _, rel := range []string{".codex/config.toml", ".grok/config.toml"} {
		if got := tomlEntry(t, p(rel)); !reflect.DeepEqual(got, reg) {
			t.Errorf("%s %+v, want %+v", rel, got, reg)
		}
	}
	for _, skill := range []string{".claude/skills/looprail/SKILL.md", ".grok/skills/looprail/SKILL.md", ".agents/skills/looprail/SKILL.md"} {
		if got := string(readBytes(t, p(skill))); got != string(install.Stamped(skill, []byte(install.Skill))) {
			t.Errorf("%s: %s", skill, got)
		}
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "goose has no project config file") {
		t.Errorf("no note about goose: %v", r.Notes)
	}
	for path := range tree(t, f.home) {
		if path != filepath.Join(f.home, ".looprail/install/manifest.json") {
			t.Errorf("project scope wrote %s into the home directory", path)
		}
	}
}

func TestInstallGlobalScope(t *testing.T) {
	f := newInstallFixture(t)
	r := f.install(t, "--global")
	h := func(rel string) string { return filepath.Join(f.home, rel) }
	want := map[string]string{
		h(".claude.json"):                     "created mcp Claude Code",
		h(".codex/config.toml"):               "created mcp Codex",
		h(".grok/config.toml"):                "created mcp Grok",
		h(".config/goose/config.yaml"):        "created mcp goose",
		h(".pi/agent/mcp.json"):               "created mcp pi",
		h(".claude/skills/looprail/SKILL.md"): "created skill Claude Code",
		h(".grok/skills/looprail/SKILL.md"):   "created skill Grok",
		h(".claude/settings.json"):            "created settings Claude Code",
		h(".agents/skills/looprail/SKILL.md"): "created skill Codex,goose,pi",
	}
	wantExtension(t, h(".pi/agent/extensions"), want)
	if got := statuses(r); !reflect.DeepEqual(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
	reg := wantRegistration(t, "--global")
	if got := piMCPEntry(t, h(".pi/agent/mcp.json")); got.Exposure != "direct" {
		t.Errorf(".pi/agent/mcp.json exposure %q, want direct", got.Exposure)
	}
	for path, got := range map[string]registration{
		".claude.json":              jsonEntry(t, h(".claude.json")),
		".pi/agent/mcp.json":        jsonEntry(t, h(".pi/agent/mcp.json")),
		".codex/config.toml":        tomlEntry(t, h(".codex/config.toml")),
		".grok/config.toml":         tomlEntry(t, h(".grok/config.toml")),
		".config/goose/config.yaml": gooseEntry(t, h(".config/goose/config.yaml")),
	} {
		if !reflect.DeepEqual(got, reg) {
			t.Errorf("%s: %+v, want %+v", path, got, reg)
		}
	}
	if got := tree(t, f.project); len(got) != 0 {
		t.Errorf("global scope wrote into the project: %v", got)
	}
}

// TestInstallCommands checks the commands install writes: the bare name in
// a project's files, which are committed and shared, and this binary's
// absolute path in the home directory. An entry an older install wrote
// with an absolute path and --dir is brought to the bare form, once.
func TestInstallCommands(t *testing.T) {
	f := newInstallFixture(t)
	p := func(rel string) string { return filepath.Join(f.project, rel) }
	writeFile(t, p(".mcp.json"), `{"mcpServers": {"looprail": {"command": "/old/bin/looprail", "args": ["mcp", "--dir", "/old/project"]}}}`)
	writeFile(t, p(".codex/config.toml"), "[mcp_servers.looprail]\ncommand = \"/old/bin/looprail\"\nargs = [\"mcp\", \"--dir\", \"/old/project\"]\n")
	run := func(args ...string) install.Report {
		t.Helper()
		var out, errOut lockedBuffer
		if code := runPath(t.Context(), processEnviron(), "install", append([]string{"--json", "--project", f.project}, args...), nil, &out, &errOut); code != 0 {
			t.Fatalf("exit %d: %s %s", code, out.String(), errOut.String())
		}
		var r install.Report
		if err := json.Unmarshal([]byte(out.String()), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}

	r := run()
	bare := registration{Command: "looprail", Args: []string{"mcp"}}
	for path, got := range map[string]registration{
		".mcp.json":          jsonEntry(t, p(".mcp.json")),
		".codex/config.toml": tomlEntry(t, p(".codex/config.toml")),
	} {
		if !reflect.DeepEqual(got, bare) {
			t.Errorf("%s: %+v, want %+v", path, got, bare)
		}
		if st := statuses(r)[p(path)]; !strings.HasPrefix(st, "updated ") {
			t.Errorf("%s: %s", path, st)
		}
	}
	for path, content := range tree(t, f.project) {
		if strings.Contains(content, f.project) || strings.Contains(content, "/old/") {
			t.Errorf("%s holds a machine path:\n%s", path, content)
		}
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "from PATH") {
		t.Errorf("no note about PATH: %v", r.Notes)
	}
	before := tree(t, f.project)
	for _, file := range run().Files {
		if file.Status != install.Unchanged {
			t.Errorf("second run %s %s", file.Status, file.Path)
		}
	}
	if !reflect.DeepEqual(tree(t, f.project), before) {
		t.Error("second run changed the project's files")
	}

	run("--global")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := jsonEntry(t, filepath.Join(f.home, ".claude.json")), (registration{Command: self, Args: []string{"mcp", "--global"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("global .claude.json %+v, want %+v", got, want)
	}
}

func TestInstallTwiceChangesNothing(t *testing.T) {
	for _, args := range [][]string{nil, {"--global"}} {
		f := newInstallFixture(t)
		writeFile(t, filepath.Join(f.home, ".codex/config.toml"), "model = \"o3\"\n")
		writeFile(t, filepath.Join(f.project, ".mcp.json"), `{"mcpServers": {"other": {"command": "x"}}}`)
		f.install(t, args...)
		before := map[string]string{}
		for _, dir := range []string{f.home, f.project} {
			for k, v := range tree(t, dir) {
				before[k] = v
			}
		}
		stamp := time.Now().Add(-time.Hour)
		for path := range before {
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		r := f.install(t, args...)
		for _, file := range r.Files {
			if file.Status != install.Unchanged {
				t.Errorf("%v: second run %s %s", args, file.Status, file.Path)
			}
		}
		after := map[string]string{}
		for _, dir := range []string{f.home, f.project} {
			for k, v := range tree(t, dir) {
				after[k] = v
				info, err := os.Stat(k)
				if err != nil {
					t.Fatal(err)
				}
				if !info.ModTime().Equal(stamp) {
					t.Errorf("%v: second run wrote %s", args, k)
				}
			}
		}
		if !reflect.DeepEqual(before, after) {
			t.Errorf("%v: second run changed the files", args)
		}
	}
}

const claudeJSON = `{
  "numStartups": 12,
  "projects": {
    "/work": {"allowedTools": [], "mcpServers": {}}
  },
  "mcpServers": {
    "github": {"type": "stdio", "command": "gh-mcp", "args": ["--x"], "env": {"TOKEN": "a<b&c"}},
    "looprail": {"command": "/old/looprail", "args": ["mcp"], "env": {"KEEP": "1"}}
  },
  "zLast": true
}
`

const codexTOML = `# Codex settings
model = "o3" # the model

[mcp_servers.other]
command = "other-mcp"

[mcp_servers.looprail]
# my note
command = "/old/looprail"
args = ["mcp"]
startup_timeout_sec = 20

[mcp_servers.looprail.env]
KEEP = "1"

[profiles.fast]
model = "o4-mini"
`

const gooseYAML = `# goose config
GOOSE_PROVIDER: anthropic # provider
extensions:
  developer:
    enabled: true
    type: builtin
    name: developer
    timeout: 300
# trailing comment
`

func TestInstallKeepsOtherContent(t *testing.T) {
	f := newInstallFixture(t)
	h := func(rel string) string { return filepath.Join(f.home, rel) }
	writeFile(t, h(".claude.json"), claudeJSON)
	writeFile(t, h(".codex/config.toml"), codexTOML)
	writeFile(t, h(".config/goose/config.yaml"), gooseYAML)
	writeFile(t, h(".claude/skills/other/SKILL.md"), "other skill")
	r := f.install(t, "--global")
	reg := wantRegistration(t, "--global")

	got := statuses(r)
	for _, rel := range []string{".claude.json", ".codex/config.toml", ".config/goose/config.yaml"} {
		if !strings.HasPrefix(got[h(rel)], "updated ") {
			t.Errorf("%s: %s", rel, got[h(rel)])
		}
	}

	if e := jsonEntry(t, h(".claude.json")); !reflect.DeepEqual(e, reg) {
		t.Errorf(".claude.json %+v", e)
	}
	var claude map[string]any
	json.Unmarshal(readBytes(t, h(".claude.json")), &claude)
	var orig map[string]any
	json.Unmarshal([]byte(claudeJSON), &orig)
	servers := orig["mcpServers"].(map[string]any)
	old := servers["looprail"].(map[string]any)
	old["command"], old["args"] = reg.Command, stringsToAny(reg.Args)
	if !reflect.DeepEqual(claude, orig) {
		t.Errorf(".claude.json lost content:\n%s", readBytes(t, h(".claude.json")))
	}
	text := string(readBytes(t, h(".claude.json")))
	if strings.Index(text, `"numStartups"`) > strings.Index(text, `"zLast"`) || !strings.Contains(text, `"a<b&c"`) {
		t.Errorf(".claude.json changed key order or escaping:\n%s", text)
	}

	if e := tomlEntry(t, h(".codex/config.toml")); !reflect.DeepEqual(e, reg) {
		t.Errorf("config.toml %+v", e)
	}
	toml := string(readBytes(t, h(".codex/config.toml")))
	for _, keep := range []string{"# Codex settings\nmodel = \"o3\" # the model\n\n[mcp_servers.other]\ncommand = \"other-mcp\"\n\n[mcp_servers.looprail]\n", "# my note\nstartup_timeout_sec = 20\n\n[mcp_servers.looprail.env]\nKEEP = \"1\"\n\n[profiles.fast]\nmodel = \"o4-mini\"\n"} {
		if !strings.Contains(toml, keep) {
			t.Errorf("config.toml lost %q:\n%s", keep, toml)
		}
	}

	if e := gooseEntry(t, h(".config/goose/config.yaml")); !reflect.DeepEqual(e, reg) {
		t.Errorf("config.yaml %+v", e)
	}
	yml := string(readBytes(t, h(".config/goose/config.yaml")))
	for _, keep := range []string{"# goose config", "GOOSE_PROVIDER: anthropic # provider", "  developer:\n    enabled: true\n    type: builtin", "# trailing comment"} {
		if !strings.Contains(yml, keep) {
			t.Errorf("config.yaml lost %q:\n%s", keep, yml)
		}
	}
	if string(readBytes(t, h(".claude/skills/other/SKILL.md"))) != "other skill" {
		t.Error("another skill changed")
	}

	if r := f.install(t, "--global"); r.Failed() {
		t.Fatalf("%+v", r)
	} else {
		for _, file := range r.Files {
			if file.Status != install.Unchanged {
				t.Errorf("second run %s %s", file.Status, file.Path)
			}
		}
	}
}

func TestInstallKeepsGooseCommentOnlyFile(t *testing.T) {
	f := newInstallFixture(t)
	path := filepath.Join(f.home, ".config/goose/config.yaml")
	comments := "# goose config\n# set GOOSE_PROVIDER here\n\n# another note\n"
	writeFile(t, path, comments)
	if st := statuses(f.install(t, "--global"))[path]; !strings.HasPrefix(st, "updated ") {
		t.Errorf("first run: %s", st)
	}
	first := string(readBytes(t, path))
	if !strings.HasPrefix(first, comments+"extensions:\n") {
		t.Errorf("the comments are not kept as they were:\n%s", first)
	}
	if e, want := gooseEntry(t, path), wantRegistration(t, "--global"); !reflect.DeepEqual(e, want) {
		t.Errorf("entry %+v, want %+v", e, want)
	}
	if st := statuses(f.install(t, "--global"))[path]; !strings.HasPrefix(st, "unchanged ") {
		t.Errorf("second run: %s", st)
	}
	if second := string(readBytes(t, path)); second != first {
		t.Errorf("second run changed the file:\n%s\nwas\n%s", second, first)
	}
}

func stringsToAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func TestInstallLeavesBrokenFile(t *testing.T) {
	t.Setenv("COLUMNS", "1000")
	f := newInstallFixture(t)
	bad := filepath.Join(f.project, ".mcp.json")
	writeFile(t, bad, "{not json")
	var out, errOut lockedBuffer
	code := runInstall([]string{"--project", f.project}, nil, &out, &errOut, selfCommand(t), selfCommand(t))
	if code != 1 {
		t.Errorf("exit %d, want 1: %s %s", code, out.String(), errOut.String())
	}
	if !hasCheck(out.String(), "FAIL", ".mcp.json", "failed, ") {
		t.Errorf("output %s", out.String())
	}
	if string(readBytes(t, bad)) != "{not json" {
		t.Error("the broken file was changed")
	}
	if e := tomlEntry(t, filepath.Join(f.project, ".codex/config.toml")); e.Command == "" {
		t.Error("the other files were not written")
	}
}

// TestInstallRegistrationServes starts the registrations install wrote, as
// the harness would, and checks the server answers the handshake and serves
// the scope each was installed for. Registrations that run the same command
// in the same folder share one server.
func TestInstallRegistrationServes(t *testing.T) {
	f := newInstallFixture(t)
	writeProjectLooprail(t, f.project, "hello.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"hello\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n")
	writeFile(t, filepath.Join(f.home, ".agents/looprails/home.toml"), "[metadata]\nspec_version = \"1.0.0\"\nname = \"home\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n")
	f.install(t)
	f.install(t, "--global")
	h := func(rel string) string { return filepath.Join(f.home, rel) }
	p := func(rel string) string { return filepath.Join(f.project, rel) }
	elsewhere := t.TempDir()
	entries := map[string]struct {
		reg       registration
		dir       string
		want, not string
	}{
		"project .mcp.json":          {jsonEntry(t, p(".mcp.json")), f.project, "hello", ""},
		"project .codex/config.toml": {tomlEntry(t, p(".codex/config.toml")), f.project, "hello", ""},
		"global .claude.json":        {jsonEntry(t, h(".claude.json")), elsewhere, "home", "hello"},
		"global config.toml":         {tomlEntry(t, h(".codex/config.toml")), elsewhere, "home", "hello"},
		"global goose config.yaml":   {gooseEntry(t, h(".config/goose/config.yaml")), elsewhere, "home", "hello"},
		"global pi mcp.json":         {jsonEntry(t, h(".pi/agent/mcp.json")), elsewhere, "home", "hello"},
		"project pi mcp.json":        {jsonEntry(t, p(".pi/mcp.json")), f.project, "hello", ""},
	}
	type server struct {
		reg   registration
		dir   string
		names []string
	}
	var servers []*server
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		e := entries[name]
		i := slices.IndexFunc(servers, func(s *server) bool {
			return s.reg.Command == e.reg.Command && slices.Equal(s.reg.Args, e.reg.Args) && s.dir == e.dir
		})
		if i < 0 {
			servers = append(servers, &server{reg: e.reg, dir: e.dir})
			i = len(servers) - 1
		}
		servers[i].names = append(servers[i].names, name)
	}
	for _, s := range servers {
		names := strings.Join(s.names, ", ")
		cmd := exec.Command(s.reg.Command, s.reg.Args...)
		cmd.Dir = s.dir
		stderr := &lockedBuffer{}
		cmd.Stderr = stderr
		client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		sess, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: cmd, TerminateDuration: 20 * time.Second}, nil)
		if err != nil {
			t.Fatalf("%s: %v\nstderr: %s", names, err, stderr)
		}
		if sess.InitializeResult().ServerInfo.Name != "looprail" {
			t.Errorf("%s: server %+v", names, sess.InitializeResult().ServerInfo)
		}
		res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_looprails", Arguments: map[string]any{}})
		if err != nil {
			t.Fatalf("%s: %v", names, err)
		}
		text := resultText(res, 0)
		for _, name := range s.names {
			e := entries[name]
			if e.not != "" && strings.Contains(text, e.not+" (") {
				t.Errorf("%s: list_looprails shows %s:\n%s", name, e.not, text)
			}
			if !strings.Contains(text, e.want+" (") {
				t.Errorf("%s: list_looprails does not show %s:\n%s", name, e.want, text)
			}
		}
		if err := sess.Close(); err != nil {
			t.Errorf("%s: close: %v\nstderr: %s", names, err, stderr)
		}
	}
}

// TestInstallSkipsWhatIsNotFound checks that with no grok or pi on PATH
// and no ~/.grok or ~/.pi/agent, install writes nothing for them and says
// so.
func TestInstallSkipsWhatIsNotFound(t *testing.T) {
	for _, args := range [][]string{nil, {"--global"}} {
		f := newBareInstallFixture(t)
		r := f.install(t, args...)
		if !reflect.DeepEqual(r.Skipped, []string{"Grok", "pi"}) {
			t.Errorf("%v: skipped %v, want Grok and pi", args, r.Skipped)
		}
		for _, file := range r.Files {
			if slices.Contains(file.Harnesses, "pi") || slices.Contains(file.Harnesses, "Grok") || strings.Contains(file.Path, ".pi") || strings.Contains(file.Path, ".grok") {
				t.Errorf("%v: wrote %s for %v", args, file.Path, file.Harnesses)
			}
		}
		var out, errOut lockedBuffer
		if code := runInstall(append([]string{"--project", f.project}, args...), nil, &out, &errOut, selfCommand(t), selfCommand(t)); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut.String())
		}
		for _, note := range []string{"Grok not found, skipped", "pi not found, skipped"} {
			if !strings.Contains(strings.Join(r.Notes, "\n"), note) {
				t.Errorf("%v: no note %q: %v", args, note, r.Notes)
			}
			if !strings.Contains(out.String(), note) {
				t.Errorf("%v: text report does not say %q:\n%s", args, note, out.String())
			}
		}
	}
}

// TestInstallFindsHarnessesByTheirFolders checks that ~/.grok and
// ~/.pi/agent alone count as grok and pi being installed, with nothing on
// PATH.
func TestInstallFindsHarnessesByTheirFolders(t *testing.T) {
	f := newBareInstallFixture(t)
	for _, dir := range []string{".grok", ".pi/agent"} {
		if err := os.MkdirAll(filepath.Join(f.home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r := f.install(t, "--global")
	if len(r.Skipped) != 0 {
		t.Errorf("skipped %v", r.Skipped)
	}
	want := map[string]string{filepath.Join(f.home, ".grok/config.toml"): "created mcp Grok"}
	wantExtension(t, filepath.Join(f.home, ".pi/agent/extensions"), want)
	got := statuses(r)
	for path, st := range want {
		if got[path] != st {
			t.Errorf("%s: %q, want %q", path, got[path], st)
		}
	}
}

// TestInstallProjectInHome checks that a project install run from the home
// directory leaves Codex's config, which is then the global one, to
// install --global, so the entry does not flip between the two scopes.
func TestInstallProjectInHome(t *testing.T) {
	f := newInstallFixture(t)
	f.project = f.home
	codex := filepath.Join(f.home, ".codex/config.toml")
	r := f.install(t)
	if _, ok := statuses(r)[codex]; ok {
		t.Errorf("project scope wrote %s: %v", codex, statuses(r))
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "This project is the home directory, so Codex's "+codex+", Grok's "+filepath.Join(f.home, ".grok/config.toml")+" and Claude Code's "+filepath.Join(f.home, ".claude/settings.json")+" are the global configs") {
		t.Errorf("no note about the shared config: %v", r.Notes)
	}
	if st := statuses(r)[filepath.Join(f.home, ".mcp.json")]; st != "created mcp Claude Code" {
		t.Errorf(".mcp.json: %q", st)
	}
	f.install(t, "--global")
	global := tomlEntry(t, codex)
	if r := f.install(t); statuses(r)[codex] != "" {
		t.Errorf("project scope touched %s again: %s", codex, statuses(r)[codex])
	}
	if got := tomlEntry(t, codex); !reflect.DeepEqual(got, global) || !slices.Contains(got.Args, "--global") {
		t.Errorf("%s: %+v, want the global %+v", codex, got, global)
	}
}

// TestInstallHonoursHarnessHomes checks that CODEX_HOME, GROK_HOME and
// PI_CODING_AGENT_DIR move the global config and extension, as they move
// what Codex, Grok and pi read, and that grok's and pi's moved folders
// count as them found.
func TestInstallHonoursHarnessHomes(t *testing.T) {
	f := newBareInstallFixture(t)
	codexHome, grokHome := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("GROK_HOME", grokHome)
	t.Setenv("PI_CODING_AGENT_DIR", "~/pi-agent")
	piDir := filepath.Join(f.home, "pi-agent")
	if err := os.MkdirAll(piDir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := f.install(t, "--global")
	if len(r.Skipped) != 0 {
		t.Errorf("skipped %v", r.Skipped)
	}
	got := statuses(r)
	for path, want := range map[string]string{
		filepath.Join(codexHome, "config.toml"):             "created mcp Codex",
		filepath.Join(grokHome, "config.toml"):              "created mcp Grok",
		filepath.Join(grokHome, "skills/looprail/SKILL.md"): "created skill Grok",
		filepath.Join(piDir, "mcp.json"):                    "created mcp pi",
	} {
		if got[path] != want {
			t.Errorf("%s: %q, want %q", path, got[path], want)
		}
	}
	want := map[string]string{}
	wantExtension(t, filepath.Join(piDir, "extensions"), want)
	for path, st := range want {
		if got[path] != st {
			t.Errorf("%s: %q, want %q", path, got[path], st)
		}
	}
	for _, rel := range []string{".codex", ".grok", ".pi"} {
		if _, err := os.Stat(filepath.Join(f.home, rel)); err == nil {
			t.Errorf("wrote ~/%s with the harness's folder moved", rel)
		}
	}

	f.project = f.home
	r = f.install(t)
	if st := statuses(r)[filepath.Join(f.home, ".codex/config.toml")]; st != "created mcp Codex" {
		t.Errorf("project in home with CODEX_HOME elsewhere: %q", st)
	}
}

// TestInstallPiKeepsExposureAndRewritesExtension checks that an exposure the
// user set in pi's mcp.json stays, and that an extension file changed by
// hand is brought back, and only that file.
func TestInstallPiKeepsExposureAndRewritesExtension(t *testing.T) {
	f := newInstallFixture(t)
	p := func(rel string) string { return filepath.Join(f.project, rel) }
	writeFile(t, p(".pi/mcp.json"), `{"mcpServers": {"looprail": {"command": "looprail", "args": ["mcp"], "exposure": "codemode"}}}`)
	f.install(t)
	if got := piMCPEntry(t, p(".pi/mcp.json")); got.Exposure != "codemode" {
		t.Errorf("exposure %q, want the user's codemode", got.Exposure)
	}
	index := p(".pi/extensions/looprail/index.ts")
	writeFile(t, index, "// edited\n")
	r := f.install(t)
	for _, file := range r.Files {
		want := install.Unchanged
		if file.Path == index {
			want = install.Updated
		}
		if file.Status != want {
			t.Errorf("%s: %s, want %s", file.Path, file.Status, want)
		}
	}
	embedded, err := fs.ReadFile(pi.Files, "index.ts")
	if err != nil {
		t.Fatal(err)
	}
	if string(readBytes(t, index)) != string(install.Stamped(index, embedded)) {
		t.Error("the edited extension file was not rewritten")
	}
}

type claudeSettings struct {
	StatusLine *struct {
		Type    string `json:"type"`
		Command string `json:"command"`
	} `json:"statusLine"`
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"hooks"`
	} `json:"hooks"`
}

func readSettings(t *testing.T, path string) claudeSettings {
	t.Helper()
	var s claudeSettings
	if err := json.Unmarshal(readBytes(t, path), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestInstallClaudeSettings(t *testing.T) {
	for _, args := range [][]string{nil, {"--global"}} {
		f := newInstallFixture(t)
		path := filepath.Join(f.project, ".claude/settings.json")
		command := install.ShellCommand(selfCommand(t))
		if len(args) > 0 {
			path = filepath.Join(f.home, ".claude/settings.json")
		}
		r := f.install(t, args...)
		if got := statuses(r)[path]; got != "created settings Claude Code" {
			t.Fatalf("%v: %s: %q", args, path, got)
		}
		s := readSettings(t, path)
		if s.StatusLine == nil || s.StatusLine.Type != "command" || s.StatusLine.Command != command+" statusline" {
			t.Errorf("%v: statusLine %+v", args, s.StatusLine)
		}
		groups := s.Hooks["PostToolUse"]
		if len(groups) != 1 || groups[0].Matcher != install.HookMatcher || len(groups[0].Hooks) != 1 ||
			groups[0].Hooks[0].Type != "command" || groups[0].Hooks[0].Command != command+" hook post-tool-use" {
			t.Errorf("%v: PostToolUse %+v", args, groups)
		}
		if strings.Contains(strings.Join(r.Notes, "\n"), "already sets a status line") {
			t.Errorf("%v: a note about a status line nobody set: %v", args, r.Notes)
		}
		if got := statuses(f.install(t, args...))[path]; got != "unchanged settings Claude Code" {
			t.Errorf("%v: second install: %q", args, got)
		}
	}
}

const claudeSettingsJSON = `{
  "model": "opus",
  "statusLine": {"type": "command", "command": "~/.claude/line.sh", "padding": 0},
  "hooks": {
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "guard"}]}],
    "PostToolUse": [{"matcher": "Edit", "hooks": [{"type": "command", "command": "fmt <file>"}]}]
  },
  "permissions": {"allow": ["Bash(go test:*)"]}
}
`

func TestInstallClaudeSettingsKeepsWhatIsThere(t *testing.T) {
	f := newInstallFixture(t)
	path := filepath.Join(f.project, ".claude/settings.json")
	writeFile(t, path, claudeSettingsJSON)
	r := f.install(t)
	if got := statuses(r)[path]; got != "updated settings Claude Code" {
		t.Fatalf("%s: %q", path, got)
	}
	notes := strings.Join(r.Notes, "\n")
	if !strings.Contains(notes, path+" already sets a status line, so it was left as it is") || !strings.Contains(notes, install.ShellCommand(selfCommand(t))+" statusline") {
		t.Errorf("no note about the status line: %v", r.Notes)
	}
	var got, orig map[string]any
	json.Unmarshal(readBytes(t, path), &got)
	json.Unmarshal([]byte(claudeSettingsJSON), &orig)
	for _, key := range []string{"model", "statusLine", "permissions"} {
		if !reflect.DeepEqual(got[key], orig[key]) {
			t.Errorf("%s changed: %v, was %v", key, got[key], orig[key])
		}
	}
	hooks, origHooks := got["hooks"].(map[string]any), orig["hooks"].(map[string]any)
	if !reflect.DeepEqual(hooks["PreToolUse"], origHooks["PreToolUse"]) {
		t.Errorf("PreToolUse changed: %v", hooks["PreToolUse"])
	}
	post := hooks["PostToolUse"].([]any)
	if len(post) != 2 || !reflect.DeepEqual(post[0], origHooks["PostToolUse"].([]any)[0]) {
		t.Errorf("PostToolUse: %v", post)
	}
	if text := string(readBytes(t, path)); !strings.Contains(text, `"fmt <file>"`) || strings.Index(text, `"model"`) > strings.Index(text, `"permissions"`) {
		t.Errorf("changed key order or escaping:\n%s", text)
	}
	r = f.install(t)
	if got := statuses(r)[path]; got != "unchanged settings Claude Code" {
		t.Errorf("second install: %q", got)
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "already sets a status line") {
		t.Errorf("second install dropped the note: %v", r.Notes)
	}
}

func TestInstallClaudeSettingsKeepsTheGlobalStatusLine(t *testing.T) {
	f := newInstallFixture(t)
	global := filepath.Join(f.home, ".claude/settings.json")
	writeFile(t, global, `{"statusLine": {"type": "command", "command": "~/.claude/line.sh"}}`)
	path := filepath.Join(f.project, ".claude/settings.json")
	r := f.install(t)
	if got := statuses(r)[path]; got != "created settings Claude Code" {
		t.Fatalf("%s: %q", path, got)
	}
	s := readSettings(t, path)
	if s.StatusLine != nil {
		t.Errorf("the project hides the global status line: %+v", s.StatusLine)
	}
	if len(s.Hooks["PostToolUse"]) != 1 {
		t.Errorf("PostToolUse %+v", s.Hooks["PostToolUse"])
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), global+" already sets a status line, so it was left as it is") {
		t.Errorf("no note naming the global file: %v", r.Notes)
	}
	if got := statuses(r)[global]; got != "" {
		t.Errorf("a project install wrote the global settings: %q", got)
	}
	if got := statuses(f.install(t))[path]; got != "unchanged settings Claude Code" {
		t.Errorf("second install: %q", got)
	}
}

func TestInstallClaudeSettingsUpdatesItsOwnHook(t *testing.T) {
	f := newInstallFixture(t)
	path := filepath.Join(f.project, ".claude/settings.json")
	writeFile(t, path, `{"statusLine": {"type": "command", "command": "/old/looprail statusline"}, "hooks": {"PostToolUse": [{"matcher": "mcp__looprail__start_looprail", "hooks": [{"type": "command", "command": "/old/looprail hook post-tool-use", "timeout": 5}]}]}}`)
	r := f.install(t)
	if strings.Contains(strings.Join(r.Notes, "\n"), "already sets a status line") {
		t.Errorf("a note about looprail's own status line: %v", r.Notes)
	}
	s := readSettings(t, path)
	if s.StatusLine.Command != "/old/looprail statusline" {
		t.Errorf("statusLine rewritten: %+v", s.StatusLine)
	}
	groups := s.Hooks["PostToolUse"]
	if len(groups) != 1 || groups[0].Matcher != install.HookMatcher || groups[0].Hooks[0].Command != install.ShellCommand(selfCommand(t))+" hook post-tool-use" {
		t.Errorf("PostToolUse %+v", groups)
	}
	if !strings.Contains(string(readBytes(t, path)), `"timeout": 5`) {
		t.Errorf("the hook lost its timeout:\n%s", readBytes(t, path))
	}
}

func TestInstallClaudeSettingsKeepsASharedGroupsMatcher(t *testing.T) {
	f := newInstallFixture(t)
	path := filepath.Join(f.project, ".claude/settings.json")
	writeFile(t, path, `{"hooks": {"PostToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "mine.sh"}, {"type": "command", "command": "/old/looprail hook post-tool-use"}]}]}}`)
	f.install(t)
	groups := readSettings(t, path).Hooks["PostToolUse"]
	if len(groups) != 2 {
		t.Fatalf("PostToolUse %+v", groups)
	}
	if g := groups[0]; g.Matcher != "Bash" || len(g.Hooks) != 1 || g.Hooks[0].Command != "mine.sh" {
		t.Errorf("the user's group changed: %+v", g)
	}
	if g := groups[1]; g.Matcher != install.HookMatcher || len(g.Hooks) != 1 || g.Hooks[0].Command != install.ShellCommand(selfCommand(t))+" hook post-tool-use" {
		t.Errorf("looprail's group: %+v", g)
	}
	before := readBytes(t, path)
	f.install(t)
	if after := readBytes(t, path); string(after) != string(before) {
		t.Errorf("a second install changed the file:\n%s", after)
	}
}

// TestInstallOldDirFlag checks that --dir, the old name of --project, still
// names the project of install and mcp, with a warning, and that help --json
// marks it deprecated on both.
func TestInstallOldDirFlag(t *testing.T) {
	f := newInstallFixture(t)
	var out, errOut lockedBuffer
	if code := runInstall([]string{"--dir", f.project}, nil, &out, &errOut, selfCommand(t), selfCommand(t)); code != 0 || !strings.Contains(errOut.String(), "looprail: warning: --dir is deprecated: use --project\n") {
		t.Fatalf("install --dir: exit %d: %s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(f.project, ".mcp.json")); err != nil {
		t.Errorf("install --dir did not install into the project: %v", err)
	}
	if code, out, errOut := runCLI(t, "mcp", "--dir", t.TempDir()); code != 0 || out != "" || !strings.Contains(errOut, "--dir is deprecated") {
		t.Errorf("mcp --dir: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	doc := helpJSONDoc(t, "--json")
	for _, name := range []string{"install", "mcp"} {
		for _, c := range doc.Commands {
			if c.Name != name {
				continue
			}
			flags := map[string]bool{}
			for _, fl := range c.Flags {
				flags[fl.Name] = fl.Deprecated
			}
			if dep, ok := flags["--dir"]; !ok || !dep {
				t.Errorf("%s: --dir is not marked deprecated: %v", name, flags)
			}
			if dep, ok := flags["--project"]; !ok || dep {
				t.Errorf("%s: no --project, or it is marked deprecated: %v", name, flags)
			}
		}
	}
}
