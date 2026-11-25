package cli

import (
	"bufio"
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

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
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

// parity is one run under run --web, waiting at its question, followed by
// status --web from its folder.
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
	p := &parity{run: startWeb(t, context.Background(), "--dir", dir, writeParityLooprail(t))}
	p.runPage = follow(t, p.run.url)
	p.question = p.runPage.findRequest(t, "question")
	p.status = startStatusWeb(t, nil, dir)
	p.statusPage = follow(t, p.status.url)
	p.statusPage.findRequest(t, "question")
	return p
}

func snapshotOf(t *testing.T, page string) map[string]any {
	t.Helper()
	return follow(t, page).find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
}

// snapshotNow is the snapshot a page that connects now gets, read and let
// go of.
func snapshotNow(t *testing.T, page string) map[string]any {
	t.Helper()
	resp, err := http.Get(page + "events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			var m map[string]any
			if err := json.Unmarshal([]byte(data), &m); err != nil {
				t.Fatal(err)
			}
			return m
		}
	}
	t.Fatalf("no snapshot from %s: %v", page, sc.Err())
	return nil
}

// agreed are the snapshots of the run page and the status page once they
// hold the same run, steps, requests and limits, and their trails end the
// same way: each reads the run's events and logs at its own pace. It fails
// with how they differ when they never agree.
func agreed(t *testing.T, when, runPage, statusPage string, kept map[string]bool) (run, status map[string]any) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		run, status = snapshotNow(t, runPage), snapshotNow(t, statusPage)
		var diffs []string
		differ("", jsonOf(pageOf(run, kept)), jsonOf(pageOf(status, kept)), &diffs)
		_, shared := trailDiffs(trailOf(run, kept), trailOf(status, kept))
		if len(diffs) == 0 && shared > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	comparePages(t, when, pageOf(run, kept), pageOf(status, kept))
	compareTrails(t, when, trailOf(run, kept), trailOf(status, kept))
	return run, status
}

// jsonOf is v as it reads back from JSON.
func jsonOf(v any) any {
	var out any
	b, _ := json.Marshal(v)
	json.Unmarshal(b, &out)
	return out
}

