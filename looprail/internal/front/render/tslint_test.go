package render

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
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
	markup := markupScript(t)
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
		{"a literal private use character", "ts/common/case.ts", "const mark = '\uE000';\nconsole.log(mark);\n", "a literal U+E000"},
		{"a private use character as an escape", "ts/common/case.ts", "const mark = '\\uE001';\nconsole.log(mark);\n", ""},
		{"a suppression of another rule", "ts/common/case.ts", "// biome-ignore lint/correctness/noUnusedVariables: kept\nconst unused = 1;\n", "suppresses a rule in the source"},
		{"innerHTML fed with a variable", "ts/common/case.ts", "function f(el: HTMLElement, s: string): void {\n  el.innerHTML = s;\n}\nf(document.body, location.hash);\n", "HTML sink"},
		{"outerHTML added to", "ts/common/case.ts", "document.body.outerHTML += location.hash;\n", "HTML sink"},
		{"insertAdjacentHTML fed with a template", "ts/common/case.ts", "document.body.insertAdjacentHTML('beforeend', `<b>${location.hash}</b>`);\n", "HTML sink"},
		{"static markup in the sinks", "ts/common/case.ts", "document.body.innerHTML = '<p>x</p>';\ndocument.body.insertAdjacentHTML('beforeend', `<br>`);\n", ""},
		{"innerHTML by its quoted name", "ts/common/case.ts", "function f(el: HTMLElement, s: string): void {\n  el['innerHTML'] = s;\n}\nf(document.body, location.hash);\n", "HTML sink"},
		{"outerHTML by its name in a template, added to", "ts/common/case.ts", "document.body[`outerHTML`] += location.hash;\n", "HTML sink"},
		{"insertAdjacentHTML by its quoted name", "ts/common/case.ts", "document.body['insertAdjacentHTML']('beforeend', location.hash);\n", "HTML sink"},
		{"insertAdjacentHTML after optional chaining", "ts/common/case.ts", "document.querySelector('p')?.insertAdjacentHTML('beforeend', location.hash);\n", "HTML sink"},
		{"static markup by a quoted name", "ts/common/case.ts", "document.body['innerHTML'] = '<p>x</p>';\n", ""},
		{"another key by its quoted name", "ts/common/case.ts", "document.body['textContent'] = location.hash;\n", ""},
		{"document.write", "ts/common/case.ts", "document.write('<p>x</p>');\n", "document.write"},
		{"document.writeln of the window", "ts/common/case.ts", "window.document.writeln(location.hash);\n", "document.write"},
		{"document.write by its quoted name", "ts/common/case.ts", "document['write'](location.hash);\n", "document.write"},
		{"the markup helper at its path", "ts/common/markup.ts", markup, ""},
		{"the markup helper anywhere else", "ts/expert/page/markup.ts", markup, "HTML sink"},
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
	// privateUse is a character of the Unicode private use area, which no
	// font draws and an editor may strip, as markdown.ts's ref marks.
	privateUse = regexp.MustCompile(`[\x{E000}-\x{F8FF}]`)
)

// sourceRules holds files, relative to dir, to the rules biome has no rule
// for: no // @ts-nocheck; no suppression but of an any, with its reason,
// since every other exception goes in biome.json; and a reference names a
// file by path, as tsconfig sets the types and the libs; and no character
// of the private use area, which shows as nothing and an editor may strip,
// so a source spells it as an escape, .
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
		for _, c := range privateUse.FindAllString(string(src), -1) {
			r := []rune(c)[0]
			problems = append(problems, fmt.Sprintf("%s: a literal U+%04X, which shows as nothing and an editor may strip; write it as the escape \\u%04X", name, r, r))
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

// markupScript is ts/common/markup.ts, the one script the HTML sink lint
// leaves out.
func markupScript(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../ts/common/markup.ts")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// markupCalls are the scripts that hand a string they built to the page
// through looprail.markup, ts/common/markup.ts, by their path under front/,
// with how many calls each makes. Each is a row of lint/README.md, which
// says why its HTML is safe: a new call fails until someone has read it
// and changed both.
var markupCalls = map[string]int{
	"ts/common/json.ts":                      2,
	"ts/common/live-header.ts":               1,
	"ts/common/markdown.ts":                  1,
	"ts/expert/line/live-io.ts":              3,
	"ts/expert/line/live-rows.ts":            2,
	"ts/expert/line/live-runs.ts":            1,
	"ts/expert/notes/live-notes.ts":          1,
	"ts/expert/page/chooser.ts":              1,
	"ts/expert/page/line.ts":                 6,
	"ts/expert/state/live-design.ts":         3,
	"ts/expert/trail/live-trail-episodes.ts": 1,
	"ts/expert/trail/live-trail-flat.ts":     2,
	"ts/expert/trail/live-trail.ts":          3,
	"ts/simple/page.ts":                      2,
}

var (
	markupCall = regexp.MustCompile(`\blooprail\.markup\.(put|add)\(`)
	markupUse  = regexp.MustCompile(`\blooprail\.markup\b`)
	readmeRow  = regexp.MustCompile("(?m)^\\| `(ts/[^`]+)` \\| (\\d+) \\|")
)

// Every script that calls looprail.markup is a row of markupCalls and of
// lint/README.md, with the number of its calls, and calls it by name, so
// that the count sees each call.
func TestEveryMarkupCallIsARowOfTheLintReadme(t *testing.T) {
	got := map[string]int{}
	err := filepath.WalkDir("../ts", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".ts") {
			return err
		}
		name := filepath.ToSlash(strings.TrimPrefix(p, "../"))
		if name == "ts/common/markup.ts" {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if uses, calls := len(markupUse.FindAllIndex(src, -1)), len(markupCall.FindAllIndex(src, -1)); uses != calls {
			t.Errorf("%s names looprail.markup %d times but calls put or add %d: call them by name, so each call is counted", name, uses, calls)
		}
		if n := len(markupCall.FindAllIndex(src, -1)); n > 0 {
			got[name] = n
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, n := range got {
		if markupCalls[name] != n {
			t.Errorf("%s calls looprail.markup %d times, and markupCalls says %d: read each call, and say in lint/README.md why its HTML is safe", name, n, markupCalls[name])
		}
	}
	for name := range markupCalls {
		if _, ok := got[name]; !ok {
			t.Errorf("markupCalls names %s, which calls looprail.markup no more", name)
		}
	}
	readme, err := os.ReadFile("../lint/README.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]int{}
	for _, m := range readmeRow.FindAllStringSubmatch(string(readme), -1) {
		n, err := strconv.Atoi(m[2])
		if err != nil {
			t.Fatal(err)
		}
		rows[m[1]] = n
	}
	if !maps.Equal(rows, markupCalls) {
		t.Errorf("lint/README.md's rows are %v, and markupCalls %v", rows, markupCalls)
	}
}
