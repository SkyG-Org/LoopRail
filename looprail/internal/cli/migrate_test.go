package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// oldHello is a looprail of spec 0.10.0 whose update is automatic.
const oldHello = `# Says hello.
[metadata]
spec_version = "0.10.0" # the old spec
name = "hello"
description = "Says hello."

# The one step.
[[step.hello]]
kind = "shell"
description = "Says hello."
run = ["echo hello"]
`

// oldOllama is a looprail of spec 0.10.0 with a row of a removed provider,
// which is left by hand.
const oldOllama = `[metadata]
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
brief = "Say hi."
`

// oldRunner is a looprail of spec 0.10.0 whose step code runs the file
// at path.
func oldRunner(path string) string {
	return fmt.Sprintf(`[metadata]
spec_version = "0.10.0"
name = "main"
description = "Runs another."

[[step.code]]
kind = "looprail"
description = "Runs another."
looprail = %q
`, path)
}

func init() {
	outputCases["migrate"] = []outputCase{
		{"a folder of 0.10.0 files", func(t *testing.T) []string {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "hello.toml"), oldHello)
			writeFile(t, filepath.Join(dir, "local.toml"), oldOllama)
			return []string{"migrate", "--json", dir}
		}, []string{"files"}},
		{"written", func(t *testing.T) []string {
			path := filepath.Join(t.TempDir(), "hello.toml")
			writeFile(t, path, oldHello)
			return []string{"migrate", "--write", "--json", path}
		}, []string{"files"}},
	}
}

func TestMigrateShowsAndChangesNothing(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "local.toml")
	main := filepath.Join(dir, "main.toml")
	writeFile(t, child, oldOllama)
	writeFile(t, main, oldRunner(child))

	code, out, errOut := runCLI(t, "migrate", main)
	if code != 1 {
		t.Fatalf("exit %d, stderr %q\n%s", code, errOut, out)
	}
	for _, want := range []string{
		"Can be updated to " + lastGuide + ", with --write:\n",
		"1 automatic, 1 by hand   (run by step code)",
		"+spec_version = \"" + lastGuide + "\"",
		"\nLeft by hand:\n",
		child + ":10  agents.local.llm[1]",
		"guide step llm-removed-provider: for each llm row of a removed provider",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if readText(t, main) != oldRunner(child) || readText(t, child) != oldOllama {
		t.Error("migrate with no flag changed a file")
	}

	hello := filepath.Join(dir, "hello.toml")
	writeFile(t, hello, oldHello)
	if code, out, _ := runCLI(t, "migrate", hello); code != 0 || !strings.Contains(out, "1 automatic, 0 by hand") {
		t.Errorf("an automatic file: exit %d\n%s", code, out)
	}
	if readText(t, hello) != oldHello {
		t.Error("migrate with no flag changed hello.toml")
	}
}

func TestMigrateWriteFolder(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.toml"), filepath.Join(dir, "sub", "b.toml")
	old := map[string]string{a: oldHello, b: strings.Replace(oldHello, `name = "hello"`, `name = "b"`, 1)}
	for path, text := range old {
		writeFile(t, path, text)
	}

	code, out, errOut := runCLI(t, "migrate", "--write", dir)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q\n%s", code, errOut, out)
	}
	for _, path := range []string{a, b} {
		text := readText(t, path)
		if !strings.Contains(text, "spec_version = \""+lastGuide+"\" # the old spec") || !strings.Contains(text, "# The one step.") {
			t.Errorf("%s lost its comments or was not updated:\n%s", path, text)
		}
		if readText(t, path+".0.10.0.bak") != old[path] || !strings.Contains(out, "with a copy in "+path+".0.10.0.bak") {
			t.Errorf("%s: no copy, or none named in\n%s", path, out)
		}
		if code, vout, _ := runCLI(t, "validate", path); code != 0 {
			t.Errorf("validate %s: exit %d\n%s", path, code, vout)
		}
	}
	code, out, _ = runCLI(t, "migrate", "--write", dir)
	if code != 0 || strings.Count(out, "nothing to do") != 2 || strings.Contains(out, "Updated") {
		t.Errorf("second run: exit %d\n%s", code, out)
	}
}

func TestMigrateJSONSaysWhatWasWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	code, out, _ := runCLI(t, "migrate", "--write", "--json", path)
	var r struct {
		To    string `json:"to"`
		Files []struct {
			Status  string `json:"status"`
			To      string `json:"to"`
			Written bool   `json:"written"`
			Backup  string `json:"backup"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if code != 0 || r.To != spec.Version || len(r.Files) != 1 || r.Files[0].To != lastGuide || !r.Files[0].Written || r.Files[0].Backup != path+".0.10.0.bak" {
		t.Errorf("exit %d, %+v", code, r)
	}
}

func TestMigrateWrongInvocation(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"migrate"},
		{"migrate", "a.toml", "b.toml"},
		{"migrate", filepath.Join(dir, "missing.toml")},
		{"migrate", "--to", "1", dir},
		{"migrate", dir},
	} {
		if code, _, errOut := runCLI(t, args...); code != 2 || errOut == "" {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}
