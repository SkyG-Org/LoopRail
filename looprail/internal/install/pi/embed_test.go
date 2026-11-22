package pi

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func files(t *testing.T, fsys fs.FS) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(p, ".go") {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		out[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestFilesMatchFolder checks that the embedded package is every file in
// this folder, so a file added here is not left out of the binary.
func TestFilesMatchFolder(t *testing.T) {
	got, want := files(t, Files), files(t, os.DirFS("."))
	if !reflect.DeepEqual(got, want) {
		var g, w []string
		for k := range got {
			g = append(g, k)
		}
		for k := range want {
			w = append(w, k)
		}
		t.Errorf("embedded %v, folder %v", g, w)
	}
	var manifest struct {
		Pi struct {
			Extensions []string `json:"extensions"`
		} `json:"pi"`
	}
	if err := json.Unmarshal([]byte(got["package.json"]), &manifest); err != nil {
		t.Fatal(err)
	}
	for _, e := range manifest.Pi.Extensions {
		if _, ok := got[filepath.Clean(e)]; !ok {
			t.Errorf("package.json names %s, which is not embedded", e)
		}
	}
	if _, ok := got["index.ts"]; !ok {
		t.Error("no index.ts")
	}
}

// TestToolPatternMatchesTheServersTools reads the pattern out of the extension:
// a tool it misses gets neither its result handled nor its call rendered.
func TestToolPatternMatchesTheServersTools(t *testing.T) {
	source, err := os.ReadFile("index.ts")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`(?m)^const TOOL = /(.+)/;$`).FindSubmatch(source)
	if found == nil {
		t.Fatal("index.ts has no TOOL pattern")
	}
	tool := regexp.MustCompile(string(found[1]))
	for name, want := range map[string]string{
		"mcp__looprail__start_looprail": "start_looprail",
		"looprail_checks":               "checks",
		"mcp__other__start_looprail":    "",
		"read":                          "",
	} {
		got := ""
		if m := tool.FindStringSubmatch(name); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

// piPackage is the installed pi package, found from pi on PATH: its
// declarations are what the extension is checked against.
func piPackage(t *testing.T) (tsc, pkg string) {
	t.Helper()
	missing := func(what string) {
		if os.Getenv("CI") != "" {
			t.Fatalf("%s not found; nix develop provides it", what)
		}
		t.Skipf("%s not found; run the test in nix develop", what)
	}
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		missing("tsc")
	}
	bin, err := exec.LookPath("pi")
	if err != nil {
		missing("pi")
	}
	real, err := filepath.EvalSymlinks(bin)
	if err != nil {
		t.Fatal(err)
	}
	pkg = filepath.Join(filepath.Dir(filepath.Dir(real)), "lib", "node_modules", "pi-monorepo")
	if _, err := os.Stat(filepath.Join(pkg, "dist", "index.d.ts")); err != nil {
		t.Fatalf("pi at %s has no declarations: %v", bin, err)
	}
	return tsc, pkg
}

// TestExtensionTypeChecks runs tsc --noEmit on the extension against the
// declarations of the pi on PATH.
func TestExtensionTypeChecks(t *testing.T) {
	tsc, pkg := piPackage(t)
	entry, err := filepath.Abs("index.ts")
	if err != nil {
		t.Fatal(err)
	}
	config := map[string]any{
		"compilerOptions": map[string]any{
			"strict":                     true,
			"noEmit":                     true,
			"noUnusedLocals":             true,
			"target":                     "ES2023",
			"lib":                        []string{"ES2023"},
			"module":                     "ESNext",
			"moduleResolution":           "bundler",
			"allowImportingTsExtensions": true,
			// pi's own declarations are not ours to check.
			"skipLibCheck": true,
			"types":        []string{"node"},
			"typeRoots":    []string{filepath.Join(pkg, "node_modules", "@types")},
			"paths": map[string][]string{
				"@earendil-works/pi-coding-agent": {filepath.Join(pkg, "dist", "index.d.ts")},
				"*":                               {filepath.Join(pkg, "node_modules", "*")},
			},
		},
		"files": []string{entry},
	}
	b, _ := json.Marshal(config)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tsconfig.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(tsc, "-p", filepath.Join(dir, "tsconfig.json")).CombinedOutput()
	if err != nil {
		t.Fatalf("tsc: %v\n%s", err, out)
	}
}

// nodePath is node from PATH, which strips the types of a .ts file itself.
func nodePath(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not found; nix develop provides it")
		}
		t.Skip("node not found; run the test in nix develop")
	}
	return node
}

