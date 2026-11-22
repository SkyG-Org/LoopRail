package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestPairSets(t *testing.T) {
	got, err := pairSets([]string{"--set", "code", "model=opus", "-set=*", "command=codex-acp", "--std", "--", "--set"})
	want := []string{"--set=code\x00model=opus", "--set=*\x00command=codex-acp", "--std", "--", "--set"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %q %v", got, err)
	}
	for _, args := range [][]string{{"--set"}, {"--set", "code"}, {"--set=code"}} {
		if _, err := pairSets(args); err == nil || !strings.Contains(err.Error(), "--set needs a step") {
			t.Errorf("%q: %v", args, err)
		}
	}
}

func TestParseRunArgsSets(t *testing.T) {
	opts, err := parseRunArgs([]string{"--set", "*", "model=sonnet", "wf.toml", "--set", "code", "command=codex-acp", "--set", "code", "model=opus"}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	sonnet, opus := "sonnet", "opus"
	want := spec.Sets{"*": {Model: &sonnet}, "code": {Command: []string{"codex-acp"}, Model: &opus}}
	if !reflect.DeepEqual(opts.sets, want) || opts.path != "wf.toml" {
		t.Errorf("got %+v", opts)
	}
	if _, err := parseRunArgs([]string{"--set", "code", "speed=fast", "wf.toml"}, os.Stderr); err == nil || !strings.Contains(err.Error(), `"speed" is not a key`) {
		t.Errorf("unknown key: %v", err)
	}
}

func TestRunSetReachesTheHarness(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "0.1.0"
name = "s"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = ["looprail-no-such-harness"], model = "huge" }
brief = "brief.md"

[[step.lint]]
kind = "shell"
description = "Runs lint."
run = ["true"]
`), 0o644)
	good := agentVector(t, "-models", "small,big", "-reply", "{}")
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"),
		"--set", "*", "command="+good, "--set", "code", "model=big", wf, "{}")
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if got := s.steps()["code"]; got != "passed" {
		t.Errorf("code %s", got)
	}

	for _, tt := range []struct {
		set  []string
		want string
	}{
		{[]string{"nope", "model=big"}, `--set nope: no step is named "nope"; the agent steps are code`},
		{[]string{"lint", "model=big"}, "--set lint: lint is a shell step; only agent and agent-gate steps take --set"},
	} {
		s := start(t, nil, append([]string{"run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), "--set"}, append(tt.set, wf, "{}")...)...)
		if code := s.exit(); code != 2 || !strings.Contains(s.stderr.String(), tt.want) {
			t.Errorf("%v: exit %d, stderr %s", tt.set, code, s.stderr)
		}
	}
}

func TestRunSetBadKey(t *testing.T) {
	var errOut strings.Builder
	code := Run(context.Background(), []string{"run", "--std", "--set", "code", "size=big", "wf.toml"}, strings.NewReader(""), io.Discard, &errOut)
	if code != 2 || !strings.Contains(errOut.String(), `--set code size=big: "size" is not a key; use model, command, idle_limit or env.<NAME>`) {
		t.Errorf("exit %d, stderr %s", code, errOut.String())
	}
}

func TestParseSetEnv(t *testing.T) {
	big := "big"
	for _, tt := range []struct {
		text string
		want spec.AgentSet
	}{
		{"env.RELAY=http://relay/u/a,b", spec.AgentSet{Env: map[string]string{"RELAY": "http://relay/u/a,b"}}},
		{"env.EMPTY=", spec.AgentSet{Env: map[string]string{"EMPTY": ""}}},
		{"env.A=x=y", spec.AgentSet{Env: map[string]string{"A": "x=y"}}},
		{"model=big,env.A=1", spec.AgentSet{Model: &big, Env: map[string]string{"A": "1"}}},
		{"command=codex-acp,env.A=1", spec.AgentSet{Command: []string{"codex-acp"}, Env: map[string]string{"A": "1"}}},
	} {
		got, err := spec.ParseSet("code", tt.text)
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %+v %v", tt.text, got, err)
		}
	}
	for text, want := range map[string]string{
		"env.PATH=/bin":                   "--set code env.PATH: PATH is reserved",
		"env.PWD=/":                       "env.PWD: PWD is reserved",
		"env.LOOPRAIL_CURRENT_RUN_DIR=/x": "env.LOOPRAIL_CURRENT_RUN_DIR: LOOPRAIL_CURRENT_RUN_DIR is reserved",
		"env.1A=x":                        "a variable's name is letters, digits and _",
		"env.=x":                          "a variable's name is letters, digits and _",
		"env.A-B=x":                       "a variable's name is letters, digits and _",
		"env.A=a\x00b":                    "holds a NUL character",
	} {
		if _, err := spec.ParseSet("code", text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}

	opts, err := parseRunArgs([]string{"--set", "code", "env.A=1", "--set", "code", "env.B=2", "--set", "code", "env.A=3", "wf.toml"}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	if want := (spec.Sets{"code": {Env: map[string]string{"A": "3", "B": "2"}}}); !reflect.DeepEqual(opts.sets, want) {
		t.Errorf("repeated env sets: %+v", opts.sets)
	}
}

func readEnv(t *testing.T, path string) []string {
	t.Helper()
	return strings.Split(strings.TrimSpace(readLog(t, path)), "\n")
}

func TestRunSetEnvOverridesTheFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	envFile := filepath.Join(t.TempDir(), "env")
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "0.1.0"
name = "s"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = `+agentVector(t, "-env-file", envFile, "-reply", "{}")+` }
brief = "brief.md"
env = { RELAY = "file", KEPT = "file", ALSO = "file" }
`), 0o644)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"),
		"--set", "*", "env.RELAY=star", "--set", "*", "env.ALSO=star", "--set", "code", "env.RELAY=http://relay/u/a,b", "--set", "code", "env.NEW=", wf, "{}")
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	env := readEnv(t, envFile)
	for _, want := range []string{"RELAY=http://relay/u/a,b", "KEPT=file", "ALSO=star", "NEW="} {
		if !slices.Contains(env, want) {
			t.Errorf("the harness's env has no %s", want)
		}
	}

	var errOut strings.Builder
	if code := Run(context.Background(), []string{"run", "--std", "--set", "code", "env.LOOPRAIL_OUTPUTS=/tmp/x", wf, "{}"}, strings.NewReader(""), io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), "env.LOOPRAIL_OUTPUTS: LOOPRAIL_OUTPUTS is reserved") {
		t.Errorf("a reserved name: exit %d, stderr %s", code, errOut.String())
	}
}