// TestStatusWebShowsWhatRunWebShows follows one run on both pages and
// compares what each holds: the run, every step with its outputs, tokens,
// files, item labels and live lines, the question, the limits and the
// records the trail and the notes are drawn from. Both read the run's
// events and logs, so they differ only in what logs/ does not keep, the
// text of a file an agent read or wrote, and when the page heard an item
// start. The status page answers the question, which closes on the run
// page, and the run goes on to its end.
func TestStatusWebShowsWhatRunWebShows(t *testing.T) {
	p := startParity(t)
	records := searchRecords(t, p.run.url)
	if got := searchRecords(t, p.status.url); !jsonEqual(got, records) {
		t.Errorf("the status page's search found %d records, the run page's %d", len(got), len(records))
	}
	kept := keptLines(records)
	_, statusSnap := agreed(t, "while the run asks", p.run.url, p.status.url, kept)
	if labels := snapshotSteps(statusSnap)["each"]["labels"]; fmt.Sprint(labels) != `["a" "b"]` {
		t.Errorf("the for_each step's labels on the status page %v", labels)
	}
	reqs, _ := statusSnap["requests"].([]any)
	if len(reqs) != 1 {
		t.Fatalf("the status page's requests %v, want the question", reqs)
	}
	if _, marked := reqs[0].(map[string]any)["elsewhere"]; marked {
		t.Errorf("the status page marks the question as answered elsewhere: %v", reqs[0])
	}
	if run, _ := statusSnap["run"].(map[string]any); run["controls"] != true {
		t.Errorf("the status page offers no controls: %v", run)
	}

	if code, body := (&webRun{t: t, url: p.status.url}).post(map[string]any{"id": reqs[0].(map[string]any)["id"], "text": "yes"}); code != http.StatusOK {
		t.Fatalf("an answer posted to the status page: %d %v", code, body)
	}
	p.runPage.find(t, "the question closed on the run page", func(m map[string]any) bool { return m["type"] == "closed" && m["id"] == p.question["id"] })
	if res := p.run.exit(); res.code != 0 {
		t.Fatalf("run exit %d: %s", res.code, res.stderr)
	}
	if code := p.status.exit(t); code != 0 {
		t.Fatalf("status exit %d; stderr:\n%s", code, p.status.stderr.String())
	}
	waitfor.WaitFor(t, "the run page's events to end", p.runPage.ended)
	waitfor.WaitFor(t, "the status page's events to end", p.statusPage.ended)
	// A step's last message came before the lines each page heard after
	// it, which the trails hold.
	runEnd, statusEnd := folded(p.runPage.all()), folded(p.statusPage.all())
	comparePages(t, "at the run's end", withoutLines(pageOf(runEnd, kept)), withoutLines(pageOf(statusEnd, kept)))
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

// withoutLines is page, as pageOf gives it, less its steps' lines.
func withoutLines(page any) any {
	p, _ := page.(map[string]any)
	steps, _ := p["steps"].(map[string]any)
	for name, s := range steps {
		if s, ok := s.(map[string]any); ok {
			s = maps.Clone(s)
			delete(s, "recent")
			delete(s, "lines")
			steps[name] = s
		}
	}
	return p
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
	diffs, shared := trailDiffs(run, status)
	slices.Sort(diffs)
	for _, d := range diffs {
		t.Errorf("%s, the pages differ at %s", when, d)
	}
	if shared == 0 {
		t.Errorf("%s, the trails share no step: the run page's %d lines, the status page's %d", when, len(run), len(status))
	}
}

// trailDiffs are the paths at which the trails differ, as compareTrails
// compares them, and how many steps they share.
func trailDiffs(run, status []any) (diffs []string, shared int) {
	runBy, statusBy := byStep(run), byStep(status)
	for _, key := range slices.Sorted(maps.Keys(runBy)) {
		r, s := runBy[key], statusBy[key]
		if len(s) == 0 {
			continue
		}
		shared++
		n := min(len(r), len(s))
		var d []string
		differ("", jsonOf(r[len(r)-n:]), jsonOf(s[len(s)-n:]), &d)
		for _, x := range d {
			diffs = append(diffs, "the trail of "+key+" "+x)
		}
	}
	return diffs, shared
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

// TestStatusWebShowsAFailureAsRunWebDoes follows a run that stops on a
// failed step on both pages: the status page's failure question carries all
// the run page's does, its error, the end of its output and its log
// folder, and the status page answers it.
func TestStatusWebShowsAFailureAsRunWebDoes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	run := startWeb(t, context.Background(), "--dir", dir, writeLooprail(t, failingLooprail))
	follow(t, run.url).findRequest(t, "question")
	status := startStatusWeb(t, nil, dir)
	got := follow(t, status.url).findRequest(t, "question")
	f, _ := got["failure"].(map[string]any)
	if f["output"] != "FAIL TestLogin" || f["log"] != filepath.Join(dir, "logs", "0001", "ci~1") ||
		!strings.Contains(fmt.Sprint(f["error"]), "exited 1") || len(got["choices"].([]any)) != 3 {
		t.Errorf("the status page's failure question %v", got)
	}
	agreed(t, "while the run asks", run.url, status.url, keptLines(searchRecords(t, run.url)))
	if code, body := (&webRun{t: t, url: status.url}).post(map[string]any{"id": got["id"], "action": "skip"}); code != http.StatusOK {
		t.Fatalf("the status page's skip: %d %v", code, body)
	}
	if res := run.exit(); res.code != 0 {
		t.Fatalf("run exit %d: %s", res.code, res.stderr)
	}
	if code := status.exit(t); code != 0 {
		t.Fatalf("status exit %d; stderr:\n%s", code, status.stderr.String())
	}
}

// TestStatusWebPageDrawsTheRun loads the page status --web serves in a
// headless browser, fed the snapshot and the records it gives for a run
// that asks, and checks with testdata/status.js that it draws the
// episodes, the notes, the for_each items by name and the question to
// answer on the page.
func TestStatusWebPageDrawsTheRun(t *testing.T) {
	browser := chromium(t)
	p := startParity(t)
	agreed(t, "while the run asks", p.run.url, p.status.url, keptLines(searchRecords(t, p.run.url)))
	drawStatus(t, browser, p.status.url, "testdata/status.js")
	p.run.post(map[string]any{"id": p.question["id"], "text": "yes"})
	if res := p.run.exit(); res.code != 0 {
		t.Fatalf("run exit %d: %s", res.code, res.stderr)
	}
}

// TestStatusWebPageDrawsAFailure loads the page status --web serves
// for a run that stops on a failed step, and checks with
// testdata/status-failure.js that the failure shows in the failure bar
// and in the failure modal, whole and with the choices that answer it,
// which the step's button opens too.
func TestStatusWebPageDrawsAFailure(t *testing.T) {
	browser := chromium(t)
	dir := filepath.Join(t.TempDir(), "run")
	run := startWeb(t, context.Background(), "--dir", dir, writeLooprail(t, failingLooprail))
	asked := follow(t, run.url).findRequest(t, "question")
	status := startStatusWeb(t, nil, dir)
	follow(t, status.url).findRequest(t, "question")
	agreed(t, "while the run asks", run.url, status.url, keptLines(searchRecords(t, run.url)))
	drawStatus(t, browser, status.url, "testdata/status-failure.js")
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

// drawStatus loads the page status --web serves at url in browser, fed its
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
	scripts := "<script>window.statusFed = " + string(fed) + "; window.testDesign = window.statusFed.snapshot.design;</script>"
	for _, path := range []string{"../front/render/testdata/live-prelude.js", script} {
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

// TestStatusWebPageDrawsARunWhoseFileIsGone deletes a run's looprail file once
// the run started, and checks with testdata/status-gone.js that the page
// status --web serves still draws the Line and the Setup, from the run's
// design event.
func TestStatusWebPageDrawsARunWhoseFileIsGone(t *testing.T) {
	browser := chromium(t)
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "gone"
description = "Its file is deleted while it runs."

[limits.shell]
max_parallel = 3

[[step.first]]
kind = "shell"
description = "Passes."
run = ["true"]

[[step.ask]]
kind = "human"
description = "Asks."
needs = ["first"]
ask = "Go on?"
`)
	dir := filepath.Join(t.TempDir(), "run")
	run := startWeb(t, context.Background(), "--dir", dir, wf)
	asked := follow(t, run.url).findRequest(t, "question")
	if err := os.Remove(wf); err != nil {
		t.Fatal(err)
	}
	status := startStatusWeb(t, nil, dir)
	follow(t, status.url).findRequest(t, "question")
	drawStatus(t, browser, status.url, "testdata/status-gone.js")
	run.post(map[string]any{"id": asked["id"], "text": "yes"})
	if res := run.exit(); res.code != 0 {
		t.Fatalf("run exit %d: %s", res.code, res.stderr)
	}
	if code := status.exit(t); code != 0 {
		t.Fatalf("status exit %d; stderr:\n%s", code, status.stderr.String())
	}
}
