package render

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestPageScriptsLint lints every TypeScript file under front/ with biome
// and front/biome.json, then holds the same files to the rules biome cannot
// express (sourceRules).
func TestPageScriptsLint(t *testing.T) {
	biome := lookBiome(t)
	out, files, err := lintScripts(biome, "..")
	if err != nil {
		t.Fatalf("biome on the pages' TypeScript: %v\n%s", err, out)
	}
	if len(files) == 0 {
		t.Fatalf("biome linted no TypeScript file:\n%s", out)
	}
	for _, problem := range sourceRules(t, "..", files) {
		t.Error(problem)
	}
}

// The lint fails a file that breaks each rule it claims, and passes the
// exceptions the config states, wherever under front/ the file lies.
func TestPageScriptsLintCatchesEachRule(t *testing.T) {
	biome := lookBiome(t)
	page := simplePageScript(t)
	unusedVariable := "const unused = 1;\n"
	cases := []struct {
		name, path, src, want string
	}{
		{"an any with no comment", "ts/common/case.ts", "function f(x: any): void {\n  console.log(x);\n}\nf(1);\n", "lint/suspicious/noExplicitAny"},
		{"an any whose comment gives no reason", "ts/common/case.ts", "// biome-ignore lint/suspicious/noExplicitAny:\nfunction f(x: any): void {\n  console.log(x);\n}\nf(1);\n", "suppressions/parse"},
		{"an any whose comment says why", "ts/common/case.ts", "// biome-ignore lint/suspicious/noExplicitAny: the test needs one\nfunction f(x: any): void {\n  console.log(x);\n}\nf(1);\n", ""},
		{"an unused variable under ts/", "ts/expert/page/case.ts", unusedVariable, "lint/correctness/noUnusedVariables"},
		{"an unused variable under web2/ts/", "web2/ts/case.ts", unusedVariable, "lint/correctness/noUnusedVariables"},
		{"an unused variable in render/testdata/", "render/testdata/case.ts", unusedVariable, ""},
		{"an unused parameter", "ts/common/case.ts", "function f(a: number, b: number): number {\n  return a;\n}\nf(1, 2);\n", "lint/correctness/noUnusedFunctionParameters"},
		{"a floating promise", "ts/simple/case.ts", "async function p(): Promise<number> {\n  return 1;\n}\nfunction f(): void {\n  p();\n}\nf();\n", "lint/nursery/noFloatingPromises"},
		{"a voided promise", "ts/simple/case.ts", "async function p(): Promise<number> {\n  return 1;\n}\nfunction f(): void {\n  void p();\n}\nf();\n", ""},
		{"a @ts-ignore", "ts/common/case.ts", "// @ts-ignore\nconst n: number = 1;\nconsole.log(n);\n", "lint/suspicious/noTsIgnore"},
		{"a @ts-nocheck", "ts/common/case.ts", "// @ts-nocheck\nconsole.log(1);\n", "@ts-nocheck"},
		{"a namespace written with module", "ts/common/case.ts", "module looprail {\n  export const x = 1;\n}\nconsole.log(looprail.x);\n", "lint/suspicious/useNamespaceKeyword"},
		{"a reference by types", "ts/common/case.ts", "/// <reference types=\"node\" />\nconsole.log(1);\n", "a reference names a file"},
		{"a reference by path", "ts/common/case.ts", "/// <reference path=\"format.ts\" />\nconsole.log(1);\n", ""},
		{"a suppression of another rule", "ts/common/case.ts", "// biome-ignore lint/correctness/noUnusedVariables: kept\nconst unused = 1;\n", "suppresses a rule in the source"},
		{"innerHTML fed with a variable", "ts/common/case.ts", "function f(el: HTMLElement, s: string): void {\n  el.innerHTML = s;\n}\nf(document.body, location.hash);\n", "HTML sink"},
		{"outerHTML added to", "ts/common/case.ts", "document.body.outerHTML += location.hash;\n", "HTML sink"},
		{"insertAdjacentHTML fed with a template", "ts/common/case.ts", "document.body.insertAdjacentHTML('beforeend', `<b>${location.hash}</b>`);\n", "HTML sink"},
		{"static markup in the sinks", "ts/common/case.ts", "document.body.innerHTML = '<p>x</p>';\ndocument.body.insertAdjacentHTML('beforeend', `<br>`);\n", ""},
		{"the simple page at its old path", "web2/ts/page.ts", page, ""},
		{"the simple page at its new path", "ts/simple/page.ts", page, ""},
		{"the simple page anywhere else", "ts/expert/page/page.ts", page, "HTML sink"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := lintScratch(t)
			file := filepath.Join(dir, filepath.FromSlash(c.path))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(c.src), 0o600); err != nil {
				t.Fatal(err)
			}
			out, files, err := lintScripts(biome, dir)
			problems := sourceRules(t, dir, files)
			report := out + strings.Join(problems, "\n")
			if c.want == "" {
				if err != nil || len(problems) > 0 {
					t.Fatalf("the lint failed %s: %v\n%s", c.path, err, report)
				}
				return
			}
			if err == nil && len(problems) == 0 {
				t.Fatalf("the lint passed %s, want %s:\n%s", c.path, c.want, report)
			}
			if !strings.Contains(report, c.want) {
				t.Errorf("the lint failed %s for another reason than %s:\n%s", c.path, c.want, report)
			}
		})
	}
}

