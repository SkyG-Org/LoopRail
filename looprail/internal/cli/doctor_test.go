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

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func doctor(t *testing.T, path string) (int, string, string) {
	t.Helper()
	t.Setenv("COLUMNS", "1000")
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"doctor", path}, nil, &out, &errOut)
	return code, out.String(), errOut.String()
}

// hasCheck says whether doctor's plain output has a check line with the
// plain marker mark, the name and a detail that starts with detail.
func hasCheck(out, mark, name, detail string) bool {
	return regexp.MustCompile(`(?m)^ +` + regexp.QuoteMeta(mark) + ` +` + regexp.QuoteMeta(name) + `  +` + regexp.QuoteMeta(detail)).MatchString(out)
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
	for _, step := range []string{"code", "review", "run/fix"} {
		agent := step[strings.LastIndex(step, "/")+1:]
		if code != 0 || !hasCheck(out, "ok", "step "+step, "agent "+agent+" llm[0]: harness ") {
			t.Fatalf("exit %d, no check of step %s\n%s\n%s", code, step, out, errOut)
		}
	}
	if !strings.Contains(out, ", model big") {
		t.Errorf("no model:\n%s", out)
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
	for _, want := range [][3]string{
		{"FAIL", "step code", "agent code: no llm row starts\n"},
		{"FAIL", "agent code", "no llm row starts (lifetime step, steps code)\n"},
		{"FAIL", "llm[0] cli.test huge", ""},
		{"ok", "step ok", "agent ok llm[0]: harness "},
		{"FAIL", "llm[0] looprail-no-such-harness", "not installed\n"},
		{"FAIL", "step file", "no llm row has its key: TYPESAFE_API_KEY not set\n"},
	} {
		if !hasCheck(out, want[0], want[1], want[2]) {
			t.Errorf("doctor output has no check %q:\n%s", want, out)
		}
	}
	for _, want := range []string{
		"model huge is not offered; the harness offers small, big\n",
		"(its default model)",
		"\n\nAgents\n",
		"\n\nSteps\n",
		"\n\nSetup\n",
		"\n3 failed, ",
		"-> looprail doctor --verbose " + wf + "  shows the raw errors",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output has no %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Errorf("piped output has an escape:\n%q", out)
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
	t.Setenv("COLUMNS", "1000")
	for _, tt := range []struct {
		pin, mark, want string
		code            int
	}{
		{"", "ok", "decision-model ", 0},
		{"llm=1", "ok", "decision-model ", 0},
		{"llm=0", "FAIL", "no llm row has its key: TYPESAFE_API_KEY not set", 1},
	} {
		args := []string{"doctor", wf}
		if tt.pin != "" {
			args = []string{"doctor", "--set", "@triage", tt.pin, wf}
		}
		var out, errOut bytes.Buffer
		code := Run(context.Background(), args, nil, &out, &errOut)
		if code != tt.code || !hasCheck(out.String(), tt.mark, "step file", tt.want) {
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
	if code != 1 || !hasCheck(out, "FAIL", "llm[0] claude-agent-acp looprail-no-such-model", "claude-agent-acp: ") || !hasCheck(out, "ok", "step review", "agent review llm[0]: harness claude-agent-acp, model sonnet") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	t.Logf("%s", out)
}

func TestExplainError(t *testing.T) {
	again := "looprail doctor --verbose wf.toml"
	auth := func(raw string) error {
		return fmt.Errorf("session/new: %w", &harness.AuthRequiredError{Err: errors.New(raw)})
	}
	for _, tt := range []struct {
		name string
		cmd  []string
		err  error
		msg  string
		fix  string
	}{
		{"not signed in", []string{"codex-acp"}, auth(`{"code":-32000,"message":"Authentication required"}`), "not signed in", "looprail login codex"},
		{"not signed in, a provider", []string{"grok", "agent", "stdio"}, auth("Authentication required"), "not signed in", "looprail login grok"},
		{"not signed in, another command", []string{"/opt/bin/my acp", "--flag"}, auth(`{"code":-32000,"message":"Auth required"}`), "not signed in", "looprail login -- '/opt/bin/my acp' --flag"},
		{"the text alone is no sign-in", []string{"x-acp"}, errors.New(`session/new: {"code":-32603,"message":"Authentication required"}`), "authentication required", again},
		{"goose with no provider", []string{"goose"}, errors.New(`session/new: {"code":-32603,"message":"Internal error","data":"Failed to resolve provider and model: Configuration value not found: GOOSE_PROVIDER"}`), "no provider set (GOOSE_PROVIDER is unset)", "goose configure"},
		{"another harness with no provider", []string{"x-acp"}, errors.New("Configuration value not found: X_PROVIDER"), "no provider set (X_PROVIDER is unset)", "set X_PROVIDER"},
		{"not on PATH", []string{"pi-acp"}, errors.New("pi-acp is not on PATH"), "not installed", ""},
		{"no executable", []string{"nope"}, errors.New(`nope: starting nope: exec: "nope": executable file not found in $PATH`), "not installed", ""},
		{"no answer", []string{"codex-acp"}, errors.New("codex-acp: initialize: context deadline exceeded"), "no answer within 2m0s", again},
		{"another JSON-RPC error", []string{"claude-agent-acp"}, errors.New(`config x=y: {"code":-32602,"message":"Invalid Params"}`), "invalid params", again},
		{"message before code", []string{"claude-agent-acp"}, errors.New(`config x=y: {"message":"Invalid Params","code":-32602}`), "invalid params", again},
		{"nested JSON-RPC error", []string{"x-acp"}, errors.New(`x-acp: {"jsonrpc":"2.0","id":3,"error":{"data":null,"code":-32601,"message":"Method not found"}}`), "method not found", again},
		{"other JSON", []string{"x-acp"}, errors.New(`x-acp: session/new: {"reason":"boom"}`), "x-acp: session/new", again},
		{"no JSON-RPC error", []string{"codex-acp"}, errors.New("codex-acp: model huge is not offered; the harness offers small, big"), "codex-acp: model huge is not offered; the harness offers small, big", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if msg, fix := explainError(tt.cmd, tt.err, again); msg != tt.msg || fix != tt.fix {
				t.Errorf("got %q, %q; want %q, %q", msg, fix, tt.msg, tt.fix)
			}
		})
	}
}

// TestDoctorPiped checks piped output: the terminal's layout in ASCII, a
// short error with its fix as a hint and none of the harness's log, which
// --verbose shows under its probe with the raw error. --verbose leaves
// --json's stdout as it is.
func TestDoctorPiped(t *testing.T) {
	// An empty PATH keeps the harnesses installed here out of the report:
	// their live model lists can change between the runs it compares.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("COLUMNS", "1000")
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
	if code != 1 || !hasCheck(out, "FAIL", "llm[0] cli.test", "not signed in\n") || !regexp.MustCompile(`\n-> looprail login -- \S+cli\.test .*-auth-required +for agent code llm\[0\] cli.test\n`).MatchString(out) {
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
	if code != 1 || !strings.Contains(out, "\n        log   fake agent: started\n") || !strings.Contains(out, "\n        raw   ") || !strings.Contains(out, `{"code":-32000`) || strings.Contains(out, "shows the raw errors") {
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
		{section: sectionAgents, name: "agent a", probes: []*doctorProbe{p}, waiting: "waiting for its rows", sums: true, resolve: failed},
		{section: sectionAgents, indent: 2, name: "llm[0] x", flat: "agent a llm[0] x", probes: []*doctorProbe{p}, resolve: failed},
	}, h...), p
}

var ansiCode = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// TestDoctorLiveView feeds the live view a fake terminal 40 columns wide:
// each frame redraws the last with each line on one row, cut to the width,
// and finish draws the whole checklist in its place, wrapped, its summary
// counting the broken row once, the live frame having named the harness's
// first 8 models.
func TestDoctorLiveView(t *testing.T) {
	release := make(chan struct{})
	lines, _ := doctorTestLines(release)
	var out bytes.Buffer
	o := &ui.Out{W: &out, Terminal: true, Color: true, Live: true, Width: 40, Rows: 24}
	v := newDoctorView(o, false, "looprail doctor --verbose", "wf.toml", lines)
	v.run = startProbes(context.Background(), lines[0].probes)
	v.region = o.Region()
	var rows int
	draw := func(up string) string {
		t.Helper()
		out.Reset()
		frame := v.frame()
		v.region.Draw(frame)
		if !strings.HasPrefix(out.String(), up) {
			t.Fatalf("frame does not start with %q: %q", up, out.String())
		}
		got := ansiCode.ReplaceAllString(out.String(), "")
		drawn := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if len(drawn) != len(frame) {
			t.Fatalf("drew %d rows of a frame of %d: %q", len(drawn), len(frame), got)
		}
		for _, row := range drawn {
			if n := utf8.RuneCountInString(row); n > 40 {
				t.Errorf("row is %d wide on a screen of 40: %q", n, row)
			}
		}
		rows = len(frame)
		return got
	}

	got := draw("\x1b[?25l")
	for _, want := range []string{"looprail doctor", "0/1 probes", "\nAgents\n", "waiting for its rows…", "starting…", "\nHarnesses\n", "✓ x-acp"} {
		if !strings.Contains(got, want) {
			t.Errorf("first frame has no %q:\n%s", want, got)
		}
	}
	draw(fmt.Sprintf("\x1b[%dF", rows))
	close(release)
	<-v.run.all
	if got := draw(fmt.Sprintf("\x1b[%dF", rows)); !strings.Contains(got, "✗   llm[0] x") || strings.Contains(got, "biggest") {
		t.Errorf("a resolved line is not cut to the width:\n%s", got)
	}

	out.Reset()
	v.finish(nil)
	if !strings.HasPrefix(out.String(), fmt.Sprintf("\x1b[%dF\x1b[J", rows)) || !strings.HasSuffix(out.String(), "\x1b[?25h") {
		t.Errorf("finish does not replace the frame and show the cursor: %q", out.String())
	}
	got = ansiCode.ReplaceAllString(out.String(), "")
	for _, want := range []string{"✗ agent a", "biggest", "m9,", "\n1 failed, 1 ok", "\n→ looprail doctor --verbose\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("finish has no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "2 more") {
		t.Errorf("finish cuts the models:\n%s", got)
	}
}

// TestDoctorViewPlain checks that a view that is not live prints the
// checklist once, in the live layout with the plain symbols and no escape,
// naming every model of a harness.
func TestDoctorViewPlain(t *testing.T) {
	release := make(chan struct{})
	close(release)
	lines, p := doctorTestLines(release)
	var out bytes.Buffer
	v := newDoctorView(&ui.Out{W: &out, Width: 1000}, false, "looprail doctor --verbose", "wf.toml", lines)
	v.follow(startProbes(context.Background(), []*doctorProbe{p}))
	if out.Len() != 0 {
		t.Errorf("a plain view drew before the probes ended: %q", out.String())
	}
	v.finish(nil)
	got := out.String()
	if !hasCheck(got, "FAIL", "llm[0] x", "model huge") || !hasCheck(got, "ok", "x-acp", "x 1, models m0, m1, m2, m3, m4, m5, m6, m7, m8, m9, default m0\n") || !strings.Contains(got, "\n1 failed, 1 ok - the probes took ") {
		t.Errorf("plain view:\n%s", got)
	}
	if strings.Contains(got, "more") || strings.Contains(got, "\x1b") {
		t.Errorf("plain view cuts the models or has an escape:\n%q", got)
	}
}