func TestDoctorSetEnv(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "0.1.0"
name = "s"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = `+agentVector(t)+` }
brief = "brief.md"
env = { KEPT = "file" }
`), 0o644)
	code, r := doctorJSON(t, "--set", "code", "env.RELAY=http://relay-secret", wf)
	if code != 0 {
		t.Fatalf("exit %d: %v", code, r)
	}
	if s := byField(r["steps"], "step", "code"); fmt.Sprint(s["env"]) != "[KEPT RELAY]" {
		t.Errorf("code %v", s)
	}
	if b, _ := json.Marshal(r); strings.Contains(string(b), "relay-secret") {
		t.Errorf("doctor printed an env value: %s", b)
	}

	var errOut strings.Builder
	if code := Run(context.Background(), []string{"doctor", "--set", "code", "env.PATH=/x", wf}, strings.NewReader(""), io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), "--set code env.PATH: PATH is reserved") {
		t.Errorf("doctor with a reserved name: exit %d, stderr %s", code, errOut.String())
	}
}

// TestContinueWithOtherEnvValues pins that the checkpoint does not compare
// --set: another program may pass a relay's env with --set env.*, and work it
// out again on each resume, so the values may differ from the run being
// continued. No value reaches the run folder.
func TestContinueWithOtherEnvValues(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	envDir := t.TempDir()
	first, second := filepath.Join(envDir, "first"), filepath.Join(envDir, "second")
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "ck"

[inputs.static]
work = { type = "string", description = "The work." }

[[step.a]]
kind = "agent"
description = "Runs a."
agent = { command = %s }
brief = "brief.md"

[[step.b]]
kind = "shell"
description = "Runs b."
needs = ["a"]
cwd = "{{ inputs.work }}"
run = ["echo b >> log; if [ ! -f flag ]; then touch flag waiting; sleep 60; fi"]

[[step.c]]
kind = "agent"
description = "Runs c."
needs = ["b"]
agent = { command = %s }
brief = "brief.md"
`, agentVector(t, "-env-file", first, "-reply", "{}"), agentVector(t, "-env-file", second, "-reply", "{}"))), 0o644)
	work, run := t.TempDir(), filepath.Join(t.TempDir(), "run")
	b, _ := json.Marshal(map[string]any{"work": work})
	inputs := string(b)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := startCtx(t, ctx, nil, "run", "--std", "--dir", run, "--set", "*", "env.RELAY_TOKEN=token-of-the-first-run", "--set", "a", "env.RELAY_URL=http://first", wf, inputs)
	waitFile(t, filepath.Join(work, "waiting"))
	cancel()
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if !rundir.HasCheckpoint(run) {
		t.Fatal("the stopped run left no checkpoint")
	}
	if env := readEnv(t, first); !slices.Contains(env, "RELAY_TOKEN=token-of-the-first-run") {
		t.Fatal("a did not get the first run's env")
	}

	s = start(t, nil, "run", "--std", "--continue", "--dir", run, "--set", "*", "env.RELAY_TOKEN=token-of-the-second-run", "--set", "c", "env.RELAY_URL=http://second", wf, inputs)
	if code := s.exit(); code != 0 {
		t.Fatalf("a --continue with other env values: exit %d\nstderr: %s", code, s.stderr)
	}
	if got := readLog(t, filepath.Join(work, "log")); got != "b\nb\n" {
		t.Errorf("log %q: a finished step ran again, or b did not continue", got)
	}
	if env := readEnv(t, first); !slices.Contains(env, "RELAY_TOKEN=token-of-the-first-run") {
		t.Error("a ran again on the continue")
	}
	if env := readEnv(t, second); !slices.Contains(env, "RELAY_TOKEN=token-of-the-second-run") || !slices.Contains(env, "RELAY_URL=http://second") {
		t.Error("c did not get the continue's env")
	}
	filepath.WalkDir(run, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := os.ReadFile(path)
		for _, v := range []string{"token-of-the-first-run", "token-of-the-second-run", "http://first", "http://second"} {
			if strings.Contains(string(b), v) {
				t.Errorf("%s holds the env value %s", path, v)
			}
		}
		return nil
	})
}

