package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func doctor(t *testing.T, path string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"doctor", path}, nil, &out, &errOut)
	return code, out.String(), errOut.String()
}

// agentStep is an agent step, named name, that runs the named agent of the
// same name.
func agentStep(name string) string {
	return fmt.Sprintf("\n[[step.%s]]\nkind = \"agent\"\ndescription = \"Runs %s.\"\nagent = { name = %q }\nbrief = \"brief.md\"\n", name, name, name)
}

func TestDoctor(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	good := agentVector(t, "-models", "small,big")
	child := writeChild(t, t.TempDir(), `
[metadata]
spec_version = "1.0.0"
name = "child"

[inputs.static]
slug = { description = "The slug.", schema = { type = "string" } }
`+agentStep("fix")+namedAgent("fix", good, "big"))
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "d"

[inputs.static]
issue = { description = "The issue.", schema = { type = "integer" } }
`+agentStep("code")+`
[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { name = "review" }
brief = "brief.md"
accept = "ok"

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q
`, child)+namedAgent("code", good, "big")+namedAgent("review", good, "big")), 0o644)
	code, out, errOut := doctor(t, wf)
	for _, want := range []string{"ok    step code: agent code llm[0]: harness ", "ok    step review: agent review llm[0]: harness ", "ok    step run/fix: agent fix llm[0]: harness ", ", model big"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("exit %d, no %q\n%s\n%s", code, want, out, errOut)
		}
	}
}

func TestDoctorFails(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "1.0.0"
name = "d"
`+agentStep("code")+agentStep("ok")+agentStep("missing")+`
[[step.file]]
kind = "decision-model"
description = "Runs file."
decision-model = { name = "triage" }
state = "s"

[step.file.questions.ok]
type = "yes-no"

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-latest"
`+namedAgent("code", agentVector(t, "-models", "small,big"), "huge")+namedAgent("ok", agentVector(t), "")+namedAgent("missing", `["looprail-no-such-harness"]`, "")), 0o644)
	code, out, _ := doctor(t, wf)
	for _, want := range []string{
		"FAIL  step code: agent code: no llm row starts\n",
		"FAIL  agent code: no llm row starts (lifetime step, steps code)\n",
		"FAIL  agent code llm[0] cli.test huge: ",
		"model huge is not offered; the harness offers small, big\n",
		"ok    step ok: agent ok llm[0]: harness ",
		"(its default model)",
		"FAIL  agent missing llm[0] looprail-no-such-harness: not installed\n",
		"FAIL  step file: no llm row has its key: TYPESAFE_API_KEY not set\n",
		"\n3 failed, ",
		"Raw errors and harness logs: looprail doctor --verbose " + wf + "\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output has no %q:\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("exit %d", code)
	}

	os.WriteFile(wf, []byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"d\"\n[[step.x]]\nkind = \"agent\"\ndescription = \"Runs x.\"\n"), 0o644)
	if code, _, errOut := doctor(t, wf); code != 2 || !strings.Contains(errOut, "step.x.agent: an agent step needs agent") {
		t.Errorf("invalid file: exit %d, %s", code, errOut)
	}
}