func lookBiome(t *testing.T) string {
	t.Helper()
	biome, err := exec.LookPath("biome")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("biome not found; nix develop provides it")
		}
		t.Skip("biome not found; run the test in nix develop")
	}
	return biome
}

// lintScripts runs biome in dir, which holds a biome.json, and returns its
// report and the TypeScript files it linted, relative to dir.
func lintScripts(biome, dir string) (string, []string, error) {
	cmd := exec.Command(biome, "lint", "--colors=off", "--verbose", "--max-diagnostics=none",
		"--error-on-warnings", "--no-errors-on-unmatched", ".")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), lintedFiles(string(out)), err
}

// lintedFiles reads the list --verbose prints under "Files processed:".
func lintedFiles(out string) []string {
	var files []string
	listing := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasSuffix(line, "Files processed:"):
			listing = true
		case line == "":
		case listing && strings.HasPrefix(line, "- "):
			if name := strings.TrimPrefix(line, "- "); strings.HasSuffix(name, ".ts") {
				files = append(files, name)
			}
		case listing:
			listing = false
		}
	}
	return files
}

var (
	tsNocheck   = regexp.MustCompile(`(?m)^\s*//\s*@ts-nocheck\b`)
	suppression = regexp.MustCompile(`biome-ignore(\S*)\s+(\S+)`)
	tripleSlash = regexp.MustCompile(`(?m)^\s*///\s*<.*$`)
	pathRef     = regexp.MustCompile(`^\s*///\s*<reference path="[^"]+"\s*/>\s*$`)
)

// sourceRules holds files, relative to dir, to the rules biome has no rule
// for: no // @ts-nocheck; no suppression but of an any, with its reason,
// since every other exception goes in biome.json; and a reference names a
// file by path, as tsconfig sets the types and the libs.
func sourceRules(t *testing.T, dir string, files []string) []string {
	t.Helper()
	var problems []string
	for _, name := range files {
		src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if tsNocheck.Match(src) {
			problems = append(problems, name+": // @ts-nocheck turns the type check off")
		}
		for _, m := range suppression.FindAllStringSubmatch(string(src), -1) {
			if m[1] != "" || m[2] != "lint/suspicious/noExplicitAny:" {
				problems = append(problems, fmt.Sprintf("%s: %q suppresses a rule in the source; only an any may be, with the reason why, and every other exception goes in biome.json", name, m[0]))
			}
		}
		for _, line := range tripleSlash.FindAllString(string(src), -1) {
			if !pathRef.MatchString(line) {
				problems = append(problems, fmt.Sprintf("%s: %q; a reference names a file with path=, and tsconfig sets the types and the libs", name, strings.TrimSpace(line)))
			}
		}
	}
	return problems
}

// lintScratch is an empty front/ with its lint config, for one case. It lies
// under the repo's git-ignored .tmp/, not the temp dir: biome skips type
// inference under a folder named .cache, where a looprail run's TMPDIR is,
// and so would pass a floating promise there.
func lintScratch(t *testing.T) string {
	t.Helper()
	root := filepath.Join("..", "..", "..", "..", ".tmp")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(root, "tslint-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	raw, err := os.ReadFile("../biome.json")
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	// The repo's .gitignore leaves out .tmp/, so the scratch copy reads none.
	config["vcs"] = map[string]any{"enabled": false}
	raw, err = json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "biome.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	plugins, err := filepath.Glob("../lint/*.grit")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "lint"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, plugin := range plugins {
		b, err := os.ReadFile(plugin)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "lint", filepath.Base(plugin)), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// simplePageScript is the simple page's script, at its path before or after
// the move to ts/simple/.
func simplePageScript(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"../ts/simple/page.ts", "../web2/ts/page.ts"} {
		if b, err := os.ReadFile(p); err == nil {
			return string(b)
		}
	}
	t.Fatal("the simple page's page.ts is at neither ts/simple/ nor web2/ts/")
	return ""
}