func TestSetEnvErrorsLeaveTheValueOut(t *testing.T) {
	for _, text := range []string{"env.PATH=secret-value", "env.1A=secret-value", "env.A=secret-value\x00"} {
		_, err := spec.ParseSet("code", text)
		if err == nil || strings.Contains(err.Error(), "secret-value") {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestASetErrorNeverPrintsAnEnvValue(t *testing.T) {
	for _, args := range [][]string{
		{"run", "--std", "--set", "code", "env.PATH=SECRET-VALUE", "wf.toml"},
		{"run", "--std", "--set", "code", "env.1A=SECRET-VALUE", "wf.toml"},
		{"run", "--std", "--set", "code", "bogus=1,env.A=SECRET-VALUE", "wf.toml"},
		{"run", "--std", "--set", "code", `command=["x",env.A=SECRET-VALUE`, "wf.toml"},
		{"doctor", "--json", "--set", "code", "env.PATH=SECRET-VALUE", "wf.toml"},
	} {
		var errOut strings.Builder
		code := Run(context.Background(), args, strings.NewReader(""), io.Discard, &errOut)
		if code != 2 || strings.Contains(errOut.String(), "SECRET-VALUE") || !strings.Contains(errOut.String(), "--set code") {
			t.Errorf("%q: exit %d, stderr %s", args, code, errOut.String())
		}
	}
}

// A step whose agent waits on a background task that never ends fails after
// the idle_limit --set gives it, naming the task, and says what it waits for
// while it waits.
func TestRunSetIdleLimit(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	agent := agentVector(t, "-air", "-before", acptest.Script("spawn:b1:shell:sleep 600"), "-reply", "I'll wait for the background notification.")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "0.1.0"
name = "s"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = `+agent+` }
brief = "brief.md"
`), 0o644)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), "--set", "code", "idle_limit=300ms", wf, "{}")
	var waiting, failed map[string]any
	for failed == nil {
		ev := s.next()
		switch {
		case ev["event"] == "step" && ev["waiting"] != nil && waiting == nil:
			waiting = ev
		case ev["event"] == "step" && ev["status"] == "failed":
			failed = ev
		case ev["event"] == "done":
			t.Fatalf("the run ended without the step failing: %v\nstderr: %s", s.seen, s.stderr)
		}
	}
	if waiting == nil || waiting["waiting"] != "1 background task: sleep 600" || waiting["status"] != "running" {
		t.Errorf("no step event said what the step waits for: %v", s.seen)
	}
	if e, _ := failed["error"].(string); e != "waited 300ms with no update for 1 background task: sleep 600" {
		t.Errorf("error %q", e)
	}
	if failed["waiting"] != nil {
		t.Errorf("a failed step still waits: %v", failed)
	}
	if !strings.Contains(s.stderr.String(), "looprail: waiting for 1 background task: sleep 600") {
		t.Errorf("stderr %s", s.stderr)
	}
	q := s.next()
	s.want(q, map[string]any{"event": "question", "step": "code"})
	s.send(fmt.Sprintf(`{"answer":%q,"text":"stop"}`, q["id"]))
	if code := s.exit(); code != 1 {
		t.Errorf("exit %d", code)
	}
}

func writeSetFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sets.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A relay's token passed with --set-file reaches the harness's env, and
// never the arguments of looprail or of the harness, which other users can
// read in /proc/<pid>/cmdline, nor the run folder.
func TestRunSetFileKeepsTheTokenOutOfTheArguments(t *testing.T) {
	const token = "token-from-the-set-file"
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	seen := t.TempDir()
	envFile, argvFile := filepath.Join(seen, "env"), filepath.Join(seen, "argv")
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "0.1.0"
name = "s"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = `+agentVector(t, "-env-file", envFile, "-argv-file", argvFile, "-reply", "{}")+` }
brief = "brief.md"
env = { KEPT = "file" }
`), 0o644)
	sets := writeSetFile(t, `{"*": ["env.RELAY_TOKEN=`+token+`"], "code": ["env.RELAY_URL=http://relay/u/a,b"]}`)
	run := filepath.Join(t.TempDir(), "run")
	args := []string{"run", "--std", "--dir", run, "--set", "code", "env.RELAY_URL=http://before", "--set-file", sets, "--set", "*", "env.LATER=argv", wf, "{}"}
	s := start(t, nil, args...)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	env := readEnv(t, envFile)
	for _, want := range []string{"RELAY_TOKEN=" + token, "RELAY_URL=http://relay/u/a,b", "LATER=argv", "KEPT=file"} {
		if !slices.Contains(env, want) {
			t.Errorf("the harness's env has no %s", want)
		}
	}
	if strings.Contains(strings.Join(args, " "), token) {
		t.Error("looprail's arguments hold the token")
	}
	if argv := readLog(t, argvFile); argv == "" || strings.Contains(argv, token) {
		t.Errorf("the harness's arguments hold the token, or were not written: %q", argv)
	}
	filepath.WalkDir(run, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if b, _ := os.ReadFile(path); strings.Contains(string(b), token) {
			t.Errorf("%s holds the token", path)
		}
		return nil
	})
}

