package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
)

// fakePath makes PATH a fresh directory holding claude-agent-acp, a script
// that starts the fake agent with flags, and nothing else, so doctor finds
// no real harness.
func fakePath(t *testing.T, flags ...string) string {
	t.Helper()
	dir := t.TempDir()
	fakeHarness(t, dir, "claude-agent-acp", flags...)
	t.Setenv("PATH", dir)
	return dir
}

// fakeHarness writes name into dir: a script that starts the fake agent
// with flags, whatever arguments it is given.
func fakeHarness(t *testing.T, dir, name string, flags ...string) {
	t.Helper()
	var words []string
	for _, a := range acptest.Command(t, "TestFakeAgent", flags...) {
		words = append(words, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
	}
	script := "#!/bin/sh\nexec " + strings.Join(words, " ") + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func doctorJSON(t *testing.T, args ...string) (int, map[string]any) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(context.Background(), append([]string{"doctor", "--json"}, args...), nil, &out, &errOut)
	var r map[string]any
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("exit %d, stdout is not JSON: %v\n%s\nstderr: %s", code, err, out.String(), errOut.String())
	}
	return code, r
}

// wantKeys fails unless m holds exactly the required keys, and of the
// optional ones only those.
func wantKeys(t *testing.T, what string, m map[string]any, required, optional []string) {
	t.Helper()
	for _, k := range required {
		if _, ok := m[k]; !ok {
			t.Errorf("%s has no %q: %v", what, k, m)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !slices.Contains(required, k) && !slices.Contains(optional, k) {
			t.Errorf("%s has the undocumented field %q", what, k)
		}
	}
}

var (
	reportKeys   = []string{"version", "ok", "exit", "harnesses", "steps", "named_agents", "providers", "nix"}
	harnessKeys  = []string{"command", "found", "ok", "models"}
	harnessOpt   = []string{"path", "error", "name", "version", "default_model"}
	stepKeys     = []string{"step", "kind", "model", "env", "ok"}
	stepOpt      = []string{"description", "agent", "llm", "command", "provider", "pinned", "error"}
	agentKeys    = []string{"name", "lifetime", "steps", "llm", "ok"}
	agentOpt     = []string{"row", "error"}
	llmKeys      = []string{"index", "model", "checked"}
	llmOpt       = []string{"provider", "pinned", "endpoint", "auth_env", "command", "config", "ok", "error", "note"}
	providerKeys = []string{"name", "implemented"}
)

func checkShape(t *testing.T, r map[string]any) {
	t.Helper()
	wantKeys(t, "the report", r, reportKeys, []string{"loop"})
	for _, h := range r["harnesses"].([]any) {
		wantKeys(t, "a harness", h.(map[string]any), harnessKeys, harnessOpt)
		for _, m := range h.(map[string]any)["models"].([]any) {
			wantKeys(t, "a model", m.(map[string]any), []string{"id"}, []string{"name"})
		}
	}
	for _, s := range r["steps"].([]any) {
		wantKeys(t, "a step", s.(map[string]any), stepKeys, stepOpt)
	}
	for _, a := range r["named_agents"].([]any) {
		wantKeys(t, "a named agent", a.(map[string]any), agentKeys, agentOpt)
		for _, l := range a.(map[string]any)["llm"].([]any) {
			row := l.(map[string]any)
			wantKeys(t, "an llm row", row, llmKeys, llmOpt)
			if _, has := row["ok"]; has != (row["checked"] == true) {
				t.Errorf("an llm row has ok only when it was checked: %v", row)
			}
		}
	}
	for _, p := range r["providers"].([]any) {
		wantKeys(t, "a provider", p.(map[string]any), providerKeys, []string{"note"})
	}
	for _, n := range r["nix"].([]any) {
		wantKeys(t, "a nix tool", n.(map[string]any), []string{"tool", "found"}, []string{"path"})
	}
}

func byField(list any, field, value string) map[string]any {
	for _, e := range list.([]any) {
		if m := e.(map[string]any); m[field] == value {
			return m
		}
	}
	return nil
}

func TestDoctorJSONGlobal(t *testing.T) {
	fakePath(t, "-models", "small,big")
	code, r := doctorJSON(t)
	checkShape(t, r)
	if code != 0 || r["ok"] != true || r["exit"] != 0.0 || r["version"] != "dev" || r["loop"] != nil {
		t.Errorf("exit %d: %v", code, r)
	}
	if steps := r["steps"].([]any); len(steps) != 0 {
		t.Errorf("steps with no looprail: %v", steps)
	}
	hs := r["harnesses"].([]any)
	if len(hs) != len(harness.Recipes()) {
		t.Fatalf("harnesses %v", hs)
	}
	claude, codex := hs[0].(map[string]any), hs[1].(map[string]any)
	if claude["found"] != true || claude["ok"] != true || claude["name"] != "fake" || claude["version"] != "1" || claude["default_model"] != "small" || !strings.HasSuffix(claude["path"].(string), "/claude-agent-acp") {
		t.Errorf("claude-agent-acp %v", claude)
	}
	if models := fmt.Sprint(claude["models"]); models != "[map[id:small name:small] map[id:big name:big]]" {
		t.Errorf("models %s", models)
	}
	if codex["found"] != false || codex["ok"] != false || codex["error"] != "codex-acp is not on PATH" || len(codex["models"].([]any)) != 0 {
		t.Errorf("codex-acp %v", codex)
	}
	if p := byField(r["providers"], "name", "jev"); p == nil || p["implemented"] != false {
		t.Errorf("providers %v", r["providers"])
	}

	// doctor_test.go never runs doctor with no looprail, so it asserts none
	// of these lines: its jev line is the step's FAIL line, not this
	// provider line of the global report.
	var out bytes.Buffer
	if code := Run(context.Background(), []string{"doctor"}, nil, &out, &bytes.Buffer{}); code != 0 ||
		!strings.Contains(out.String(), "ok    claude-agent-acp: fake 1, models small, big, default small") ||
		!strings.Contains(out.String(), "-     codex-acp: codex-acp is not on PATH") ||
		!strings.Contains(out.String(), "-     decision-model provider jev is not implemented") {
		t.Errorf("doctor with no looprail: exit %d\n%s", code, out.String())
	}
}

func TestDoctorReportsNixTools(t *testing.T) {
	for _, tools := range []struct {
		name    string
		present []string
		absent  []string
	}{
		{"both present", []string{"nix", "nix-shell"}, nil},
		{"only nix", []string{"nix"}, []string{"nix-shell"}},
		{"both absent", nil, []string{"nix", "nix-shell"}},
	} {
		t.Run(tools.name, func(t *testing.T) {
			bin := fakePath(t)
			for _, tool := range tools.present {
				writeExec(t, filepath.Join(bin, tool))
			}
			code, r := doctorJSON(t)
			checkShape(t, r)
			if code != 0 || r["ok"] != true {
				t.Errorf("exit %d: %v", code, r)
			}
			if got := len(r["nix"].([]any)); got != 2 {
				t.Errorf("nix lists %d tools: %v", got, r["nix"])
			}

			var out, errOut bytes.Buffer
			if code := Run(context.Background(), []string{"doctor"}, nil, &out, &errOut); code != 0 {
				t.Errorf("exit %d\n%s\n%s", code, out.String(), errOut.String())
			}
			for _, tool := range tools.present {
				path := filepath.Join(bin, tool)
				if n := byField(r["nix"], "tool", tool); n == nil || n["found"] != true || n["path"] != path {
					t.Errorf("%s: %v", tool, n)
				}
				if want := "ok    " + tool + ": " + path + "\n"; !strings.Contains(out.String(), want) {
					t.Errorf("no %q in\n%s", want, out.String())
				}
			}
			for _, tool := range tools.absent {
				if n := byField(r["nix"], "tool", tool); n == nil || n["found"] != false || n["path"] != nil {
					t.Errorf("%s: %v", tool, n)
				}
				if want := "-     " + tool + ": " + tool + " is not on PATH\n"; !strings.Contains(out.String(), want) {
					t.Errorf("no %q in\n%s", want, out.String())
				}
			}
		})
	}
}

func TestDoctorJSONEmptyPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	code, r := doctorJSON(t)
	checkShape(t, r)
	if code != 0 || r["ok"] != true {
		t.Errorf("exit %d with nothing installed: %v", code, r)
	}
	hs := r["harnesses"].([]any)
	want := map[string][]string{
		"claude": {"claude-agent-acp"}, "codex": {"codex-acp"}, "grok": {"grok", "agent", "stdio"},
		"goose": {"goose", "acp"}, "pi": {"pi-acp"},
	}
	if len(hs) != len(want) {
		t.Fatalf("harnesses %v, want the five recipes", hs)
	}
	for i, rec := range harness.Recipes() {
		h := hs[i].(map[string]any)
		if fmt.Sprint(h["command"]) != fmt.Sprint(want[rec.Provider]) {
			t.Errorf("%s: command %v, want %v", rec.Provider, h["command"], want[rec.Provider])
		}
		if h["found"] != false || h["ok"] != false || h["path"] != nil || h["error"] != want[rec.Provider][0]+" is not on PATH" {
			t.Errorf("%s: %v", rec.Provider, h)
		}
	}
}