// A decision model pinned with --set @<name> llm=<row> is checked on that row
// alone.
func TestDoctorChecksThePinnedDecisionRow(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "set")
	wf := filepath.Join(t.TempDir(), "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "1.1.0"
name = "d"

[[step.file]]
kind = "decision-model"
description = "Runs file."
decision-model = { name = "triage" }
state = "s"

[step.file.questions.ok]
type = "yes-no"

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-latest"

[[decision-models.triage.llm]]
provider = "google"
model = "gemini-decision-1"
`), 0o644)
	for _, tt := range []struct {
		pin  string
		code int
		want string
	}{
		{"", 0, "ok    step file: "},
		{"llm=1", 0, "ok    step file: "},
		{"llm=0", 1, "FAIL  step file: no llm row has its key: TYPESAFE_API_KEY not set"},
	} {
		args := []string{"doctor", wf}
		if tt.pin != "" {
			args = []string{"doctor", "--set", "@triage", tt.pin, wf}
		}
		var out, errOut bytes.Buffer
		code := Run(context.Background(), args, nil, &out, &errOut)
		if code != tt.code || !strings.Contains(out.String(), tt.want) {
			t.Errorf("%q: exit %d, no %q\n%s%s", tt.pin, code, tt.want, out.String(), errOut.String())
		}
	}
}

func TestNixToolReports(t *testing.T) {
	for _, tt := range []struct {
		name    string
		present []string
	}{
		{"both present", []string{"nix", "nix-shell"}},
		{"only nix", []string{"nix"}},
		{"both absent", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			for _, tool := range tt.present {
				writeExec(t, filepath.Join(bin, tool))
			}
			t.Setenv("PATH", bin)
			var want []nixToolReport
			for _, tool := range []string{"nix", "nix-shell"} {
				r := nixToolReport{Tool: tool}
				if slices.Contains(tt.present, tool) {
					r.Found, r.Path = true, filepath.Join(bin, tool)
				}
				want = append(want, r)
			}
			if got := nixToolReports(); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func writeExec(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorRowChoice(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "brief.md"), "x")
	wf := filepath.Join(dir, "wf.toml")
	writeFile(t, wf, `
[metadata]
spec_version = "1.0.0"
name = "d"

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"
model = "claude-opus-5-5"

[[agents.coder.llm]]
provider = "codex"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"
`)
	for _, tt := range []struct {
		name, set, fail string
		row             int
		pinned, rows    string
		probed          []string
	}{
		{"row 0 starts", "", "", 0, "claude-opus-5-5", "ok ok", []string{"claude", "codex"}},
		{"a failing row 0 goes on to row 1", "", "claude", 1, "", "FAIL ok", []string{"claude", "codex"}},
		{"--set @coder llm=1 pins another row", "llm=1", "", 1, "", "-:--set @coder llm=1 pins another row ok", []string{"codex"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, err := spec.Load(wf)
			if err != nil {
				t.Fatal(err)
			}
			if tt.set != "" {
				set, err := spec.ParseSet("@coder", tt.set)
				if err == nil {
					err = f.ApplySets(spec.Sets{"@coder": set})
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			// The rows are probed at once, so probed is in no order.
			var mu sync.Mutex
			var probed []string
			rc := rowChecker{probe: func(_ context.Context, _ *namedUse, row spec.LLM, _ *doctorProbe) rowResult {
				mu.Lock()
				probed = append(probed, row.Provider)
				mu.Unlock()
				if row.Provider == tt.fail {
					return rowResult{command: []string{row.Provider}, err: errors.New("model not offered")}
				}
				return rowResult{command: []string{row.Provider}}
			}}
			uses := rc.named(context.Background(), f)
			s := namedReports(uses)[0]
			if !s.OK || s.LLM == nil || *s.LLM != tt.row || s.Pinned != tt.pinned {
				t.Errorf("step %+v", s)
			}
			a := namedAgentReports(uses)[0]
			var rows []string
			for _, l := range a.LLM {
				switch {
				case !l.Checked:
					rows = append(rows, "-:"+l.Note)
				case !*l.OK:
					rows = append(rows, "FAIL")
				default:
					rows = append(rows, "ok")
				}
			}
			if got := strings.Join(rows, " "); got != tt.rows || !a.OK || a.Row == nil || *a.Row != tt.row {
				t.Errorf("agent %+v, rows %s", a, got)
			}
			if slices.Sort(probed); !slices.Equal(probed, tt.probed) {
				t.Errorf("probed %v, want %v", probed, tt.probed)
			}
		})
	}
}

// TestDoctorClaudeAgentACP checks the real Claude adapter answers
// initialize and opens a session. It runs only where claude-agent-acp is
// on PATH, as it is in nix develop.
func TestDoctorClaudeAgentACP(t *testing.T) {
	if _, err := exec.LookPath("claude-agent-acp"); err != nil {
		t.Skip("claude-agent-acp is not on PATH")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "1.0.0"
name = "d"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "code" }
brief = "brief.md"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { name = "review" }
brief = "brief.md"
accept = "ok"
`+namedAgent("code", `["claude-agent-acp"]`, "looprail-no-such-model")+namedAgent("review", `["claude-agent-acp"]`, "sonnet")), 0o644)
	code, out, errOut := doctor(t, wf)
	if code != 1 || !strings.Contains(out, "FAIL  agent code llm[0] claude-agent-acp looprail-no-such-model: claude-agent-acp: ") || !strings.Contains(out, "ok    step review: agent review llm[0]: harness claude-agent-acp, model sonnet") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	t.Logf("%s", out)
}