// --set-file and --set apply in the order given, a later one winning.
func TestSetFileTakesItsPlaceAmongTheSets(t *testing.T) {
	sets := writeSetFile(t, `{"code": ["env.A=file", "model=file-model"]}`)
	for _, tt := range []struct {
		args []string
		want spec.AgentSet
	}{
		{[]string{"--set-file", sets, "--set", "code", "env.A=argv"}, spec.AgentSet{Model: new("file-model"), Env: map[string]string{"A": "argv"}}},
		{[]string{"--set", "code", "env.A=argv", "--set", "code", "model=argv-model", "--set-file", sets}, spec.AgentSet{Model: new("file-model"), Env: map[string]string{"A": "file"}}},
		{[]string{"--set-file", sets, "--set-file", writeSetFile(t, `{"code": ["env.B=second"]}`)}, spec.AgentSet{Model: new("file-model"), Env: map[string]string{"A": "file", "B": "second"}}},
	} {
		opts, err := parseRunArgs(append(tt.args, "wf.toml"), io.Discard)
		if err != nil {
			t.Fatalf("%q: %v", tt.args, err)
		}
		if want := (spec.Sets{"code": tt.want}); !reflect.DeepEqual(opts.sets, want) {
			t.Errorf("%q: %+v", tt.args, opts.sets)
		}
	}
}

func TestDoctorAndValidateTakeASetFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "0.1.0"
name = "s"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = `+agentVector(t)+` }
brief = "brief.md"
env = { KEPT = "file" }
`), 0o644)
	code, r := doctorJSON(t, "--set-file", writeSetFile(t, `{"code": ["env.RELAY=http://relay-secret"]}`), wf)
	if code != 0 {
		t.Fatalf("doctor: exit %d: %v", code, r)
	}
	if s := byField(r["steps"], "step", "code"); fmt.Sprint(s["env"]) != "[KEPT RELAY]" {
		t.Errorf("doctor: code %v", s)
	}
	if b, _ := json.Marshal(r); strings.Contains(string(b), "relay-secret") {
		t.Errorf("doctor printed an env value: %s", b)
	}

	var out, errOut strings.Builder
	if code := Run(context.Background(), []string{"validate", "--set-file", writeSetFile(t, `{"code": ["env.RELAY=x"]}`), wf}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Errorf("validate: exit %d, stderr %s", code, errOut.String())
	}
	errOut.Reset()
	if code := Run(context.Background(), []string{"validate", "--set-file", writeSetFile(t, `{"nosuch": ["model=x"]}`), wf}, strings.NewReader(""), io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), `no step is named "nosuch"`) {
		t.Errorf("validate with an unknown step: exit %d, stderr %s", code, errOut.String())
	}
}

func TestASetFileErrorNeverPrintsAnEnvValue(t *testing.T) {
	for _, text := range []string{
		`{"code": ["env.PATH=SECRET-VALUE"]}`,
		`{"code": ["bogus=1,env.A=SECRET-VALUE"]}`,
		`{"code": "env.A=SECRET-VALUE"}`,
		`{"code": ["env.A=SECRET-VALUE"`,
		`SECRET-VALUE`,
	} {
		file := writeSetFile(t, text)
		for _, cmd := range [][]string{{"run", "--std"}, {"doctor", "--json"}, {"validate"}} {
			var errOut strings.Builder
			code := Run(context.Background(), append(cmd, "--set-file", file, "wf.toml"), strings.NewReader(""), io.Discard, &errOut)
			if code != 2 || strings.Contains(errOut.String(), "SECRET-VALUE") || !strings.Contains(errOut.String(), "--set-file "+file) {
				t.Errorf("%s %q: exit %d, stderr %s", cmd[0], text, code, errOut.String())
			}
		}
	}
	for file, want := range map[string]string{"-": "stdin carries the looprail", filepath.Join(t.TempDir(), "none.json"): "no such file"} {
		var errOut strings.Builder
		if code := Run(context.Background(), []string{"run", "--std", "--set-file", file, "wf.toml"}, strings.NewReader(""), io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), want) {
			t.Errorf("--set-file %s: exit %d, stderr %s", file, code, errOut.String())
		}
	}
}