func TestDoctorJSONEachRecipe(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"codex-acp", "grok", "goose", "pi-acp"} {
		fakeHarness(t, dir, name, "-models", "small")
	}
	t.Setenv("PATH", dir)
	code, r := doctorJSON(t)
	checkShape(t, r)
	if code != 0 {
		t.Errorf("exit %d: %v", code, r)
	}
	for i, h := range r["harnesses"].([]any) {
		h := h.(map[string]any)
		cmd := harness.Recipes()[i].Command
		if cmd[0] == "claude-agent-acp" {
			continue
		}
		if h["found"] != true || h["ok"] != true || h["name"] != "fake" || h["default_model"] != "small" || !strings.HasSuffix(h["path"].(string), "/"+cmd[0]) {
			t.Errorf("%s: %v", strings.Join(cmd, " "), h)
		}
	}
}

func TestDoctorJSONLooprailHarnesses(t *testing.T) {
	fakePath(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "d"

[harnesses.mine]
command = %s

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = ["claude-agent-acp"] }
brief = "brief.md"
`, agentVector(t, "-models", "only"))), 0o644)
	_, r := doctorJSON(t, wf)
	checkShape(t, r)
	hs := r["harnesses"].([]any)
	known := len(harness.Recipes())
	if len(hs) != known+1 {
		t.Fatalf("harnesses: the built-in recipes, then [harnesses.mine]: %v", hs)
	}
	if mine := hs[known].(map[string]any); mine["ok"] != true || mine["default_model"] != "only" {
		t.Errorf("[harnesses.mine] %v", mine)
	}
}

func TestDoctorJSONGlobalFails(t *testing.T) {
	dir := fakePath(t)
	os.WriteFile(filepath.Join(dir, "codex-acp"), []byte("#!/bin/sh\nexit 3\n"), 0o755)
	code, r := doctorJSON(t)
	checkShape(t, r)
	codex := r["harnesses"].([]any)[1].(map[string]any)
	if code != 1 || r["ok"] != false || codex["found"] != true || codex["ok"] != false || codex["error"] == nil {
		t.Errorf("exit %d: %v", code, r)
	}
	if claude := r["harnesses"].([]any)[0].(map[string]any); claude["ok"] != true || len(claude["models"].([]any)) != 0 || claude["default_model"] != nil {
		t.Errorf("a harness with no model option: %v", claude)
	}
}

func TestDoctorJSONLooprail(t *testing.T) {
	fakePath(t, "-models", "small,big")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	good := agentVector(t, "-models", "small,big")
	child := writeChild(t, t.TempDir(), fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "child"

[inputs.static]
slug = { type = "string", description = "The slug." }

[[step.fix]]
kind = "agent"
description = "Runs fix."
agent = { command = %s, model = "big" }
brief = "brief.md"
`, good))
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "d"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = ["claude-agent-acp"], model = "huge" }
brief = "brief.md"
env = { FAKE_RELAY = "x", B = "" }

