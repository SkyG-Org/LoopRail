package migrate

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/gittest"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

const hello = `# Says hello.
[metadata]
spec_version = "0.10.0"
name = "hello"
description = "Says hello."

[[step.hello]]
kind = "shell"
description = "Says hello."
run = ["echo hello"]
`

const withOllama = `[metadata]
spec_version = "0.10.0"
name = "local"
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

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
}

func plan(t *testing.T, target, base string) *Result {
	t.Helper()
	r, err := Plan(target, Options{To: "1.0.0", Base: base})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPlanAndWriteVersionOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.toml")
	writeFile(t, path, hello)
	r := plan(t, path, dir)
	if len(r.Files) != 1 {
		t.Fatalf("planned %d files", len(r.Files))
	}
	f := r.Files[0]
	if f.Status != Rewrite || f.From != "0.10.0" || len(f.Changes) != 1 || len(f.ByHand) != 0 || len(f.Loads) != 0 {
		t.Fatalf("plan: %+v", f)
	}
	if c := f.Changes[0]; c.Fix != "spec-version" || c.Line != 3 {
		t.Errorf("change: %+v", c)
	}
	if data, _ := os.ReadFile(path); string(data) != hello {
		t.Fatal("planning wrote the file")
	}
	var removed, added []string
	for line := range strings.SplitSeq(f.Diff, "\n") {
		switch {
		case strings.HasPrefix(line, "---"), strings.HasPrefix(line, "+++"):
		case strings.HasPrefix(line, "-"):
			removed = append(removed, line)
		case strings.HasPrefix(line, "+"):
			added = append(added, line)
		}
	}
	if !slices.Equal(removed, []string{`-spec_version = "0.10.0"`}) || !slices.Equal(added, []string{`+spec_version = "1.0.0"`}) {
		t.Errorf("diff:\n%s", f.Diff)
	}

	if err := Write(r); err != nil {
		t.Fatal(err)
	}
	if !r.Files[0].Written || r.Files[0].Backup != path+".0.10.0.bak" {
		t.Errorf("write: %+v", r.Files[0])
	}
	if bak, _ := os.ReadFile(path + ".0.10.0.bak"); string(bak) != hello {
		t.Errorf("the copy holds %q", bak)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Errorf("mode is %v", info.Mode().Perm())
	}
	if _, err := spec.Load(path); err != nil {
		t.Fatalf("the written file does not load: %v", err)
	}
	again := plan(t, path, dir)
	if f := again.Files[0]; f.Status != Current || f.Diff != "" {
		t.Errorf("planned again: %+v", f)
	}
	if err := Write(again); err != nil {
		t.Fatal(err)
	}
	if again.Files[0].Written {
		t.Error("a file at the target was written")
	}
}

func TestPlanRemovedProviderByHand(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "local.toml")
	writeFile(t, path, withOllama)
	f := plan(t, path, dir).Files[0]
	if len(f.ByHand) != 1 {
		t.Fatalf("by hand: %+v", f.ByHand)
	}
	if h := f.ByHand[0]; h.Fix != "llm-removed-provider" || h.Line != 10 || h.Key != "agents.local.llm[1]" || !strings.Contains(h.Note, "ollama") {
		t.Errorf("by hand: %+v", h)
	}
	if !strings.Contains(f.After, `  { provider = "ollama", model = "qwen3:8b" },`) {
		t.Errorf("the row changed:\n%s", f.After)
	}
	if len(f.Loads) == 0 {
		t.Error("a file with a removed provider loads")
	}
	b, err := json.Marshal(f)
	if err != nil || !strings.Contains(string(b), `"key":"agents.local.llm[1]"`) {
		t.Errorf("JSON: %s %v", b, err)
	}
}

func TestPlanFollowsLooprailSteps(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "sub", "hello.toml"), hello)
	writeFile(t, filepath.Join(dir, "main.toml"), `[metadata]
spec_version = "0.10.0"
name = "main"
description = "Runs hello twice."

[[step.first]]
kind = "looprail"
description = "Runs hello."
looprail = "sub/hello.toml"