func TestExplainError(t *testing.T) {
	again := "looprail doctor --verbose wf.toml"
	for _, tt := range []struct {
		name, bin, raw, msg, fix string
	}{
		{"not signed in", "codex-acp", `session/new: {"code":-32000,"message":"Authentication required"}`, "not signed in", "codex login"},
		{"not signed in, by message", "grok", `session/new: {"code":-32603,"message":"Authentication required"}`, "not signed in", "grok login"},
		{"not signed in, bare text", "pi-acp", "pi-acp: session/new: Authentication required", "not signed in", "run pi, then /login"},
		{"not signed in, unknown harness", "/opt/bin/my-acp", `my-acp: session/new: {"code":-32000,"message":"Auth required"}`, "not signed in", "sign in to my-acp"},
		{"goose with no provider", "goose", `session/new: {"code":-32603,"message":"Internal error","data":"Failed to resolve provider and model: Configuration value not found: GOOSE_PROVIDER"}`, "no provider set (GOOSE_PROVIDER is unset)", "goose configure"},
		{"another harness with no provider", "x-acp", "Configuration value not found: X_PROVIDER", "no provider set (X_PROVIDER is unset)", "set X_PROVIDER"},
		{"not on PATH", "pi-acp", "pi-acp is not on PATH", "not installed", ""},
		{"no executable", "nope", `nope: starting nope: exec: "nope": executable file not found in $PATH`, "not installed", ""},
		{"no answer", "codex-acp", "codex-acp: initialize: context deadline exceeded", "no answer within 2m0s", again},
		{"another JSON-RPC error", "claude-agent-acp", `config x=y: {"code":-32602,"message":"Invalid Params"}`, "invalid params", again},
		{"message before code", "claude-agent-acp", `config x=y: {"message":"Invalid Params","code":-32602}`, "invalid params", again},
		{"message before code, not signed in", "codex-acp", `session/new: {"message":"Auth required","code":-32000}`, "not signed in", "codex login"},
		{"nested JSON-RPC error", "x-acp", `x-acp: {"jsonrpc":"2.0","id":3,"error":{"data":null,"code":-32601,"message":"Method not found"}}`, "method not found", again},
		{"other JSON", "x-acp", `x-acp: session/new: {"reason":"boom"}`, "x-acp: session/new", again},
		{"no JSON-RPC error", "codex-acp", "codex-acp: model huge is not offered; the harness offers small, big", "codex-acp: model huge is not offered; the harness offers small, big", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if msg, fix := explainError(tt.bin, tt.raw, again); msg != tt.msg || fix != tt.fix {
				t.Errorf("got %q, %q; want %q, %q", msg, fix, tt.msg, tt.fix)
			}
		})
	}
}

// TestDoctorPiped checks piped output: ASCII, a short error with its fix and
// none of the harness's log, which --verbose shows under its probe with the
// raw error. --verbose leaves --json's stdout as it is.
func TestDoctorPiped(t *testing.T) {
	// An empty PATH keeps the harnesses installed here out of the report:
	// their live model lists can change between the runs it compares.
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "brief.md"), "x")
	wf := filepath.Join(dir, "wf.toml")
	writeFile(t, wf, `
[metadata]
spec_version = "1.0.0"
name = "d"
`+agentStep("code")+namedAgent("code", agentVector(t, "-auth-required"), ""))
	run := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := Run(context.Background(), append([]string{"doctor"}, append(args, wf)...), nil, &out, &errOut)
		return code, out.String(), errOut.String()
	}

	code, out, errOut := run()
	if code != 1 || !strings.Contains(out, "FAIL  agent code llm[0] cli.test: not signed in; fix: sign in to cli.test\n") {
		t.Errorf("exit %d\n%s", code, out)
	}
	for _, not := range []string{`{"code"`, "fake agent: started", "\x1b"} {
		if strings.Contains(out+errOut, not) {
			t.Errorf("output has %q:\n%s\n%s", not, out, errOut)
		}
	}
	for i, r := range out {
		if r > 127 {
			t.Fatalf("output is not ASCII at %d:\n%s", i, out)
		}
	}

	code, out, _ = run("--verbose")
	if code != 1 || !strings.Contains(out, "\n      log   fake agent: started\n") || !strings.Contains(out, "\n      raw   ") || !strings.Contains(out, `{"code":-32000`) || strings.Contains(out, "Raw errors and harness logs") {
		t.Errorf("--verbose: exit %d\n%s", code, out)
	}

	_, plain, _ := run("--json")
	code, verbose, errOut := run("--json", "--verbose")
	if code != 1 || plain != verbose || !strings.Contains(errOut, "agent code llm[0]:\n  fake agent: started\n") {
		t.Errorf("--json --verbose: exit %d\n%s\n%s\nwant stdout\n%s", code, verbose, errOut, plain)
	}
}

// doctorTestLines are an agent's line, which sums up its row's, the row,
// whose probe waits for release, and a harness offering ten models.
func doctorTestLines(release chan struct{}) ([]*doctorLine, *doctorProbe) {
	p := newProbe("row", func(context.Context, *doctorProbe) { <-release })
	failed := func() doctorResult {
		return doctorResult{state: doctorFailed, detail: "model huge is not offered; the harness offers small, big, bigger and the biggest", fix: "looprail doctor --verbose"}
	}
	var models []modelReport
	for i := range 10 {
		models = append(models, modelReport{ID: fmt.Sprintf("m%d", i)})
	}
	h := harnessLines([]*harnessCheck{{report: harnessReport{Command: []string{"x-acp"}, Found: true, OK: true, Name: "x", Version: "1", Models: models, DefaultModel: "m0"}}}, "looprail doctor --verbose", false)
	return append([]*doctorLine{
		{name: "agent a", probes: []*doctorProbe{p}, waiting: "waiting for its rows", sums: true, resolve: failed},
		{indent: 2, name: "llm[0] x", flat: "agent a llm[0] x", probes: []*doctorProbe{p}, resolve: failed},
	}, h...), p
}

