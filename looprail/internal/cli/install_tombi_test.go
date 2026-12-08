package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
)

// tombiStatus is the status install reports for the project's tombi.toml,
// "" when it reports none.
func tombiStatus(r install.Report) string {
	for _, f := range r.Files {
		if f.Kind == install.KindTombi {
			return f.Status
		}
	}
	return ""
}

// --tombi=yes writes tombi.toml, and every later install keeps it, asking
// nothing and changing nothing; --tombi=no opts out and leaves the file.
func TestInstallTombi(t *testing.T) {
	f := newBareInstallFixture(t)
	path := filepath.Join(f.project, install.TombiFile)
	if r := f.install(t); tombiStatus(r) != "" {
		t.Errorf("no answer: tombi.toml %s", tombiStatus(r))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("no answer wrote tombi.toml: %v", err)
	}
	if r := f.install(t, "--tombi=yes"); tombiStatus(r) != install.Created {
		t.Errorf("--tombi=yes: tombi.toml %q", tombiStatus(r))
	}
	want := "toml-version = \"v1.1.0\"\n\n[format.rules]\nline-width = 80\n\n[[schemas]]\npath = \"" + install.SchemaURL + "\"\ninclude = [\n  \".agents/looprails/**/*.toml\",\n]\n"
	if got := string(readBytes(t, path)); got != want {
		t.Errorf("tombi.toml:\n%s\nwant\n%s", got, want)
	}
	if r := f.install(t); tombiStatus(r) != install.Unchanged {
		t.Errorf("again: tombi.toml %q", tombiStatus(r))
	}
	os.Remove(path)
	if r := f.install(t); tombiStatus(r) != install.Created {
		t.Errorf("opted in, removed: tombi.toml %q", tombiStatus(r))
	}
	if r := f.install(t, "--tombi=no"); tombiStatus(r) != "" {
		t.Errorf("--tombi=no: tombi.toml %q", tombiStatus(r))
	}
	os.Remove(path)
	if r := f.install(t); tombiStatus(r) != "" {
		t.Errorf("opted out: tombi.toml %q", tombiStatus(r))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("opted out, install wrote tombi.toml: %v", err)
	}
}

// Install merges into a tombi.toml there is, keeping the rest of it, and
// adds nothing twice.
func TestInstallTombiMerges(t *testing.T) {
	f := newBareInstallFixture(t)
	path := filepath.Join(f.project, install.TombiFile)
	old := "# ours\n[files]\nexclude = [\"x\"]  # keep\n"
	writeFile(t, path, old)
	if r := f.install(t, "--tombi=yes"); tombiStatus(r) != install.Updated {
		t.Errorf("tombi.toml %q", tombiStatus(r))
	}
	merged := string(readBytes(t, path))
	if !strings.HasPrefix(merged, old+"\n[[schemas]]\npath = \""+install.SchemaURL+"\"\n") {
		t.Errorf("tombi.toml:\n%s", merged)
	}
	if r := f.install(t, "--tombi=yes"); tombiStatus(r) != install.Unchanged || string(readBytes(t, path)) != merged {
		t.Errorf("again: tombi.toml %q:\n%s", tombiStatus(r), readBytes(t, path))
	}
}

