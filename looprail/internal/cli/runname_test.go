package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func resolve(t *testing.T, path, answer string, std bool) (string, string, error) {
	t.Helper()
	opts := runOptions{path: path, std: std}
	var out bytes.Buffer
	err := resolveName(&opts, strings.NewReader(answer), &out)
	return opts.path, out.String(), err
}

func TestRunResolvesABareName(t *testing.T) {
	f := newListFixture(t)
	t.Chdir(f.project)
	f.add(t, f.project, "checks.toml", goodLooprail)
	global := f.add(t, f.home, "other.json", `{"metadata":{"spec_version":"0.1.0","name":"other"},"step":{"a":{"kind":"shell","description":"Runs a.","run":["true"]}}}`)

	for _, name := range []string{"checks", "good"} {
		if got, _, err := resolve(t, name, "", false); err != nil || filepath.Base(got) != "checks.toml" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if got, _, err := resolve(t, "other", "", false); err != nil || got != global {
		t.Errorf("a home looprail: %q, %v", got, err)
	}
	if _, _, err := resolve(t, "missing", "", false); err == nil || !strings.Contains(err.Error(), `no looprail named "missing"`) {
		t.Errorf("missing: %v", err)
	}
	for _, path := range []string{"checks.toml", "x/checks", "-", ""} {
		if got, _, err := resolve(t, path, "", true); err != nil || got != path {
			t.Errorf("%q is not a name: %q, %v", path, got, err)
		}
	}
	writeFile(t, filepath.Join(f.project, "checks"), "a file in the working directory")
	if got, _, err := resolve(t, "checks", "", false); err != nil || got != "checks" {
		t.Errorf("an existing file wins: %q, %v", got, err)
	}
}

func TestRunAsksWhichOfSeveralNames(t *testing.T) {
	f := newListFixture(t)
	t.Chdir(f.project)
	f.add(t, f.project, "checks.toml", goodLooprail)
	global := f.add(t, f.home, "checks.toml", goodLooprail)
	local := filepath.Join(".agents", "looprails", "checks.toml")

	got, out, err := resolve(t, "checks", "2\n", false)
	if err != nil || got != global || !strings.Contains(out, local) || !strings.Contains(out, "(project)") || !strings.Contains(out, "(global)") {
		t.Errorf("%q, %v\n%s", got, err, out)
	}
	if got, _, err := resolve(t, "checks", "1\n", false); err != nil || got != local {
		t.Errorf("first: %q, %v", got, err)
	}
	for _, answer := range []string{"3\n", "x\n", ""} {
		if _, _, err := resolve(t, "checks", answer, false); err == nil {
			t.Errorf("answer %q is no pick", answer)
		}
	}
}

func TestRunStdFailsOnSeveralNamesAtOnce(t *testing.T) {
	f := newListFixture(t)
	t.Chdir(f.project)
	f.add(t, f.project, "checks.toml", goodLooprail)
	f.add(t, f.home, "checks.toml", goodLooprail)

	code, out, errOut := runCLI(t, "run", "--std", "checks")
	if code != 2 || out != "" || !strings.Contains(errOut, "pass the file's path") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