var ansiCode = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// TestDoctorLiveView feeds the live view a fake screen 40 columns wide: each
// frame moves up over the last and redraws each line cut to the width, and
// finish redraws the whole checklist uncut, its summary counting the broken
// row once and the harness's line naming its first 8 models.
func TestDoctorLiveView(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	release := make(chan struct{})
	lines, _ := doctorTestLines(release)
	var out bytes.Buffer
	v := &doctorView{w: &out, again: "looprail doctor --verbose", subject: "wf.toml", lines: lines}
	if v.fitScreen(40, 24); !v.live || v.width != 40 {
		t.Fatalf("not live on 40x24")
	}
	v.run = startProbes(context.Background(), lines[0].probes)
	rows := 2 + len(lines)
	frame := func(up string) string {
		t.Helper()
		out.Reset()
		v.frame()
		got, ok := strings.CutPrefix(out.String(), up)
		if !ok || strings.HasPrefix(got, "\x1b[") && !strings.HasPrefix(got, "\x1b[2K") || v.drawn != rows {
			t.Fatalf("frame does not start with %q, or drew %d rows, not %d: %q", up, v.drawn, rows, out.String())
		}
		drawn := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if len(drawn) != rows {
			t.Fatalf("frame has %d rows, want %d: %q", len(drawn), rows, got)
		}
		for _, row := range drawn {
			if !strings.HasPrefix(row, "\x1b[2K") {
				t.Errorf("row does not clear the line: %q", row)
			}
			if n := utf8.RuneCountInString(ansiCode.ReplaceAllString(row, "")); n > 39 {
				t.Errorf("row is %d wide on a screen of 40: %q", n, row)
			}
		}
		return ansiCode.ReplaceAllString(got, "")
	}

	got := frame("")
	for _, want := range []string{"waiting for its rows…", "starting…", "✓ x-acp"} {
		if !strings.Contains(got, want) {
			t.Errorf("first frame has no %q:\n%s", want, got)
		}
	}
	frame(fmt.Sprintf("\x1b[%dF", rows))
	close(release)
	<-v.run.all
	if got := frame(fmt.Sprintf("\x1b[%dF", rows)); !strings.Contains(got, "✗ llm[0] x") || strings.Contains(got, "the biggest") {
		t.Errorf("a resolved line is not cut to the width:\n%s", got)
	}

	out.Reset()
	v.finish(nil)
	got, ok := strings.CutPrefix(out.String(), fmt.Sprintf("\x1b[%dF\x1b[J", rows))
	got = ansiCode.ReplaceAllString(got, "")
	for _, want := range []string{"✗ agent a", "the biggest → looprail doctor --verbose", "models m0, m1, m2, m3, m4, m5, m6, m7 and 2 more, default m0", "✗ 1 failed · 1 ok", "Raw errors and harness logs: looprail doctor --verbose\n"} {
		if !ok || !strings.Contains(got, want) {
			t.Errorf("finish has no %q after moving up %d rows:\n%q", want, rows, out.String())
		}
	}
}

// TestDoctorViewFallback checks the view stays plain on a screen too short
// for the frame, too narrow or under NO_COLOR, and that the plain view
// lists every model of a harness.
func TestDoctorViewFallback(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	release := make(chan struct{})
	close(release)
	lines, p := doctorTestLines(release)
	for _, tt := range []struct {
		name       string
		noColor    string
		cols, rows int
		live       bool
	}{
		{"fits", "", 80, len(lines) + 4, true},
		{"too short", "", 80, len(lines) + 3, false},
		{"too narrow", "", 20, 100, false},
		{"no terminal", "", 0, 0, false},
		{"NO_COLOR", "1", 80, 100, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", tt.noColor)
			v := &doctorView{lines: lines}
			if v.fitScreen(tt.cols, tt.rows); v.live != tt.live {
				t.Errorf("live %v, want %v", v.live, tt.live)
			}
		})
	}

	var out bytes.Buffer
	v := &doctorView{w: &out, again: "looprail doctor --verbose", subject: "wf.toml", lines: lines}
	run := startProbes(context.Background(), []*doctorProbe{p})
	v.follow(run)
	v.finish(nil)
	for _, want := range []string{"FAIL  agent a llm[0] x: model huge", "ok    x-acp: x 1, models m0, m1, m2, m3, m4, m5, m6, m7, m8, m9, default m0\n", "\n1 failed, 1 ok; "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("plain view has no %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "more") {
		t.Errorf("plain view cuts the models:\n%s", out.String())
	}
}