// logsHarness is the extension's log readers, cut out of index.ts and run
// under node, which strips the types itself: index.ts as a whole needs pi's
// packages. It prints what openQuestion, logTime and logTail give for the
// run folder in argv[2].
func logsHarness(t *testing.T) (node, script string) {
	t.Helper()
	node = nodePath(t)
	source, err := os.ReadFile("index.ts")
	if err != nil {
		t.Fatal(err)
	}
	src := string(source)
	cut := func(from, to string) string {
		i := strings.Index(src, from)
		if i < 0 {
			t.Fatalf("index.ts has no %q", from)
		}
		j := strings.Index(src[i:], to)
		if j < 0 {
			t.Fatalf("index.ts has no %q after %q", to, from)
		}
		return src[i : i+j]
	}
	body := "import * as fs from \"node:fs\";\nimport * as path from \"node:path\";\n" +
		cut("const LOG_TAIL", "\n") + "\n" +
		cut("type Question =", "\n") +
		"\n" + cut("function questionKey", "\n}\n") + "\n}\n" +
		cut("// LOG_READ is", "function readJSON") +
		cut("function mtime", "\n}\n") + "\n}\n" +
		"const dir = process.argv[2];\n" +
		"const begun = performance.now();\nconst tail = logTail(dir, process.argv[3] ?? \"\");\nconst tailMs = performance.now() - begun;\n" +
		"console.log(JSON.stringify({ question: openQuestion(dir) ?? null, time: logTime(dir), tail, tailMs }));\n"
	script = filepath.Join(t.TempDir(), "logs.ts")
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return node, script
}

type logsView struct {
	Question *struct {
		Step string `json:"step"`
		Item *int   `json:"item"`
		Ask  string `json:"ask"`
	} `json:"question"`
	Time   float64  `json:"time"`
	Tail   []string `json:"tail"`
	TailMs float64  `json:"tailMs"`
}

