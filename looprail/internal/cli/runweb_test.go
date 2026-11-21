package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

const webChildLooprail = `
[metadata]
spec_version = "0.1.0"
name = "web-child"

[[step.probe]]
kind = "shell"
description = "Probes."
run = ["echo probing-the-child", "printf '{\"verdict\":\"fine\"}' > \"$LOOPRAIL_OUTPUTS\""]

[step.probe.outputs]
verdict = { type = "string", description = "What it found." }
`

// writeWebLooprail writes a looprail with an int input, a shell step that
// logs a line, a looprail step, and a human step, with the child beside it.
func writeWebLooprail(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	child := filepath.Join(dir, "child.toml")
	writeFile(t, child, webChildLooprail)
	wf := filepath.Join(dir, "wf.toml")
	writeFile(t, wf, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "web"

[inputs.static]
count = { type = "int", description = "How many.", min = 1 }

[[step.write]]
kind = "shell"
description = "Writes."
run = ["echo wrote-{{ inputs.count }}"]

[[step.checks]]
kind = "looprail"
description = "Runs checks."
looprail = %q
needs = ["write"]

[[step.approve]]
kind = "human"
description = "Asks."
needs = ["checks"]
ask = "Ship {{ inputs.count }}?"
`, relative(t, child)))
	return wf
}

type webResult struct {
	code   int
	stderr string
}

type webRun struct {
	t    *testing.T
	url  string
	done chan webResult
}

// startWeb runs run with flag, --web or --web2, and args, with no browser,
// and returns once the page is up.
func startWeb(t *testing.T, ctx context.Context, flag string, args ...string) *webRun {
	t.Helper()
	urls := make(chan string, 1)
	r := &webRun{t: t, done: make(chan webResult, 1)}
	opts, err := parseRunArgs(append([]string{flag}, args...), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		var stderr lockedBuffer
		code := runWeb(ctx, opts, strings.NewReader(""), &stderr, webHooks{
			open:    func(string) error { return errors.New("no browser here") },
			serving: func(u string) { urls <- u },
		})
		r.done <- webResult{code, stderr.String()}
	}()
	select {
	case r.url = <-urls:
	case res := <-r.done:
		t.Fatalf("run %s ended before serving: exit %d, stderr %s", flag, res.code, res.stderr)
	case <-time.After(30 * time.Second):
		t.Fatalf("run %s never served the page", flag)
	}
	return r
}

func (r *webRun) exit() webResult {
	r.t.Helper()
	select {
	case res := <-r.done:
		return res
	case <-time.After(30 * time.Second):
		r.t.Fatal("run --web never exited")
	}
	return webResult{}
}

// post answers on behalf of the page, from its own origin.
func (r *webRun) post(body any) (int, map[string]any) {
	r.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, r.url+"answer", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://"+req.URL.Host)
	return do(r.t, req)
}

func do(t *testing.T, req *http.Request) (int, map[string]any) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// pageEvents follows the page's events as a browser's EventSource would.
type pageEvents struct {
	mu   sync.Mutex
	msgs []map[string]any
	end  bool
}

func follow(t *testing.T, page string) *pageEvents {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, page+"events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if ct := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || ct != "text/event-stream" {
		cancel()
		t.Fatalf("GET events: %s, %s", resp.Status, ct)
	}
	p := &pageEvents{}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			data, ok := strings.CutPrefix(sc.Text(), "data: ")
			if !ok {
				continue
			}
			var m map[string]any
			if json.Unmarshal([]byte(data), &m) == nil {
				p.mu.Lock()
				p.msgs = append(p.msgs, m)
				p.mu.Unlock()
			}
		}
		p.mu.Lock()
		p.end = true
		p.mu.Unlock()
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})
	return p
}

func (p *pageEvents) all() []map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]map[string]any(nil), p.msgs...)
}

func (p *pageEvents) ended() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.end
}

// find returns the first message match accepts, waiting for one to come.
func (p *pageEvents) find(t *testing.T, what string, match func(map[string]any) bool) map[string]any {
	t.Helper()
	var found map[string]any
	waitfor.WaitFor(t, what, func() bool {
		for _, m := range p.all() {
			if match(m) {
				found = m
				return true
			}
		}
		return false
	})
	return found
}

// requestOf is the request of the kind that m opens, or that a snapshot
// holds, nil when it has none.
func requestOf(m map[string]any, kind string) map[string]any {
	reqs, _ := m["requests"].([]any)
	if r, ok := m["request"].(map[string]any); ok {
		reqs = append(reqs, r)
	}
	for _, r := range reqs {
		if r := r.(map[string]any); r["kind"] == kind {
			return r
		}
	}
	return nil
}

func request(kind string) func(map[string]any) bool {
	return func(m map[string]any) bool { return requestOf(m, kind) != nil }
}

// findRequest waits for a request of the kind to open.
func (p *pageEvents) findRequest(t *testing.T, kind string) map[string]any {
	t.Helper()
	return requestOf(p.find(t, "a request of kind "+kind, request(kind)), kind)
}

func stepIs(name, status string) func(map[string]any) bool {
	return func(m map[string]any) bool {
		s, _ := m["step"].(map[string]any)
		return m["type"] == "step" && s["name"] == name && s["status"] == status && s["items"] == nil
	}
}

func runIsDone(m map[string]any) bool {
	r, _ := m["run"].(map[string]any)
	return m["type"] == "run" && r["state"] == "done"
}

func TestWebRunShowsProgressAndTakesTheAnswers(t *testing.T) {
	t.Skip("flaky: the answer POST is reset by the server; tracked in #637")
	wf := writeWebLooprail(t)
	r := startWeb(t, context.Background(), "--web", "--dir", filepath.Join(t.TempDir(), "run"), wf)
	if !strings.HasPrefix(r.url, "http://127.0.0.1:") {
		t.Errorf("url %q", r.url)
	}
	resp, err := http.Get(r.url)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, want := range []string{`data-path="write"`, `data-path="checks/probe"`, `id="requests"`, "new EventSource('events')", "Served by looprail run --web"} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("the page has no %s", want)
		}
	}
	ev := follow(t, r.url)
	snap := ev.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	if run := snap["run"].(map[string]any); run["loop"] != "web" {
		t.Errorf("snapshot run %v", run)
	}
	form := ev.findRequest(t, "inputs")
	fields := form["fields"].([]any)
	if len(fields) != 1 {
		t.Fatalf("fields %v", fields)
	}
	if f := fields[0].(map[string]any); f["name"] != "count" || f["describe"] != "int, min 1" || f["description"] != "How many." || f["required"] != true {
		t.Errorf("field %v", f)
	}
	code, body := r.post(map[string]any{"id": form["id"], "values": map[string]string{"count": "0"}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body["errors"]), "count") {
		t.Errorf("a count of 0: %d %v", code, body)
	}
	ev.find(t, "the form again, with the error", func(m map[string]any) bool {
		rq, _ := m["request"].(map[string]any)
		return rq["kind"] == "inputs" && rq["errors"] != nil
	})
	if code, body := r.post(map[string]any{"id": form["id"], "values": map[string]string{"count": "3"}}); code != http.StatusOK {
		t.Fatalf("a count of 3: %d %v", code, body)
	}
	ev.find(t, "write running", stepIs("write", "running"))
	ev.find(t, "write passed", stepIs("write", "passed"))
	ev.find(t, "the line write logged", func(m map[string]any) bool {
		l, _ := m["line"].(map[string]any)
		return m["type"] == "live" && m["name"] == "write" && l["kind"] == "log" && l["text"] == "wrote-3"
	})
	ev.find(t, "the looprail step's step passed", func(m map[string]any) bool {
		s, _ := m["step"].(map[string]any)
		out, _ := s["outputs"].(map[string]any)
		return stepIs("checks/probe", "passed")(m) && s["path"] == "checks/probe" && out["verdict"] == "fine"
	})
	q := ev.findRequest(t, "question")
	if q["step"] != "approve" || q["ask"] != "Ship 3?" || q["path"] != "approve" {
		t.Errorf("question %v", q)
	}
	if code, body := r.post(map[string]any{"id": q["id"], "text": "yes"}); code != http.StatusOK {
		t.Fatalf("answer: %d %v", code, body)
	}
	if code, _ := r.post(map[string]any{"id": q["id"], "text": "again"}); code != http.StatusConflict {
		t.Errorf("a second answer: %d, want 409", code)
	}
	res := r.exit()
	if res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	done := ev.find(t, "the run's end", runIsDone)["run"].(map[string]any)
	if done["exit"] != float64(0) || done["verdict"] != "every step passed or was skipped" {
		t.Errorf("end %v", done)
	}
	waitfor.WaitFor(t, "the events to end", ev.ended)
	if !strings.Contains(res.stderr, "could not open a browser: no browser here") || !strings.Contains(res.stderr, r.url) {
		t.Errorf("stderr does not say where the page is: %s", res.stderr)
	}
}

// waitingRun starts a looprail on run --web whose first step passes and
// whose second asks, and returns once the question is open.
func waitingRun(t *testing.T, ctx context.Context) (*webRun, map[string]any) {
	t.Helper()
	return waitingRunOn(t, ctx, "--web")
}

// waitingRunOn is waitingRun with flag, --web or --web2.
func waitingRunOn(t *testing.T, ctx context.Context, flag string) (*webRun, map[string]any) {
	t.Helper()
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "waits"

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
	r := startWeb(t, ctx, flag, "--dir", filepath.Join(t.TempDir(), "run"), wf)
	q := follow(t, r.url).findRequest(t, "question")
	return r, q
}

func TestWebRefusesPostsFromElsewhere(t *testing.T) {
	r, q := waitingRun(t, context.Background())
	body := `{"id":"` + q["id"].(string) + `","text":"yes"}`
	post := func(to string, header map[string]string) *http.Request {
		req, _ := http.NewRequest(http.MethodPost, to, strings.NewReader(body))
		for k, v := range header {
			if k == "Host" {
				req.Host = v
				continue
			}
			req.Header.Set(k, v)
		}
		return req
	}
	u, err := url.Parse(r.url)
	if err != nil {
		t.Fatal(err)
	}
	host := u.Host
	asJSON := map[string]string{"Content-Type": "application/json"}
	for _, c := range []struct {
		name string
		req  *http.Request
		want int
	}{
		{"another site's origin", post(r.url+"answer", map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}), http.StatusForbidden},
		{"a cross-site fetch", post(r.url+"answer", map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"}), http.StatusForbidden},
		{"a plain form", post(r.url+"answer", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}), http.StatusForbidden},
		{"another host name", post(r.url+"answer", map[string]string{"Content-Type": "application/json", "Host": "evil.example:" + u.Port()}), http.StatusMisdirectedRequest},
		{"no token", post("http://"+host+"/answer", asJSON), http.StatusNotFound},
		{"a wrong token", post("http://"+host+"/0123456789abcdef0123456789abcdef/answer", asJSON), http.StatusNotFound},
	} {
		if code, _ := do(t, c.req); code != c.want {
			t.Errorf("%s: %d, want %d", c.name, code, c.want)
		}
	}
	late := follow(t, r.url)
	snap := late.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	if reqs := snap["requests"].([]any); len(reqs) != 1 {
		t.Fatalf("a refused post answered the question: %v", reqs)
	}
	if code, _ := r.post(map[string]any{"id": q["id"], "text": "yes"}); code != http.StatusOK {
		t.Fatalf("the page's own post: %d", code)
	}
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
}

func TestWebLateClientGetsTheState(t *testing.T) {
	r, q := waitingRun(t, context.Background())
	snap := follow(t, r.url).find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	steps := map[string]string{}
	for _, s := range snap["steps"].([]any) {
		s := s.(map[string]any)
		steps[s["name"].(string)] = s["status"].(string)
	}
	if steps["first"] != "passed" || steps["ask"] != "running" {
		t.Errorf("snapshot steps %v", steps)
	}
	reqs := snap["requests"].([]any)
	if len(reqs) != 1 || reqs[0].(map[string]any)["id"] != q["id"] || reqs[0].(map[string]any)["ask"] != "Go on?" {
		t.Errorf("snapshot requests %v", reqs)
	}
	if run := snap["run"].(map[string]any); run["state"] != "running" {
		t.Errorf("snapshot run %v", run)
	}
	r.post(map[string]any{"id": q["id"], "text": "yes"})
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
}

func TestWebCtrlCKeepsTheCheckpoint(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, _ := waitingRun(t, ctx)
	ev := follow(t, r.url)
	ev.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	cancel()
	res := r.exit()
	if res.code == 0 {
		t.Errorf("exit 0 after Ctrl-C")
	}
	done := ev.find(t, "the run's end", runIsDone)["run"].(map[string]any)
	if !strings.Contains(fmt.Sprint(done["resume"]), "looprail run --continue") {
		t.Errorf("the page does not say how to continue: %v", done)
	}
	if !strings.Contains(res.stderr, "stopped; to continue, run:") {
		t.Errorf("stderr %s", res.stderr)
	}
}

func TestWebUsage(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"run", "--web", "--std", "wf.toml"}, "pass --web or --std, not both"},
		{[]string{"run", "--web2", "--web", "wf.toml"}, "pass --web or --web2, not both"},
		{[]string{"run", "--web2", "--std", "wf.toml"}, "pass --web2 or --std, not both"},
		{[]string{"run", "--addr", "8080", "wf.toml"}, "--addr goes with --web or --web2"},
		{[]string{"run", "--web", "--addr", "0.0.0.0:8080", "wf.toml"}, "is not a loopback address"},
		{[]string{"run", "--web2", "--addr", "0.0.0.0:8080", "wf.toml"}, "is not a loopback address"},
	} {
		var stderr bytes.Buffer
		code := Run(context.Background(), c.args, strings.NewReader(""), io.Discard, &stderr)
		if code != 2 || !strings.Contains(stderr.String(), c.want) {
			t.Errorf("%v: exit %d, stderr %q", c.args, code, stderr.String())
		}
	}
}

func TestWebAddr(t *testing.T) {
	for in, want := range map[string]string{"": "127.0.0.1:0", "8080": "127.0.0.1:8080", ":9000": "127.0.0.1:9000", "localhost:7000": "localhost:7000", "[::1]:7000": "[::1]:7000"} {
		if got, err := webAddr(in); err != nil || got != want {
			t.Errorf("webAddr(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"192.168.1.2:80", "example.com:80", "[::]:80"} {
		if _, err := webAddr(in); err == nil {
			t.Errorf("webAddr(%q) took a host that is not loopback", in)
		}
	}
}

// run --web serves the classic page and run --web2 the V2 one; each sends a
// snapshot and shows where the run is.
func TestWebShowsWhereTheRunIs(t *testing.T) {
	for _, c := range []struct{ flag, foot, not string }{
		{"--web", "Served by looprail run --web from", "Served by looprail run --web2"},
		{"--web2", "Served by looprail run --web2 from", "Served by looprail run --web from"},
	} {
		t.Run(c.flag, func(t *testing.T) {
			r, q := waitingRunOn(t, context.Background(), c.flag)
			resp, err := http.Get(r.url)
			if err != nil {
				t.Fatal(err)
			}
			page, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if !bytes.Contains(page, []byte(`class="rundir"`)) || !bytes.Contains(page, []byte(`class="runcheckpoint"`)) {
				t.Errorf("the page has no place for the run folder and checkpoint")
			}
			if !bytes.Contains(page, []byte(c.foot)) || bytes.Contains(page, []byte(c.not)) {
				t.Errorf("the page is not the one %s serves", c.flag)
			}
			snap := follow(t, r.url).find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
			run := snap["run"].(map[string]any)
			dir, _ := run["dir"].(string)
			if !filepath.IsAbs(dir) || filepath.Base(dir) != "run" || run["checkpoint"] != filepath.Join(dir, "checkpoint.json") {
				t.Errorf("snapshot run %v", run)
			}
			r.post(map[string]any{"id": q["id"], "text": "yes"})
			if res := r.exit(); res.code != 0 {
				t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
			}
		})
	}
}

// run --web2's Setup view shows the limits the run resolved, --limit
// first, and the home's kind limits, and the page hears each key's slots.
func TestWeb2SetupShowsTheLimitsTheRunUses(t *testing.T) {
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "waits"

[limits.shell]
max_parallel = 4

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
	r := startWeb(t, context.Background(), "--web2", "--limit", "shell=2", "--kind-limit", "agent=7", "--dir", filepath.Join(t.TempDir(), "run"), wf)
	ev := follow(t, r.url)
	q := ev.findRequest(t, "question")
	resp, err := http.Get(r.url)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, want := range []string{
		`<tr data-limit="shell" data-max="2"><td><code>shell</code></td><td class="lmax">2</td><td class="lsrc">from --limit</td>`,
		`<td class="luse">0</td><td class="lwait">0</td>`,
		`<h3>Kind limits of the home</h3>`, `<tr><td><code>agent</code></td><td>7</td></tr>`,
	} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("the Setup view has no %s", want)
		}
	}
	ev.find(t, "the shell slot's usage", func(m map[string]any) bool {
		l, _ := m["limits"].(map[string]any)
		shell, _ := l["shell"].(map[string]any)
		return shell != nil && shell["max"] == float64(2)
	})
	r.post(map[string]any{"id": q["id"], "text": "yes"})
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
}

func TestWeb2ServesOnTheAddrGiven(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "passes"

[[step.first]]
kind = "shell"
description = "Passes."
run = ["true"]
`)
	r := startWeb(t, context.Background(), "--web2", "--addr", port, "--dir", filepath.Join(t.TempDir(), "run"), wf)
	if want := "http://127.0.0.1:" + port + "/"; !strings.HasPrefix(r.url, want) {
		t.Errorf("served at %s, want %s...", r.url, want)
	}
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
}