[[step.second]]
kind = "looprail"
description = "Runs hello again."
needs = ["first"]
looprail = "sub/hello.toml"
`)
	r := plan(t, filepath.Join(dir, "main.toml"), dir)
	if len(r.Files) != 2 {
		t.Fatalf("planned %d files: %+v", len(r.Files), r.Files)
	}
	child := r.Files[1]
	want := []RunBy{{File: filepath.Join(dir, "main.toml"), Step: "first"}, {File: filepath.Join(dir, "main.toml"), Step: "second"}}
	if child.Path != filepath.Join(dir, "sub", "hello.toml") || child.Status != Rewrite || !slices.Equal(child.RunBy, want) {
		t.Errorf("child: %+v", child)
	}
	folder := plan(t, dir, dir)
	if len(folder.Files) != 2 {
		t.Errorf("the folder planned %d files", len(folder.Files))
	}
}

func TestPlanProjectRootFindsAgentsLooprailsNotTheCorpus(t *testing.T) {
	dir := t.TempDir()
	own := filepath.Join(dir, ".agents", "looprails", "hello.toml")
	writeFile(t, own, hello)
	writeFile(t, filepath.Join(dir, ".git", "hello.toml"), hello)
	writeFile(t, filepath.Join(dir, ".worktrees", "other", ".agents", "looprails", "hello.toml"), hello)
	corpus := filepath.Join(dir, filepath.FromSlash(ownTestdata), "1.0.0", "corpus")
	writeFile(t, filepath.Join(corpus, ".agents", "looprails", "hello.toml"), hello)
	writeFile(t, filepath.Join(corpus, "docs", "hello.toml"), hello)
	r := plan(t, dir, dir)
	var got []string
	for _, f := range r.Files {
		got = append(got, f.Path)
	}
	if !slices.Equal(got, []string{own}) {
		t.Errorf("planned %v, want %v", got, []string{own})
	}
}

func TestWriteLeavesTrackedFilesToGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	gittest.Isolate(t)
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	tracked, untracked := filepath.Join(dir, "tracked.toml"), filepath.Join(dir, "untracked.toml")
	writeFile(t, tracked, hello)
	git("add", "tracked.toml")
	git("commit", "-q", "-m", "hello")
	writeFile(t, tracked, hello+"# edited\n")
	writeFile(t, untracked, hello)

	r := plan(t, dir, dir)
	if err := Write(r); err != nil {
		t.Fatal(err)
	}
	byPath := map[string]File{}
	for _, f := range r.Files {
		byPath[f.Path] = f
	}
	if f := byPath[tracked]; !f.Written || !f.Tracked || !f.Uncommitted || f.Backup != "" {
		t.Errorf("tracked: %+v", f)
	}
	if _, err := os.Stat(tracked + ".0.10.0.bak"); !os.IsNotExist(err) {
		t.Errorf("a tracked file got a copy: %v", err)
	}
	if f := byPath[untracked]; !f.Written || f.Tracked || f.Backup != untracked+".0.10.0.bak" {
		t.Errorf("untracked: %+v", f)
	}
}

func TestWriteKeepsAFileThatChanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.toml")
	writeFile(t, path, hello)
	r := plan(t, path, dir)
	writeFile(t, path, hello+"# edited\n")
	if err := Write(r); err == nil || r.Files[0].Written || r.Files[0].WriteError == "" {
		t.Fatalf("wrote a file that changed since its plan: %v %+v", err, r.Files[0])
	}
	if data, _ := os.ReadFile(path); string(data) != hello+"# edited\n" {
		t.Error("the file changed")
	}
	if _, err := os.Stat(path + ".0.10.0.bak"); !os.IsNotExist(err) {
		t.Error("a file not written got a copy")
	}
}

// TestPath checks that each migrator moves a file between the versions its
// guide names, and that the corpus plans with no error.
func TestPath(t *testing.T) {
	guides, err := lrp.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range Migrators() {
		i := slices.IndexFunc(guides, func(g lrp.Migration) bool { return g.To == m.To })
		if i < 0 || guides[i].From != m.From {
			t.Errorf("migrator to %s from %s has no guide from %s", m.To, m.From, m.From)
		}
	}
	chain, err := Path("0.10.0", "1.0.0")
	if err != nil || len(chain) != 1 || chain[0].To != "1.0.0" {
		t.Errorf("Path(0.10.0, 1.0.0) = %v, %v", chain, err)
	}
	if chain, err := Path("1.0.0", "1.0.0"); err != nil || len(chain) != 0 {
		t.Errorf("Path(1.0.0, 1.0.0) = %v, %v", chain, err)
	}
	// A file moves only by guides: it stops at the last one, and a file no
	// guide reaches stays.
	for _, c := range []struct {
		from string
		want []string
	}{
		{"1.0.0", []string{"1.1.0"}},
		{"0.10.0", []string{"1.0.0", "1.1.0"}},
		{"1.1.0", nil},
	} {
		chain, err := Path(c.from, "1.2.5")
		var got []string
		for _, m := range chain {
			got = append(got, m.To)
		}
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("Path(%s, 1.2.5) = %v, %v; want %v", c.from, got, err, c.want)
		}
	}

	// The repo's looprails name their looprails from the top of the repo,
	// the test fixtures from their own folder.
	corpus := "testdata/1.0.0/corpus"
	planned := 0
	for _, c := range []struct{ target, base string }{
		{".agents/looprails", "."},
		{"docs/examples", "."},
		{"looprail/internal/cli/testdata/code-loop", "looprail/internal/cli/testdata/code-loop"},
		{"looprail/internal/cli/testdata/demo", "looprail/internal/cli/testdata/demo"},
		{"looprail/internal/front/render/testdata/looprails", "looprail/internal/front/render/testdata/looprails"},
	} {
		r := plan(t, filepath.Join(corpus, c.target), filepath.Join(corpus, c.base))
		for _, f := range r.Files {
			if f.Status != Rewrite || f.Error != "" {
				t.Errorf("%s: %s %s", f.Path, f.Status, f.Error)
			}
		}
		planned += len(r.Files)
	}
	if planned != corpusFiles {
		t.Errorf("planned %d corpus files, not corpusFiles, %d: %s", planned, corpusFiles, corpusHint)
	}
}

// Reason says why a file is left as it is, and is never blank for a file
// that could not be planned.
func TestReason(t *testing.T) {
	for _, tc := range []struct {
		f    File
		want string
	}{
		{File{Status: Newer}, "above 1.0.0: no migrator takes a file back"},
		{File{Status: Failed, Error: "no such file"}, "no such file"},
		{File{Status: Failed}, "no reason was recorded"},
		{File{Status: Rewrite}, ""},
	} {
		if got := tc.f.Reason("1.0.0"); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.f.Status, got, tc.want)
		}
	}
}