// logTailSize is the extension's LOG_TAIL: how many records logTail gives.
func logTailSize(t *testing.T) int {
	t.Helper()
	source, err := os.ReadFile("index.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^const LOG_TAIL = (\d+);$`).FindSubmatch(source)
	if m == nil {
		t.Fatal("index.ts has no LOG_TAIL")
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

func readLogs(t *testing.T, node, script, dir, step string) logsView {
	t.Helper()
	out, err := exec.Command(node, script, dir, step).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var v logsView
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return v
}

func writeLog(t *testing.T, dir, rel string, lines ...string) string {
	t.Helper()
	p := filepath.Join(dir, "logs", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func rec(seq int, kind, step, item, text string) string {
	b, _ := json.Marshal(text)
	return `{"v":1,"seq":` + strconv.Itoa(seq) + `,"at":"2026-01-01T00:00:00Z","session":1,"source":"looprail","kind":"` + kind +
		`","step":"` + step + `","loop":0,"item":` + item + `,"block":"","text":` + string(b) + `,"data":null}`
}

// TestOpenQuestionReadsTheRunLogs checks a question is open until its
// answer, and that only the run's own logs of the sessions are read.
func TestOpenQuestionReadsTheRunLogs(t *testing.T) {
	node, script := logsHarness(t)
	dir := t.TempDir()
	if v := readLogs(t, node, script, dir, ""); v.Question != nil || v.Time != 0 {
		t.Errorf("no logs: got %+v", v)
	}
	writeLog(t, dir, "0001/looprail/000001.jsonl",
		rec(1, "step", "ask", "null", "running"),
		"not json",
		rec(2, "question", "ask", "3", "Ship it?"))
	// A step run's question is not the run's own.
	writeLog(t, dir, "0001/ask~0/000001.jsonl", rec(3, "question", "other", "null", "Elsewhere?"))
	v := readLogs(t, node, script, dir, "")
	if v.Question == nil || v.Question.Step != "ask" || v.Question.Ask != "Ship it?" || v.Question.Item == nil || *v.Question.Item != 3 {
		t.Fatalf("open question: got %+v", v.Question)
	}
	// An answer for another item leaves it open; the same item closes it.
	writeLog(t, dir, "0001/looprail/000002.jsonl", rec(4, "answer", "ask", "2", "yes"))
	if v := readLogs(t, node, script, dir, ""); v.Question == nil {
		t.Error("an answer for another item closed the question")
	}
	writeLog(t, dir, "0001/looprail/000003.jsonl", rec(5, "answer", "ask", "3", "yes"))
	if v := readLogs(t, node, script, dir, ""); v.Question != nil {
		t.Errorf("answered in the next file: got %+v", v.Question)
	}
	// A question of a later session is open again, and the highest file
	// number is the newest even past 999999.
	writeLog(t, dir, "0002/looprail/000001.jsonl", rec(6, "question", "ask", "null", "Again?"))
	if v := readLogs(t, node, script, dir, ""); v.Question == nil || v.Question.Ask != "Again?" || v.Question.Item != nil {
		t.Errorf("question of the next session: got %+v", v.Question)
	}
	writeLog(t, dir, "0002/looprail/000002.jsonl", rec(7, "answer", "ask", "null", "ok"))
	if v := readLogs(t, node, script, dir, ""); v.Question != nil {
		t.Errorf("answer in the same session: got %+v", v.Question)
	}
}

// TestOpenQuestionFindsAQuestionBeforeALongTail checks a question followed
// by more records than one read holds is still found, and still closed by
// its answer, and that a long newer session hides an older one's question.
func TestOpenQuestionFindsAQuestionBeforeALongTail(t *testing.T) {
	node, script := logsHarness(t)
	filler := make([]string, 400)
	for i := range filler {
		filler[i] = rec(10+i, "step", "x", "null", strings.Repeat("x", 1000))
	}
	dir := t.TempDir()
	lines := append([]string{rec(1, "question", "old", "null", "Still open?")}, filler...)
	writeLog(t, dir, "0001/looprail/000001.jsonl", lines...)
	if v := readLogs(t, node, script, dir, ""); v.Question == nil || v.Question.Ask != "Still open?" {
		t.Errorf("question before 400 KiB: got %+v", v.Question)
	}
	writeLog(t, dir, "0001/looprail/000001.jsonl", append(lines, rec(500, "answer", "old", "null", "yes"))...)
	if v := readLogs(t, node, script, dir, ""); v.Question != nil {
		t.Errorf("answered after 400 KiB: got %+v", v.Question)
	}

	dir = t.TempDir()
	writeLog(t, dir, "0001/looprail/000001.jsonl", rec(1, "question", "old", "null", "Gone?"))
	writeLog(t, dir, "0002/looprail/000001.jsonl", filler...)
	if v := readLogs(t, node, script, dir, ""); v.Question != nil {
		t.Errorf("question of an earlier session: got %+v", v.Question)
	}
}

// TestLogTailOfALargeFileIsQuick checks /looprail details reads only the
// end of a large step log, and skips the line the read cuts.
func TestLogTailOfALargeFileIsQuick(t *testing.T) {
	node, script := logsHarness(t)
	dir := t.TempDir()
	size := logTailSize(t)
	var lines, want []string
	for i := range 1100 {
		text := strings.Repeat("x", 1000)
		if i >= 1100-size {
			text = "line " + strconv.Itoa(i)
			want = append(want, text)
		}
		lines = append(lines, rec(i+1, "stderr", "code", "null", text))
	}
	writeLog(t, dir, "0001/code~0/000001.jsonl", lines...)
	v := readLogs(t, node, script, dir, "code")
	if !reflect.DeepEqual(v.Tail, want) {
		t.Errorf("got %d lines %v, want the last %d", len(v.Tail), v.Tail, size)
	}
	if v.TailMs > 1000 {
		t.Errorf("logTail took %.0f ms of a 1 MiB file", v.TailMs)
	}
}

// TestLogTimeIsTheNewestRunLogFile checks what discover judges staleness
// by.
func TestLogTimeIsTheNewestRunLogFile(t *testing.T) {
	node, script := logsHarness(t)
	dir := t.TempDir()
	old := time.Now().Add(-time.Hour)
	first := writeLog(t, dir, "0001/looprail/000001.jsonl", rec(1, "step", "a", "null", "running"))
	if err := os.Chtimes(first, old, old); err != nil {
		t.Fatal(err)
	}
	if v := readLogs(t, node, script, dir, ""); int64(v.Time) != old.UnixMilli() {
		t.Errorf("old log: got %v, want %v", int64(v.Time), old.UnixMilli())
	}
	writeLog(t, dir, "0001/looprail/000002.jsonl", rec(2, "step", "a", "null", "running"))
	if v := readLogs(t, node, script, dir, ""); time.Since(time.UnixMilli(int64(v.Time))) > time.Minute {
		t.Errorf("fresh log: got %v", time.UnixMilli(int64(v.Time)))
	}
}

// TestLogTailIsTheRunningStepsRecords checks /looprail details shows the
// step's stderr, result and output records of the newest session.
func TestLogTailIsTheRunningStepsRecords(t *testing.T) {
	node, script := logsHarness(t)
	dir := t.TempDir()
	none := func(v logsView) bool { return len(v.Tail) == 1 && strings.HasPrefix(v.Tail[0], "(") }
	if v := readLogs(t, node, script, dir, "code"); !none(v) {
		t.Errorf("no logs: got %v", v.Tail)
	}
	writeLog(t, dir, "0001/code~0/000001.jsonl", rec(1, "stderr", "code", "null", "from the old session"))
	writeLog(t, dir, "0002/code~0/000001.jsonl",
		rec(2, "call", "code", "null", "a call"),
		rec(3, "stderr", "code", "null", "warming up"),
		"not json")
	writeLog(t, dir, "0002/code~1/000001.jsonl",
		rec(4, "output", "code", "null", "some output"),
		rec(5, "message", "code", "null", "chatter"),
		rec(6, "result", "code", "null", "exit 1"))
	// The folder name's escaping does not matter, only the step.
	writeLog(t, dir, "0002/other~0/000001.jsonl", rec(7, "stderr", "other", "null", "not this step"))
	writeLog(t, dir, "0002/ru%6E~0/000001.jsonl", rec(8, "stderr", "code", "null", "in an odd folder"))
	want := []string{"warming up", "some output", "exit 1", "in an odd folder"}
	if v := readLogs(t, node, script, dir, "code"); !reflect.DeepEqual(v.Tail, want) {
		t.Errorf("got %v, want %v", v.Tail, want)
	}
	if v := readLogs(t, node, script, dir, "quiet"); !none(v) {
		t.Errorf("step without records: got %v", v.Tail)
	}
}

// TestOpenQuestionMatchesAnswersByID checks an answer names its question by
// the id in its data when it has one, and that a question of an earlier
// session is no longer open.
func TestOpenQuestionMatchesAnswersByID(t *testing.T) {
	node, script := logsHarness(t)
	dir := t.TempDir()
	withID := func(r, id string) string {
		return strings.Replace(r, `"data":null`, `"data":{"id":"`+id+`"}`, 1)
	}
	writeLog(t, dir, "0001/looprail/000001.jsonl",
		withID(rec(1, "question", "ask", "null", "First?"), "1-1"),
		withID(rec(2, "question", "ask", "null", "Second?"), "1-2"),
		withID(rec(3, "answer", "ask", "null", "yes"), "1-2"))
	if v := readLogs(t, node, script, dir, ""); v.Question == nil || v.Question.Ask != "First?" {
		t.Errorf("answer by id: got %+v", v.Question)
	}
	writeLog(t, dir, "0002/looprail/000001.jsonl", rec(4, "step", "ask", "null", "running"))
	if v := readLogs(t, node, script, dir, ""); v.Question != nil {
		t.Errorf("question of an earlier session: got %+v", v.Question)
	}
}