[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { command = %s }
brief = "brief.md"
accept = "ok"

[[step.file]]
kind = "decision-model"
description = "Runs file."
decision-model = { name = "triage" }
state = "s"

[step.file.questions.ok]
type = "yes-no"

[[decision-models.triage.llm]]
provider = "jev"

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q

[[step.run.override]]
match = { slug = "x" }
agent = { command = %s, model = "small" }
`, good, child, good)), 0o644)

	code, r := doctorJSON(t, wf)
	checkShape(t, r)
	if code != 1 || r["ok"] != false || r["exit"] != 1.0 || r["loop"] != wf {
		t.Errorf("exit %d: %v", code, r)
	}
	codeStep := byField(r["steps"], "step", "code")
	if codeStep == nil || codeStep["ok"] != false || codeStep["kind"] != "agent" || codeStep["model"] != "huge" ||
		fmt.Sprint(codeStep["env"]) != "[B FAKE_RELAY]" || fmt.Sprint(codeStep["command"]) != "[claude-agent-acp]" ||
		!strings.Contains(codeStep["error"].(string), "model huge is not offered; the harness offers small, big") {
		t.Errorf("code %v", codeStep)
	}
	for name, kind := range map[string]string{"review": "agent-gate", "run/fix": "agent", "step.run.override[0]": "override"} {
		if s := byField(r["steps"], "step", name); s == nil || s["ok"] != true || s["kind"] != kind || s["error"] != nil {
			t.Errorf("%s %v", name, s)
		}
	}
	if s := byField(r["steps"], "step", "review"); s["model"] != "" || len(s["env"].([]any)) != 0 {
		t.Errorf("review %v", s)
	}
	if s := byField(r["steps"], "step", "file"); s == nil || s["ok"] != false || s["provider"] != "jev" || s["kind"] != "decision-model" || !strings.Contains(s["error"].(string), "is not implemented") {
		t.Errorf("file %v", s)
	}
	for name, desc := range map[string]any{"code": "Runs code.", "run/fix": "Runs fix.", "file": "Runs file.", "step.run.override[0]": nil} {
		if s := byField(r["steps"], "step", name); s["description"] != desc {
			t.Errorf("%s description %v, want %v", name, s["description"], desc)
		}
	}
	hs := r["harnesses"].([]any)
	known := len(harness.Recipes())
	if len(hs) != known+1 || fmt.Sprint(hs[known].(map[string]any)["command"]) != fmt.Sprint(acptest.Command(t, "TestFakeAgent", "-models", "small,big")) {
		t.Errorf("harnesses: the built-in recipes, then the one the looprail names: %v", hs)
	}

	code, r = doctorJSON(t, "--set", "code", "model=big", "--set", "code", "env.RELAY=http://relay-secret", wf)
	if s := byField(r["steps"], "step", "code"); s["ok"] != true || s["model"] != "big" || fmt.Sprint(s["env"]) != "[B FAKE_RELAY RELAY]" {
		t.Errorf("--set code model=big,env.RELAY: %v", s)
	}
	if code != 1 {
		t.Errorf("exit %d with the decision-model step still failing", code)
	}
	if b, _ := json.Marshal(r); strings.Contains(string(b), "relay-secret") {
		t.Errorf("doctor printed an env value: %s", b)
	}

	var errOut strings.Builder
	if code := Run(context.Background(), []string{"doctor", "--set", "code", "env.PATH=/x", wf}, strings.NewReader(""), io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), "--set code env.PATH: PATH is reserved") {
		t.Errorf("doctor with a reserved name: exit %d, stderr %s", code, errOut.String())
	}
}

func TestDoctorUsage(t *testing.T) {
	for _, args := range [][]string{{"a.toml", "b.toml"}, {"--set", "code", "model=x"}, {"--set", "code"}} {
		var errOut bytes.Buffer
		if code := Run(context.Background(), append([]string{"doctor"}, args...), nil, &bytes.Buffer{}, &errOut); code != 2 || errOut.Len() == 0 {
			t.Errorf("%q: exit %d, %s", args, code, errOut.String())
		}
	}
}

// countingHarness writes a harness script into dir that appends a line to
// a log each time it starts, then runs the fake agent with flags. It
// returns the script's command, as TOML, and the log's path.
func countingHarness(t *testing.T, dir, name string, flags ...string) (string, string) {
	t.Helper()
	log := filepath.Join(dir, name+".log")
	var words []string
	for _, a := range acptest.Command(t, "TestFakeAgent", flags...) {
		words = append(words, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
	}
	path := filepath.Join(dir, name)
	script := fmt.Sprintf("#!/bin/sh\necho start >> '%s'\nexec %s\n", log, strings.Join(words, " "))
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("[%q]", path), log
}

func starts(t *testing.T, log string) int {
	t.Helper()
	data, _ := os.ReadFile(log)
	return strings.Count(string(data), "start")
}

// serveModels answers GET <path>/models with the ids, and records the
// Authorization header it was sent.
func serveModels(t *testing.T, ids ...string) (*httptest.Server, *[]string) {
	t.Helper()
	var auth []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/models" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		var data []string
		for _, id := range ids {
			data = append(data, fmt.Sprintf(`{"id":%q,"object":"model","created":0,"owned_by":"x"}`, id))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"object":"list","data":[%s]}`, strings.Join(data, ","))
	}))
	t.Cleanup(srv.Close)
	return srv, &auth
}

