package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

// writeParityLooprail writes a looprail with a shell step, an agent step
// that thinks, a looprail step, a for_each looprail step and a human step
// that asks once the others passed, with the child beside it.
func writeParityLooprail(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	child := filepath.Join(dir, "child.toml")
	writeFile(t, child, webChildLooprail)
	writeFile(t, filepath.Join(dir, "brief.md"), "Think.\n")
	wf := filepath.Join(dir, "wf.toml")
	writeFile(t, wf, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "parity"

[[step.list]]
kind = "shell"
description = "Lists."
run = ["echo listing", """echo '{"names":["a","b"]}' > $LOOPRAIL_OUTPUTS"""]

[step.list.outputs]
names = { type = "list", description = "The names." }

[[step.think]]
kind = "agent"
description = "Thinks."
agent = { command = %s, model = "m1" }
brief = "brief.md"
needs = ["list"]

[step.think.outputs]
summary = { type = "string", description = "What it thought." }

[[step.checks]]
kind = "looprail"
description = "Runs checks."
looprail = %q
needs = ["list"]

[[step.each]]
kind = "looprail"
description = "Runs each."
looprail = %q
for_each = "{{ steps.list.outputs.names }}"
needs = ["list"]

[[step.approve]]
kind = "human"
description = "Asks."
needs = ["think", "checks", "each"]
ask = "Ship it?"
`, agentVector(t, "-models", "m1", "-think", "pondering the list", "-reply", `{"summary":"thought"}`), relative(t, child), relative(t, child)))
	return wf
}

// parity is one run under run --web2, waiting at its question, followed by
// status --web2 from its folder.
type parity struct {
	run        *webRun
	runPage    *pageEvents
	status     *statusWebRun
	statusPage *pageEvents
	question   map[string]any
}

func startParity(t *testing.T) *parity {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run")
	p := &parity{run: startWeb(t, context.Background(), "--web2", "--dir", dir, writeParityLooprail(t))}
	p.runPage = follow(t, p.run.url)
	p.question = p.runPage.findRequest(t, "question")
	p.status = startStatusWeb(t, nil, "--web2", dir)
	p.statusPage = follow(t, p.status.url)
	p.statusPage.findRequest(t, "question")
	return p
}

func snapshotOf(t *testing.T, page string) map[string]any {
	t.Helper()
	return follow(t, page).find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
}

// TestStatusWeb2ShowsWhatRunWeb2Shows follows one run on both pages and
// compares what each holds: the run, every step with its outputs, tokens,
// files, item labels and live lines, the question, the limits and the
// records the trail and the notes are drawn from. The pages differ only in
// what logs/ does not keep: the output of a command that passed, the text
// of a file an agent read or wrote, and when the page heard an item start.
// Their trails, the lines the episodes and the notes are drawn from, must
// end the same way.
// The question is answered only where the run was started.
func TestStatusWeb2ShowsWhatRunWeb2Shows(t *testing.T) {
	p := startParity(t)
	runSnap, statusSnap := snapshotOf(t, p.run.url), snapshotOf(t, p.status.url)
	records := searchRecords(t, p.run.url)
	if got := searchRecords(t, p.status.url); !jsonEqual(got, records) {
		t.Errorf("the status page's search found %d records, the run page's %d", len(got), len(records))
	}
	if labels := snapshotSteps(statusSnap)["each"]["labels"]; fmt.Sprint(labels) != `["a" "b"]` {
		t.Errorf("the for_each step's labels on the status page %v", labels)
	}
	reqs, _ := statusSnap["requests"].([]any)
	if len(reqs) != 1 || reqs[0].(map[string]any)["elsewhere"] != true {
		t.Errorf("the status page's requests %v, want the question marked elsewhere", reqs)
	}
	if code, body := (&webRun{t: t, url: p.status.url}).post(map[string]any{"id": reqs[0].(map[string]any)["id"], "text": "yes"}); code != http.StatusConflict || !strings.Contains(fmt.Sprint(body["error"]), "where the run was started") {
		t.Errorf("an answer posted to the status page: %d %v", code, body)
	}
	if run, _ := statusSnap["run"].(map[string]any); run["controls"] != true || run["control_note"] == nil {
		t.Errorf("the status page offers controls %v, note %v", run["controls"], run["control_note"])
	}
	kept := keptLines(records)
	comparePages(t, "while the run asks", pageOf(runSnap, kept), pageOf(statusSnap, kept))
	compareTrails(t, "while the run asks", trailOf(runSnap, kept), trailOf(statusSnap, kept))

	p.run.post(map[string]any{"id": p.question["id"], "text": "yes"})
	if res := p.run.exit(); res.code != 0 {
		t.Fatalf("run exit %d: %s", res.code, res.stderr)
	}
	if code := p.status.exit(t); code != 0 {
		t.Fatalf("status exit %d; stderr:\n%s", code, p.status.stderr.String())
	}
	waitfor.WaitFor(t, "the run page's events to end", p.runPage.ended)
	waitfor.WaitFor(t, "the status page's events to end", p.statusPage.ended)
	runEnd, statusEnd := folded(p.runPage.all()), folded(p.statusPage.all())
	comparePages(t, "at the run's end", pageOf(runEnd, kept), pageOf(statusEnd, kept))
	compareTrails(t, "at the run's end", trailOf(runEnd, kept), trailOf(statusEnd, kept))
}

// keptLines are the log lines logs/ keeps: those of the stderr and output
// records, a line at a time as a page shows them.
func keptLines(records []any) map[string]bool {
	kept := map[string]bool{}
	for _, r := range records {
		r := r.(map[string]any)
		if r["kind"] == "stderr" || r["kind"] == "output" {
			for line := range strings.Lines(fmt.Sprint(r["text"])) {
				kept[strings.TrimRight(line, "\r\n")] = true
			}
		}
	}
	return kept
}

// folded is the snapshot a page's events add up to. Its trail is every
// line the page heard, the snapshot's and each live line's after it, a
// chunk of thought or message joined to the line it goes on as the page
// joins it, and not only the last few a snapshot holds.
func folded(msgs []map[string]any) map[string]any {
	snap := map[string]any{}
	steps := map[string]any{}
	reqs := map[string]any{}
	var trail []any
	for _, m := range msgs {
		switch m["type"] {
		case "snapshot":
			snap = m
			trail, _ = m["trail"].([]any)
			trail = slices.Clone(trail)
			list, _ := m["steps"].([]any)
			for _, s := range list {
				steps[fmt.Sprint(s.(map[string]any)["name"])] = s
			}
			open, _ := m["requests"].([]any)
			for _, r := range open {
				reqs[fmt.Sprint(r.(map[string]any)["id"])] = r
			}
		case "run":
			snap["run"] = m["run"]
		case "step":
			steps[fmt.Sprint(m["step"].(map[string]any)["name"])] = m["step"]
		case "request":
			reqs[fmt.Sprint(m["request"].(map[string]any)["id"])] = m["request"]
		case "closed":
			delete(reqs, fmt.Sprint(m["id"]))
		case "limits":
			snap["limits"] = m["limits"]
		case "live":
			trail = heard(trail, fmt.Sprint(m["name"]), m["line"].(map[string]any))
		}
	}
	snap["trail"] = trail
	var list, open []any
	for _, s := range steps {
		list = append(list, s)
	}
	for _, r := range reqs {
		open = append(open, r)
	}
	snap["steps"], snap["requests"] = list, open
	return snap
}

// pageOf is what a page holds that both pages must agree on: the run, the
// steps by name, the requests and the limits. Ids are each server's own,
// and kept says which log lines logs/ holds.
func pageOf(snap map[string]any, kept map[string]bool) any {
	steps := map[string]any{}
	list, _ := snap["steps"].([]any)
	for _, s := range list {
		steps[fmt.Sprint(s.(map[string]any)["name"])] = s
	}
	var reqs []any
	open, _ := snap["requests"].([]any)
	for _, r := range open {
		r := maps.Clone(r.(map[string]any))
		delete(r, "id")
		delete(r, "elsewhere")
		reqs = append(reqs, r)
	}
	sort.Slice(reqs, func(i, j int) bool { return fmt.Sprint(reqs[i]) < fmt.Sprint(reqs[j]) })
	// The status page alone says what its Kill does to another process.
	run, _ := snap["run"].(map[string]any)
	if run != nil {
		run = maps.Clone(run)
		delete(run, "control_note")
	}
	return trim(map[string]any{"run": run, "steps": steps, "requests": reqs, "limits": snap["limits"]}, kept)
}

// heard adds the live line l of step to trail, joining a chunk of thought
// or message to the line it goes on, as the page's trail does.
func heard(trail []any, step string, l map[string]any) []any {
	if n := len(trail); n > 0 && (l["kind"] == "thought" || l["kind"] == "message") {
		last := trail[n-1].(map[string]any)
		if last["step"] == step && last["kind"] == l["kind"] && jsonEqual(last["item"], l["item"]) {
			last["text"] = fmt.Sprint(last["text"]) + fmt.Sprint(l["text"])
			return trail
		}
	}
	line := maps.Clone(l)
	line["step"] = step
	return append(trail, line)
}

// trailOf is the trail a page holds, less what logs/ does not keep.
func trailOf(snap map[string]any, kept map[string]bool) []any {
	trail, _ := snap["trail"].([]any)
	out, _ := trim(trail, kept).([]any)
	return out
}

// compareTrails fails unless, for each step and item both trails hold,
// their lines end the same way. Steps run at once and the status page reads
// their folders one after another, so only a step's own lines keep their
// order between the pages. Each trail holds only the last lines its page
// heard, or what its snapshot held, so a step's shorter run of lines is
// compared with as many of the longer's last ones, and a step one trail no
// longer holds is not compared; the run page's unkept log lines, which
// trailOf dropped, can leave its snapshot's trail the shorter.
func compareTrails(t *testing.T, when string, run, status []any) {
	t.Helper()
	runBy, statusBy := byStep(run), byStep(status)
	shared := 0
	for _, key := range slices.Sorted(maps.Keys(runBy)) {
		r, s := runBy[key], statusBy[key]
		if len(s) == 0 {
			continue
		}
		shared++
		n := min(len(r), len(s))
		comparePages(t, when+", in the trail of "+key, r[len(r)-n:], s[len(s)-n:])
	}
	if shared == 0 {
		t.Errorf("%s, the trails share no step: the run page's %d lines, the status page's %d", when, len(run), len(status))
	}
}

// byStep is the lines of trail by their step and item, each in its order.
func byStep(trail []any) map[string][]any {
	out := map[string][]any{}
	for _, l := range trail {
		m, _ := l.(map[string]any)
		key := fmt.Sprint(m["step"])
		if item, ok := m["item"]; ok && item != nil {
			key += fmt.Sprintf("[%v]", item)
		}
		out[key] = append(out[key], l)
	}
	return out
}

// trim drops from v what logs/ does not keep: a log line no record holds,
// a file's text after its path, and when the page heard an item start or
// end.
func trim(v any, kept map[string]bool) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if k == "begun" || k == "ended" {
				continue
			}
			out[k] = trim(e, kept)
		}
		if out["kind"] == "file" {
			out["text"], _, _ = strings.Cut(fmt.Sprint(out["text"]), "\n")
		}
		return out
	case []any:
		out := []any{}
		for _, e := range x {
			if l, ok := e.(map[string]any); ok && l["kind"] == "log" && isLine(l) && !kept[fmt.Sprint(l["text"])] {
				continue
			}
			out = append(out, trim(e, kept))
		}
		return out
	}
	return v
}

// isLine is whether m is a live line or a trail line: a kind and a text,
// with its item and, in the trail, its step.
func isLine(m map[string]any) bool {
	for k := range m {
		if k != "kind" && k != "text" && k != "item" && k != "step" {
			return false
		}
	}
	return true
}

func jsonEqual(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func comparePages(t *testing.T, when string, run, status any) {
	t.Helper()
	var a, b any
	ja, _ := json.Marshal(run)
	jb, _ := json.Marshal(status)
	json.Unmarshal(ja, &a)
	json.Unmarshal(jb, &b)
	var diffs []string
	differ("", a, b, &diffs)
	slices.Sort(diffs)
	for _, d := range diffs {
		t.Errorf("%s, the pages differ at %s", when, d)
	}
}

// differ adds to diffs each path at which a, the run page's, and b, the
// status page's, differ.
func differ(path string, a, b any, diffs *[]string) {
	switch av := a.(type) {
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok {
			*diffs = append(*diffs, fmt.Sprintf("%s: run page %.300v, status page %.300v", path, a, b))
			return
		}
		for k := range av {
			differ(path+"."+k, av[k], bv[k], diffs)
		}
		for k := range bv {
			if _, ok := av[k]; !ok {
				differ(path+"."+k, nil, bv[k], diffs)
			}
		}
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			*diffs = append(*diffs, fmt.Sprintf("%s: run page %.600v, status page %.600v", path, a, b))
			return
		}
		for i := range av {
			differ(fmt.Sprintf("%s[%d]", path, i), av[i], bv[i], diffs)
		}
	default:
		if !jsonEqual(a, b) {
			*diffs = append(*diffs, fmt.Sprintf("%s: run page %.300v, status page %.300v", path, a, b))
		}
	}
}

// TestStatusWeb2ShowsAFailureAsRunWeb2Does follows a run that stops on a
// failed step on both pages: the status page's failure question carries all
// the run page's does, its error, the end of its output and its log folder,
// marked to be answered where the run was started.
func TestStatusWeb2ShowsAFailureAsRunWeb2Does(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	run := startWeb(t, context.Background(), "--web2", "--dir", dir, writeLooprail(t, failingLooprail))
	asked := follow(t, run.url).findRequest(t, "question")
	status := startStatusWeb(t, nil, "--web2", dir)
	got := follow(t, status.url).findRequest(t, "question")
	f, _ := got["failure"].(map[string]any)
	if got["elsewhere"] != true || f["output"] != "FAIL TestLogin" || f["log"] != filepath.Join(dir, "logs", "0001", "ci~1") ||
		!strings.Contains(fmt.Sprint(f["error"]), "exited 1") || len(got["choices"].([]any)) != 3 {
		t.Errorf("the status page's failure question %v", got)
	}
	kept := keptLines(searchRecords(t, run.url))
	comparePages(t, "while the run asks", pageOf(snapshotOf(t, run.url), kept), pageOf(snapshotOf(t, status.url), kept))
	run.post(map[string]any{"id": asked["id"], "action": "skip"})
	if res := run.exit(); res.code != 0 {
		t.Fatalf("run exit %d: %s", res.code, res.stderr)
	}
	if code := status.exit(t); code != 0 {
		t.Fatalf("status exit %d; stderr:\n%s", code, status.stderr.String())
	}
}

// TestStatusWeb2PageDrawsTheRun loads the V2 page status --web2 serves in a
// headless browser, fed the snapshot and the records it gives for a run
// that asks, and checks with testdata/v2-status.js that it draws the
// episodes, the notes, the for_each items by name and the question marked
// to be answered where the run was started.
func TestStatusWeb2PageDrawsTheRun(t *testing.T) {
	browser := chromium(t)
	p := startParity(t)
	drawStatus(t, browser, p.status.url, "testdata/v2-status.js")
	p.run.post(map[string]any{"id": p.question["id"], "text": "yes"})
	if res := p.run.exit(); res.code != 0 {
		t.Fatalf("run exit %d: %s", res.code, res.stderr)
	}
}

// TestStatusWeb2PageDrawsAFailure loads the V2 page status --web2 serves
// for a run that stops on a failed step, and checks with
// testdata/v2-status-failure.js that its card shows the failure whole, with
// no way to answer it, and that the step's button shows the card instead of
// opening the failure modal.
func TestStatusWeb2PageDrawsAFailure(t *testing.T) {
	browser := chromium(t)
	dir := filepath.Join(t.TempDir(), "run")
	run := startWeb(t, context.Background(), "--web2", "--dir", dir, writeLooprail(t, failingLooprail))
	asked := follow(t, run.url).findRequest(t, "question")
	status := startStatusWeb(t, nil, "--web2", dir)
	follow(t, status.url).findRequest(t, "question")
	drawStatus(t, browser, status.url, "testdata/v2-status-failure.js")
	run.post(map[string]any{"id": asked["id"], "action": "skip"})
	if res := run.exit(); res.code != 0 {
		t.Fatalf("run exit %d: %s", res.code, res.stderr)
	}
}

func chromium(t *testing.T) string {
	t.Helper()
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	return browser
}

// drawStatus loads the page status --web2 serves at url in browser, fed its
// snapshot as window.statusFed.snapshot and its records, oldest first, as
// window.statusFed.records, and fails unless script's checks pass.
func drawStatus(t *testing.T, browser, url, script string) {
	t.Helper()
	snap := snapshotOf(t, url)
	records := searchRecords(t, url)
	slices.Reverse(records)
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	page, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET the page: %s, %v", resp.Status, err)
	}
	fed, _ := json.Marshal(map[string]any{"snapshot": snap, "records": records})
	scripts := "<script>window.statusFed = " + string(fed) + ";</script>"
	for _, path := range []string{"../front/render/testdata/v2-live-prelude.js", script} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		scripts += "<script>" + string(b) + "</script>"
	}
	tmp, err := os.MkdirTemp("/tmp", "lr-status-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	file := filepath.Join(tmp, "status.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+scripts, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	browsePage(t, browser, filepath.Join(tmp, "profile"), "file://"+file)
}

// browsePage opens url in a headless browser, as the render package's page
// tests do, and fails unless the page's checks passed. The deadline only
// catches a browser that hangs: on a loaded machine the page's virtual time
// budget can take well over its length in wall time to spend.
func browsePage(t *testing.T, browser, profile, url string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	// --no-zygote lets Chromium start on the CI runner, nix develop's
	// LD_LIBRARY_PATH points a system Chromium at the wrong glibc, and
	// --disable-extensions keeps out extensions a machine's policy forces in.
	args := []string{"--headless", "--no-sandbox", "--no-zygote", "--disable-gpu", "--disable-dev-shm-usage", "--no-proxy-server", "--disable-extensions",
		"--user-data-dir=" + profile, "--window-size=1440,1000", "--virtual-time-budget=20000", "--dump-dom", url}
	cmd := exec.CommandContext(ctx, browser, args...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "LD_LIBRARY_PATH=") })
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v\n%s", err, out)
	}
	tag := regexp.MustCompile(`<body[^>]*>`).FindString(string(out))
	if strings.Contains(tag, `data-test="passed"`) {
		return
	}
	if m := regexp.MustCompile(`data-failure="([^"]*)"`).FindStringSubmatch(tag); m != nil {
		t.Fatalf("%s: %s", url, html.UnescapeString(m[1]))
	}
	t.Fatalf("%s: the browser did not finish the checks: %.2000s", url, out)
}