// At a terminal install asks, and only yes writes tombi.toml. With no
// terminal or with --json it asks nothing. A tombi.toml that already holds
// the entry is still asked about, and a no leaves it the person's. A project
// that opted in is not asked again.
func TestInstallTombiAsks(t *testing.T) {
	f := newBareInstallFixture(t)
	path := filepath.Join(f.project, install.TombiFile)
	terminal := true
	real := promptTerminals
	promptTerminals = func(io.Reader, io.Writer) bool { return terminal }
	t.Cleanup(func() { promptTerminals = real })
	run := func(answer string, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := runInstall(append([]string{"--project", f.project}, args...), strings.NewReader(answer), &out, &errOut, selfCommand(t), selfCommand(t)); code != 0 {
			t.Fatalf("exit %d: %s %s", code, out.String(), errOut.String())
		}
		return out.String()
	}
	for _, c := range []struct {
		name, answer string
		terminal     bool
		args         []string
	}{
		{"no terminal", "y\n", false, nil},
		{"--json", "y\n", true, []string{"--json"}},
		{"answered no", "n\n", true, nil},
		{"no answer", "", true, nil},
	} {
		terminal = c.terminal
		out := run(c.answer, c.args...)
		if asked := strings.Contains(out, tombiQuestion); asked != (c.terminal && c.args == nil) {
			t.Errorf("%s: asked %v:\n%s", c.name, asked, out)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s: wrote tombi.toml: %v", c.name, err)
		}
	}
	terminal = true
	held, err := install.TombiTOML(nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(held))
	if out := run("n\n"); !strings.Contains(out, tombiQuestion) || regexp.MustCompile(`tombi\.toml +(created|updated|unchanged)`).MatchString(out) {
		t.Errorf("hand-written entry, answered no:\n%s", out)
	}
	if install.TombiOptedIn(install.Options{Dir: f.project, Home: f.home}) {
		t.Error("hand-written entry, answered no: opted in")
	}
	os.Remove(path)
	if out := run("yes\n"); !strings.Contains(out, tombiQuestion) || !regexp.MustCompile(`tombi\.toml +created`).MatchString(out) {
		t.Errorf("answered yes:\n%s", out)
	}
	if out := run("n\n"); strings.Contains(out, tombiQuestion) || !regexp.MustCompile(`tombi\.toml +unchanged`).MatchString(out) {
		t.Errorf("opted in:\n%s", out)
	}
}

// --check lists a missing tombi.toml only for a project that opted in.
func TestInstallCheckTombi(t *testing.T) {
	f := newBareInstallFixture(t)
	path := filepath.Join(f.project, install.TombiFile)
	check := func() install.Report {
		t.Helper()
		var out, errOut bytes.Buffer
		runInstall([]string{"--check", "--json", "--project", f.project}, nil, &out, &errOut, selfCommand(t), selfCommand(t))
		var r install.Report
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatalf("%v: %s %s", err, out.String(), errOut.String())
		}
		return r
	}
	f.install(t)
	if r := check(); tombiStatus(r) != "" || *r.Outdated {
		t.Errorf("not opted in: tombi.toml %q, outdated %v", tombiStatus(r), *r.Outdated)
	}
	f.install(t, "--tombi=yes")
	if r := check(); tombiStatus(r) != "" || *r.Outdated {
		t.Errorf("opted in: tombi.toml %q, outdated %v", tombiStatus(r), *r.Outdated)
	}
	writeFile(t, path, "[files]\n")
	if r := check(); tombiStatus(r) != install.Missing || !*r.Outdated {
		t.Errorf("entry removed: tombi.toml %q, outdated %v", tombiStatus(r), *r.Outdated)
	}
	if _, err := os.Stat(path); err != nil || string(readBytes(t, path)) != "[files]\n" {
		t.Errorf("--check wrote tombi.toml: %v", err)
	}
}

// A global install neither asks about tombi.toml nor writes it, and
// --tombi is refused with --global, --check and --auto-update.
func TestInstallTombiGlobal(t *testing.T) {
	f := newBareInstallFixture(t)
	real := promptTerminals
	promptTerminals = func(io.Reader, io.Writer) bool { return true }
	t.Cleanup(func() { promptTerminals = real })
	var out, errOut bytes.Buffer
	if code := runInstall([]string{"--global", "--project", f.project}, strings.NewReader("y\n"), &out, &errOut, selfCommand(t), selfCommand(t)); code != 0 || strings.Contains(out.String(), tombiQuestion) {
		t.Errorf("--global: exit %d, asked:\n%s", code, out.String())
	}
	for _, dir := range []string{f.home, f.project} {
		if _, err := os.Stat(filepath.Join(dir, install.TombiFile)); !os.IsNotExist(err) {
			t.Errorf("--global wrote %s: %v", filepath.Join(dir, install.TombiFile), err)
		}
	}
	for _, args := range [][]string{{"--tombi=yes", "--global"}, {"--tombi=yes", "--check"}, {"--tombi=no", "--auto-update", "on"}, {"--tombi=maybe"}} {
		if code := runInstall(append(args, "--project", f.project), nil, &out, &errOut, selfCommand(t), selfCommand(t)); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}