func TestDoctorJSONNamedAgents(t *testing.T) {
	fakePath(t)
	bin := t.TempDir()
	claude, claudeLog := countingHarness(t, bin, "claude", "-models", "default,opus")
	codex, codexLog := countingHarness(t, bin, "codex", "-models", "small")
	srv, auth := serveModels(t, "vendor/listed")
	t.Setenv("OPENROUTER_API_KEY", "sk-test")
	child := writeChild(t, t.TempDir(), fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "child"

[inputs.static]
slug = { type = "string", description = "The slug." }

[harnesses.claude]
command = %s

[harnesses.codex]
command = %s

[[step.fix]]
kind = "agent"
description = "Runs fix."
agent = { name = "coder" }
brief = "brief.md"
`, claude, codex))
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "brief.md"), "x")
	wf := filepath.Join(dir, "wf.toml")
	text := fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "d"

[harnesses.claude]
command = %s

[harnesses.codex]
command = %s

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"
model = "claude-opus-5-5"

[[agents.coder.llm]]
provider = "codex"

[agents.router]
lifetime = "step"

[[agents.router.llm]]
provider = "openrouter"
model = "vendor/unlisted"
endpoint = %q

[[agents.router.llm]]
provider = "openrouter"
model = "vendor/listed"
endpoint = %q

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { name = "coder" }
brief = "brief.md"
accept = "ok"

[[step.route]]
kind = "agent"
description = "Runs route."
agent = { name = "router" }
brief = "brief.md"

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q

[[step.run.override]]
match = { slug = "x" }
agent = { name = "router" }
`, claude, codex, srv.URL+"/api/v1", srv.URL+"/api/v1", child)
	writeFile(t, wf, text)

	code, r := doctorJSON(t, wf)
	checkShape(t, r)
	if code != 0 || r["ok"] != true {
		t.Fatalf("exit %d: %v", code, r)
	}
	agents := r["named_agents"].([]any)
	if len(agents) != 2 {
		t.Fatalf("named_agents %v", agents)
	}
	coder, router := byField(agents, "name", "coder"), byField(agents, "name", "router")
	if coder["lifetime"] != "step" || fmt.Sprint(coder["steps"]) != "[code review run/fix]" || coder["ok"] != true || coder["row"] != 0.0 {
		t.Errorf("coder %v", coder)
	}
	rows := coder["llm"].([]any)
	first, second := rows[0].(map[string]any), rows[1].(map[string]any)
	if first["index"] != 0.0 || first["provider"] != "claude" || first["model"] != "claude-opus-5-5" || first["pinned"] != "claude-opus-5-5" ||
		first["checked"] != true || first["ok"] != true || !strings.HasSuffix(fmt.Sprint(first["command"]), "/claude]") {
		t.Errorf("coder llm[0] %v", first)
	}
	if second["provider"] != "codex" || second["model"] != "" || second["checked"] != true || second["ok"] != true {
		t.Errorf("coder llm[1] %v", second)
	}
	if n, m := starts(t, claudeLog), starts(t, codexLog); n != 2 || m != 2 {
		t.Errorf("claude started %d times, codex %d: want each row checked once across the steps and the child, and each harness once more for the harnesses list", n, m)
	}
	for _, name := range []string{"code", "review", "run/fix"} {
		if s := byField(r["steps"], "step", name); s == nil || s["agent"] != "coder" || s["llm"] != 0.0 || s["ok"] != true || s["model"] != "claude-opus-5-5" {
			t.Errorf("%s %v", name, s)
		}
	}
	rrows := router["llm"].([]any)
	unlisted, listed := rrows[0].(map[string]any), rrows[1].(map[string]any)
	if unlisted["ok"] != false || !strings.Contains(fmt.Sprint(unlisted["error"]), "openrouter: provider openrouter does not list the model vendor/unlisted") {
		t.Errorf("router llm[0] %v", unlisted)
	}
	if listed["ok"] != true || listed["endpoint"] != srv.URL+"/api/v1" || listed["command"] != nil || router["row"] != 1.0 || router["ok"] != true {
		t.Errorf("router %v", router)
	}
	if fmt.Sprint(*auth) != "[Bearer sk-test Bearer sk-test]" {
		t.Errorf("the model list was asked with %v", *auth)
	}
	if s := byField(r["steps"], "step", "route"); s["llm"] != 1.0 || s["provider"] != "openrouter" || s["command"] != nil {
		t.Errorf("route %v", s)
	}
	if s := byField(r["steps"], "step", "step.run.override[0]"); s == nil || s["kind"] != "override" || s["agent"] != "router" || s["ok"] != true {
		t.Errorf("an override naming an agent: %v", s)
	}
	if steps := fmt.Sprint(router["steps"]); steps != "[route step.run.override[0]]" {
		t.Errorf("router steps %s", steps)
	}

	coderLine := "ok    agent coder (lifetime step, steps code, review, run/fix): "
	var out bytes.Buffer
	if code := Run(context.Background(), []string{"doctor", wf}, nil, &out, &bytes.Buffer{}); code != 0 ||
		!strings.Contains(out.String(), "ok    code: agent coder llm[0]: harness ") || !strings.Contains(out.String(), ", model claude-opus-5-5 (alias opus)") ||
		!strings.Contains(out.String(), coderLine+"llm[0] ok; llm[1] ok\n") {
		t.Errorf("exit %d\n%s", code, out.String())
	}

	_, r = doctorJSON(t, "--set", "@coder", "llm=1", wf)
	coder = byField(r["named_agents"], "name", "coder")
	first = coder["llm"].([]any)[0].(map[string]any)
	if _, has := first["ok"]; has || coder["row"] != 1.0 || first["checked"] != false || first["error"] != nil || first["note"] != "--set @coder llm=1 pins another row" {
		t.Errorf("--set @coder llm=1: %v", coder)
	}
	if s := byField(r["steps"], "step", "code"); s["llm"] != 1.0 || s["model"] != "" {
		t.Errorf("--set @coder llm=1: code %v", s)
	}

	writeFile(t, wf, strings.Replace(text, `model = "claude-opus-5-5"`, `model = "sonnet"`, 1))
	out.Reset()
	if code := Run(context.Background(), []string{"doctor", wf}, nil, &out, &bytes.Buffer{}); code != 0 ||
		!strings.Contains(out.String(), "ok    code: agent coder llm[1]: harness ") ||
		!strings.Contains(out.String(), coderLine+"llm[0] FAIL: ") || !strings.Contains(out.String(), "; llm[1] ok\n") {
		t.Errorf("a row that does not start goes on to the next: exit %d\n%s", code, out.String())
	}

	t.Setenv("OPENROUTER_API_KEY", "")
	code, r = doctorJSON(t, wf)
	router = byField(r["named_agents"], "name", "router")
	if code != 1 || router["ok"] != false || !strings.Contains(fmt.Sprint(router["error"]), "auth_env OPENROUTER_API_KEY is not set") {
		t.Errorf("no key: exit %d, %v", code, router)
	}
	if s := byField(r["steps"], "step", "route"); s["ok"] != false || s["agent"] != "router" {
		t.Errorf("no key: route %v", s)
	}
}
