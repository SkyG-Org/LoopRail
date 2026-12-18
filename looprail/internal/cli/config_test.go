package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// writeUserConfig writes home's config file at mode 0600.
func writeUserConfig(t *testing.T, home, text string) string {
	t.Helper()
	path := userconfig.Path(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// openMode is a mode that makes the caller's own config file one others can
// use, and the problem it is named by: 0644, which others can read, or for
// root, whose own file nobody else can write counts as managed, 0646.
func openMode() (os.FileMode, string) {
	if os.Getuid() == 0 {
		return 0o646, "other users can write it"
	}
	return 0o644, "other users can read it"
}

// runConfig runs looprail with args in an environment of its own, with
// home as its HOME and the variables vars.
func runConfig(t *testing.T, home string, vars []string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	env := environ{vars: append([]string{"HOME=" + home}, vars...), wd: t.TempDir()}
	code := run(context.Background(), env, args, strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

const exampleConfig = `# My settings.
[telemetry]
enabled = false

[notify]
# The events I want.
events = "needs-input,error,done,-done.passed"
detail = true
command = "~/bin/looprail-notify.sh"

[update]
check = false

[run]
dir = "~/looprail-runs"

[global_limits]
agent = 2 # few agents
shell = 20
mcp   = 50
api   = 50
`

func TestConfigListShowsTheFile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeUserConfig(t, home, exampleConfig)
	code, out, errOut := runConfig(t, home, nil, "config", "list")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	// A pipe gets the terminal's layout, uncolored and with ASCII symbols.
	if !strings.HasPrefix(out, "looprail config - ") {
		t.Errorf("list has no title:\n%s", out)
	}
	for _, want := range []string{
		"notify",
		"events needs-input,error,done,-done.passed (file)",
		"detail true (file)",
		"command ~/bin/looprail-notify.sh (file)",
		"check false (forced not a release build; the file has false)",
		"run",
		"dir ~/looprail-runs (file)",
		"agent 2 (file)",
		"shell 20 (file)",
		"api 50 (file)",
	} {
		if !slices.Contains(squeezedLines(out), want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Error("list is colored on a pipe")
	}
	if code, bare, _ := runConfig(t, home, nil, "config"); code != 0 || bare != out {
		t.Errorf("config: exit %d, and it is not config list:\n%s", code, bare)
	}
	code, out, _ = runConfig(t, home, []string{"LOOPRAIL_NOTIFY=error"}, "config", "list", "--json")
	if _, bare, _ := runConfig(t, home, []string{"LOOPRAIL_NOTIFY=error"}, "config", "--json"); bare != out {
		t.Errorf("config --json is not config list --json:\n%s", bare)
	}
	var r configReport
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil {
		t.Fatalf("list --json: exit %d, %v", code, err)
	}
	i := slices.IndexFunc(r.Settings, func(s configSetting) bool { return s.Key == "notify.events" })
	if s := r.Settings[i]; s.Value != "error" || s.Source.String() != "env LOOPRAIL_NOTIFY" || s.File != "needs-input,error,done,-done.passed" {
		t.Errorf("notify.events = %+v", s)
	}
}

func TestConfigGet(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeUserConfig(t, home, exampleConfig)
	if code, out, _ := runConfig(t, home, nil, "config", "get", "global_limits.agent"); code != 0 || out != "2\n" {
		t.Errorf("get: exit %d, %q", code, out)
	}
	if code, out, _ := runConfig(t, home, nil, "config", "get", "global_limits.mcp"); code != 0 || out != "50\n" {
		t.Errorf("get: exit %d, %q", code, out)
	}
	code, out, _ := runConfig(t, home, []string{"LOOPRAIL_RUN_DIR=/elsewhere"}, "config", "get", "--verbose", "run.dir")
	for _, want := range []string{"setting run.dir", "value /elsewhere", "source env LOOPRAIL_RUN_DIR", "file ~/looprail-runs", "order env LOOPRAIL_RUN_DIR > file > default"} {
		if code != 0 || !slices.Contains(squeezedLines(out), want) {
			t.Errorf("get --verbose lacks %q: exit %d\n%s", want, code, out)
		}
	}
	code, out, _ = runConfig(t, home, nil, "config", "get", "--json", "notify.detail")
	var r configReport
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil || len(r.Settings) != 1 || r.Settings[0].Value != true || r.Settings[0].Source.Kind != userconfig.SourceFile {
		t.Errorf("get --json: exit %d, %v, %s", code, err, out)
	}
	if code, _, errOut := runConfig(t, home, nil, "config", "get", "notify.evnts"); code != 2 || !strings.Contains(errOut, "did you mean notify.events?") {
		t.Errorf("an unknown key: exit %d, %q", code, errOut)
	}
}

func TestConfigSetAndUnset(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	path := writeUserConfig(t, home, exampleConfig)
	code, out, errOut := runConfig(t, home, nil, "config", "set", "global_limits.agent", "4")
	if code != 0 || out != "global_limits.agent: 2 -> 4\n" {
		t.Errorf("set: exit %d, %q, %q", code, out, errOut)
	}
	if code, out, _ := runConfig(t, home, nil, "config", "set", "notify.events", "-done.passed"); code != 0 || out != "notify.events: needs-input,error,done,-done.passed -> -done.passed\n" {
		t.Errorf("set an event list that starts with -: exit %d, %q", code, out)
	}
	if code, out, _ := runConfig(t, home, []string{"LOOPRAIL_RUN_DIR=/elsewhere"}, "config", "set", "run.dir", "~/r"); code != 0 || !strings.Contains(out, "LOOPRAIL_RUN_DIR is set in your shell, and outranks the file: /elsewhere is in force") {
		t.Errorf("set under a variable: exit %d, %q", code, out)
	}
	data, _ := os.ReadFile(path)
	want := strings.NewReplacer("agent = 2 #", "agent = 4 #", `events = "needs-input,error,done,-done.passed"`, `events = "-done.passed"`, `dir = "~/looprail-runs"`, `dir = "~/r"`).Replace(exampleConfig)
	if string(data) != want {
		t.Errorf("the file is\n%s\nwant\n%s", data, want)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if code, out, _ := runConfig(t, home, nil, "config", "unset", "global_limits.agent"); code != 0 || out != "global_limits.agent is unset: the default, 30, is in force.\n" {
		t.Errorf("unset: exit %d, %q", code, out)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"config", "set", "global_limits.agent", "0"}, "0 is not a whole number of at least 1"},
		{[]string{"config", "set", "update.check", "maybe"}, "update.check takes true or false"},
		{[]string{"config", "set", "notify.events", "nope"}, "notify.events:"},
		{[]string{"config", "set", "LOOPRAIL_MODELS", "x"}, "only by the environment variable LOOPRAIL_MODELS"},
		{[]string{"config", "set", "telemetry.url", "x"}, "LOOPRAIL_TELEMETRY_URL"},
		{[]string{"config", "unset", "nope"}, "is not a setting"},
		{[]string{"config", "set", "update.check"}, "usage"},
		{[]string{"config", "nope"}, `"nope" is no action of config`},
		{[]string{"config", "list", "--verbose"}, "flag provided but not defined: -verbose"},
		{[]string{"config", "path", "x"}, "looprail: usage: looprail config path [flags]\n"},
	} {
		if code, _, errOut := runConfig(t, home, nil, c.args...); code != 2 || !strings.Contains(errOut, c.want) {
			t.Errorf("%v: exit %d, %q; want 2 and %q", c.args, code, errOut, c.want)
		}
	}
}

// An empty notify value is refused before the file is touched: config unset
// is how to take it away.
func TestConfigSetOfAnEmptyNotifyValueWritesNothing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ key, want string }{
		{"notify.events", "use looprail config unset notify.events"},
		{"notify.command", "use looprail config unset notify.command"},
	} {
		for _, value := range []string{"", "  "} {
			home := t.TempDir()
			path := writeUserConfig(t, home, exampleConfig)
			if code, _, errOut := runConfig(t, home, nil, "config", "set", c.key, value); code != 2 || !strings.Contains(errOut, c.want) {
				t.Errorf("set %s %q: exit %d, %q; want 2 and %q", c.key, value, code, errOut, c.want)
			}
			if data, _ := os.ReadFile(path); string(data) != exampleConfig {
				t.Errorf("set %s %q changed the file to\n%s", c.key, value, data)
			}

			home = t.TempDir()
			if code, _, _ := runConfig(t, home, nil, "config", "set", c.key, value); code != 2 {
				t.Errorf("set %s %q with no file: exit %d, want 2", c.key, value, code)
			}
			if _, err := os.Lstat(userconfig.Path(home)); !os.IsNotExist(err) {
				t.Errorf("set %s %q with no file made one: %v", c.key, value, err)
			}
		}
	}
}

// squeezedLines are out's lines, each with its runs of spaces made one and
// no indent.
func squeezedLines(out string) []string {
	var lines []string
	for l := range strings.SplitSeq(out, "\n") {
		lines = append(lines, strings.Join(strings.Fields(l), " "))
	}
	return lines
}

// An unknown key is a wrong invocation: the error, then the action's usage.
func TestConfigSetOfAnUnknownKeyPrintsTheUsage(t *testing.T) {
	t.Parallel()
	code, out, errOut := runConfig(t, t.TempDir(), nil, "config", "set", "nope", "1")
	want := "looprail: " + userconfig.UnknownKey("nope").Error() + "\nlooprail: usage: looprail config set <key> <value>\n"
	if code != 2 || out != "" || errOut != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, out, errOut, want)
	}
}

// config set's value is taken as it is, but -h, -help and --help still ask
// for its help and write nothing; one of them is stored after --.
func TestConfigSetOfAHelpFlag(t *testing.T) {
	t.Parallel()
	_, help, _ := runCLI(t, "help", "config", "set")
	for _, h := range []string{"-h", "-help", "--help"} {
		home := t.TempDir()
		path := writeUserConfig(t, home, exampleConfig)
		if code, out, errOut := runConfig(t, home, nil, "config", "set", "notify.command", h); code != 0 || out != help || errOut != "" {
			t.Errorf("config set notify.command %s: exit %d, stderr %q, stdout\n%s\nwant the help", h, code, errOut, out)
		}
		if data, _ := os.ReadFile(path); string(data) != exampleConfig {
			t.Errorf("config set notify.command %s changed the file to\n%s", h, data)
		}
	}
	for _, args := range [][]string{
		{"config", "set", "notify.command", "--", "--help"},
		{"config", "set", "--", "notify.command", "--help"},
	} {
		home := t.TempDir()
		writeUserConfig(t, home, exampleConfig)
		if code, _, errOut := runConfig(t, home, nil, args...); code != 0 {
			t.Errorf("%v: exit %d, %q", args, code, errOut)
		}
		if code, out, _ := runConfig(t, home, nil, "config", "get", "notify.command"); code != 0 || out != "--help\n" {
			t.Errorf("%v stored %q, exit %d", args, out, code)
		}
	}
}

// A flag before config's action leaves the action to the bare config, which
// says the flags go after it rather than that it is no action.
func TestConfigFlagBeforeTheAction(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeUserConfig(t, home, exampleConfig)
	code, out, errOut := runConfig(t, home, nil, "config", "--json", "get", "notify.detail")
	want := "looprail: the flags of config get go after it, as in looprail config get [flags] <key>\n"
	if code != 2 || out != "" || errOut != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, out, errOut, want)
	}
}

// Each action is a command of its own, with its own help.
func TestConfigActionsAreCommands(t *testing.T) {
	doc := helpJSONDoc(t, "--json")
	for _, action := range configSubcommands {
		code, help, errOut := runCLI(t, "help", "config", action)
		if code != 0 || errOut != "" || !strings.HasPrefix(help, "looprail config "+action+" - ") && !strings.HasPrefix(help, "looprail config "+action+"\n") {
			t.Errorf("help config %s: exit %d, %q, %q", action, code, help, errOut)
		}
		if code, out, _ := runCLI(t, "config", action, "--help"); code != 0 || out != help {
			t.Errorf("config %s --help: exit %d\n%s\nwant\n%s", action, code, out, help)
		}
		i := slices.IndexFunc(doc.Commands, func(c CommandDoc) bool { return c.Name == "config "+action })
		if i < 0 {
			t.Errorf("help --json has no config %s", action)
			continue
		}
		if hasJSON := action == "list" || action == "get"; (doc.Commands[i].JSONOutput != nil) != hasJSON {
			t.Errorf("config %s: a json_output is %v", action, !hasJSON)
		}
	}
}

func TestConfigSetKeepsALink(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := filepath.Join(t.TempDir(), "mine.toml")
	if err := os.WriteFile(target, []byte("# mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, ".looprail"), 0o700)
	if err := os.Symlink(target, userconfig.Path(home)); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runConfig(t, home, nil, "config", "set", "notify.detail", "true"); code != 0 {
		t.Fatalf("set: exit %d, %s", code, errOut)
	}
	if fi, err := os.Lstat(userconfig.Path(home)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link is gone")
	}
	if data, _ := os.ReadFile(target); string(data) != "# mine\n\n[notify]\ndetail = true\n" {
		t.Errorf("the target is %q", data)
	}
	target, _ = filepath.EvalSymlinks(target)
	if code, out, _ := runConfig(t, home, nil, "config", "path"); code != 0 || out != userconfig.Path(home)+"\n  a link to "+target+"\n" {
		t.Errorf("path: exit %d, %q", code, out)
	}
	if code, out, _ := runConfig(t, home, nil, "config", "path", "--resolved"); code != 0 || out != target+"\n" {
		t.Errorf("path --resolved: exit %d, %q", code, out)
	}
}

// TestAManagedConfigIsNeverWritten links the config file to a file root
// owns that nobody can write, as one in the nix store is.
func TestAManagedConfigIsNeverWritten(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("only root can own a managed file")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	target := filepath.Join(t.TempDir(), "managed.toml")
	if err := os.WriteFile(target, []byte("[notify]\ndetail = true\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, ".looprail"), 0o700)
	if err := os.Symlink(target, userconfig.Path(home)); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := runCLI(t, "config", "get", "notify.detail"); code != 0 || out != "true\n" {
		t.Errorf("get: exit %d, %q, %q", code, out, errOut)
	}
	for _, args := range [][]string{
		{"config", "set", "notify.detail", "false"}, {"config", "unset", "notify.detail"}, {"config", "edit"},
		{"telemetry", "off"}, {"notify", "off"}, {"notify", "detail", "off"}, {"notify", "command", "set", "x"},
	} {
		code, _, errOut := runCLI(t, args...)
		if args[1] == "edit" {
			// edit needs a terminal; its view refuses writes, as
			// TestConfigViewOnAManagedFile checks.
			continue
		}
		if code != 2 || !strings.Contains(errOut, "managed and read-only") || !strings.Contains(errOut, "where it is managed") {
			t.Errorf("%v: exit %d, %q", args, code, errOut)
		}
	}
	if data, _ := os.ReadFile(target); string(data) != "[notify]\ndetail = true\n" {
		t.Errorf("the managed file changed: %q", data)
	}
}

// TestABadConfigStopsTheCommandsThatLoadSettings checks that a config
// file others can read or write, or one that does not parse, stops each
// command that loads settings with exit 2 and the fix.
func TestABadConfigStopsTheCommandsThatLoadSettings(t *testing.T) {
	wf := writeLooprail(t, goodLooprail)
	open, problem := openMode()
	for _, c := range []struct {
		name, text string
		mode       os.FileMode
		want       string
	}{
		{"open", "[update]\ncheck = true\n", open, problem + "; fix it with: chmod 600"},
		{"0606", "[update]\ncheck = true\n", 0o606, "so other users can write it; fix it with: chmod 600"},
		{"malformed", "[update]\ncheck = \n", 0o600, "config.toml:2:"},
		{"unknown key", "[update]\nchek = true\n", 0o600, "config.toml:2:1: update.chek is not a setting; did you mean update.check?"},
		{"wrong type", "[global_limits]\nagent = \"2\"\n", 0o600, "config.toml:2:1: global_limits.agent takes a whole number, not a string"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			path := writeUserConfig(t, home, c.text)
			os.Chmod(path, c.mode)
			for _, args := range [][]string{{"run", "--std", wf}, {"config"}, {"notify", "status"}, {"telemetry", "status"}, {"runs", "resume", "--std", "nope"}} {
				code, _, errOut := runCLI(t, args...)
				if code != 2 || !strings.Contains(errOut, c.want) {
					t.Errorf("%v: exit %d, %q; want 2 and %q", args, code, errOut, c.want)
				}
			}
			var out, errOut bytes.Buffer
			env := environ{vars: []string{"HOME=" + home}, wd: t.TempDir()}
			if code := serveMCP(context.Background(), env, nil, strings.NewReader(""), &out, &errOut, []string{"looprail"}, nil); code != 2 || !strings.Contains(errOut.String(), c.want) {
				t.Errorf("mcp: exit %d, %q", code, errOut.String())
			}
			if code, _, errOut := runCLI(t, "validate", wf); code != 0 {
				t.Errorf("validate, which loads no settings: exit %d, %q", code, errOut)
			}
		})
	}
}

// TestKindLimitsMergeOverTheFile checks that --kind-limit wins over the
// config file's [global_limits] kind by kind.
func TestKindLimitsMergeOverTheFile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeUserConfig(t, home, "[global_limits]\nagent = 2\nshell = 20\n")
	f, err := userconfig.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := parseRunArgs([]string{"--kind-limit", "agent=5", "wf.toml"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := opts.applySettings(f, nil); err != nil {
		t.Fatal(err)
	}
	if opts.kinds["agent"] != 5 || opts.kinds["shell"] != 20 || len(opts.kinds) != 2 {
		t.Errorf("run: kinds %v", opts.kinds)
	}
	if got := withKindLimits(f.KindLimits(), map[string]int{"agent": 5}); got["agent"] != 5 || got["shell"] != 20 {
		t.Errorf("mcp: kinds %v", got)
	}
}

// run and runs resume read features.gen through applySettings, and the
// page through webGen: off with no file and no variable, on from the file
// or LOOPRAIL_FEATURE_GEN=on, and off under LOOPRAIL_FEATURE_GEN=off over
// a file that turns it on. The run carries it to its runner as Gen.
func TestTheGenFlagReachesTheRunAndThePage(t *testing.T) {
	t.Parallel()
	gen := func(home string, vars ...string) (run, page bool) {
		t.Helper()
		f, err := userconfig.Load(home)
		if err != nil {
			t.Fatal(err)
		}
		env := environ{vars: append([]string{"HOME=" + home}, vars...)}
		opts, err := parseRunArgs([]string{"wf.toml"}, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if err := opts.applySettings(f, env.get); err != nil {
			t.Fatal(err)
		}
		served, _ := webGen(env)
		return opts.run().Gen, served
	}
	none := t.TempDir()
	if run, page := gen(none); run || page {
		t.Errorf("with no file and no variable: run %v, page %v", run, page)
	}
	if run, page := gen(none, "LOOPRAIL_FEATURE_GEN=on"); !run || !page {
		t.Errorf("under LOOPRAIL_FEATURE_GEN=on: run %v, page %v", run, page)
	}
	on := t.TempDir()
	writeUserConfig(t, on, "[features]\ngen = true\n")
	if run, page := gen(on); !run || !page {
		t.Errorf("with features.gen = true: run %v, page %v", run, page)
	}
	if run, page := gen(on, "LOOPRAIL_FEATURE_GEN=off"); run || page {
		t.Errorf("under LOOPRAIL_FEATURE_GEN=off over the file: run %v, page %v", run, page)
	}
}

func TestTheRunsFolderComesFromTheFile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeUserConfig(t, home, "[run]\ndir = \"~/runs\"\n")
	env := environ{vars: []string{"HOME=" + home}, wd: t.TempDir()}
	if got := env.runsDir(); got != filepath.Join(home, "runs") {
		t.Errorf("runs folder %q", got)
	}
	env.vars = append(env.vars, "LOOPRAIL_RUN_DIR=/elsewhere")
	if got := env.runsDir(); got != "/elsewhere" {
		t.Errorf("runs folder under LOOPRAIL_RUN_DIR %q", got)
	}
}

func TestCompletions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		words []string
		want  []string
	}{
		{[]string{"con"}, []string{"config"}},
		{[]string{"config", ""}, configSubcommands},
		{[]string{"config", "get", "no"}, []string{"notify.enabled", "notify.events", "notify.detail", "notify.command"}},
		{[]string{"config", "set", ""}, userconfig.Names()},
		{[]string{"config", "set", "update.check", ""}, []string{"true", "false"}},
		{[]string{"config", "set", "global_limits.agent", ""}, nil},
		{[]string{"completion", "z"}, []string{"zsh"}},
		{[]string{"run", "x/"}, nil},
	} {
		if got := completions(processEnviron(), c.words).values(); !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.words, got, c.want)
		}
	}
	if completeValue(userconfig.Key{Name: "notify.events"}, "needs-input,-done.pa") != "needs-input,-done.passed" {
		t.Error("an event did not complete")
	}
	// A shell's startup file sources completion in every new shell, and
	// calls __complete on every Tab: neither records telemetry or checks
	// for an update.
	if !quiet("completion") || !quiet(completeCommand) {
		t.Error("completion is not a quiet command")
	}
}

// completionCases are the lines each shell completes, the words after
// looprail, and what it offers.
var completionCases = []struct {
	line []string
	want []string
}{
	{[]string{"config", "get", "no"}, []string{"notify.command", "notify.detail", "notify.enabled", "notify.events"}},
	{[]string{"config", "unset", ""}, sortedNames()},
	{[]string{"config", "edit", "global"}, []string{"global_limits.agent", "global_limits.api", "global_limits.mcp", "global_limits.script", "global_limits.shell"}},
	{[]string{"config", "set", "notify.detail", ""}, []string{"false", "true"}},
	{[]string{"config", "pa"}, []string{"path"}},
}

func sortedNames() []string {
	return slices.Sorted(slices.Values(userconfig.Names()))
}

// looprailOnPath makes a folder with looprail in it, the test binary run
// as the CLI.
func looprailOnPath(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := "#!/bin/sh\n" + asCLIEnv + "=1 exec '" + self + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "looprail"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func completionScript(t *testing.T, shell string) string {
	t.Helper()
	code, out, _ := runCLI(t, "completion", shell)
	if code != 0 || !strings.Contains(out, "looprail __complete") {
		t.Fatalf("completion %s: exit %d\n%s", shell, code, out)
	}
	return out
}

func TestBashCompletion(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	script := filepath.Join(t.TempDir(), "looprail.bash")
	os.WriteFile(script, []byte(completionScript(t, "bash")), 0o600)
	path := looprailOnPath(t) + string(os.PathListSeparator) + os.Getenv("PATH")
	for _, c := range completionCases {
		words := append([]string{"looprail"}, c.line...)
		quoted := make([]string, len(words))
		for i, w := range words {
			quoted[i] = "'" + w + "'"
		}
		probe := "source '" + script + "' 2>/dev/null; COMP_WORDS=(" + strings.Join(quoted, " ") + "); COMP_CWORD=" + strconv.Itoa(len(words)-1) + "; _looprail; printf '%s\\n' \"${COMPREPLY[@]}\""
		cmd := exec.Command(bash, "--norc", "-c", probe)
		cmd.Env = append(os.Environ(), "PATH="+path, "HOME="+t.TempDir())
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %v", c.line, err)
		}
		got := slices.Sorted(slices.Values(strings.Fields(string(out))))
		if !slices.Equal(got, c.want) {
			t.Errorf("bash completes %q to %v, want %v", c.line, got, c.want)
		}
	}
}

// TestZshCompletion and TestFishCompletion check the words each script
// hands looprail __complete, and, with the shell installed, that it loads.
func TestZshCompletion(t *testing.T) {
	script := completionScript(t, "zsh")
	if !strings.Contains(script, `looprail __complete "${(@)words[2,CURRENT]}"`) || !strings.Contains(script, "#compdef looprail") {
		t.Errorf("the zsh script does not pass the words after looprail:\n%s", script)
	}
	checkCompleteCommand(t)
	if zsh, err := exec.LookPath("zsh"); err == nil {
		if out, err := exec.Command(zsh, "-f", "-c", "autoload -Uz compinit && compinit -u && source /dev/stdin").CombinedOutput(); err != nil {
			t.Errorf("zsh cannot load the script: %v\n%s", err, out)
		}
	}
}

func TestFishCompletion(t *testing.T) {
	script := completionScript(t, "fish")
	if !strings.Contains(script, "looprail __complete $words[2..-1]") {
		t.Errorf("the fish script does not pass the words after looprail:\n%s", script)
	}
	checkCompleteCommand(t)
	if fish, err := exec.LookPath("fish"); err == nil {
		cmd := exec.Command(fish, "--no-config", "-c", "source; complete -C 'looprail config get no'")
		cmd.Stdin = strings.NewReader(script)
		cmd.Env = append(os.Environ(), "PATH="+looprailOnPath(t)+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.Output()
		if err != nil || strings.Count(string(out), "notify.") != 4 {
			t.Errorf("fish completes %q, %v", out, err)
		}
	}
}

// checkCompleteCommand checks that looprail __complete, which every script
// calls, offers the schema's keys.
func checkCompleteCommand(t *testing.T) {
	t.Helper()
	for _, c := range completionCases {
		_, out, _ := runCLI(t, append([]string{completeCommand}, c.line...)...)
		if got := slices.Sorted(slices.Values(strings.Fields(out))); !slices.Equal(got, c.want) {
			t.Errorf("__complete %q: %v, want %v", c.line, got, c.want)
		}
	}
}

func pressKeys(v configView, ks ...string) configView {
	for _, k := range ks {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "ctrl+u":
			msg = tea.KeyMsg{Type: tea.KeyCtrlU}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		m, _ := v.Update(msg)
		v = m.(configView)
	}
	return v
}

func TestConfigViewChangesAndUnsets(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeUserConfig(t, home, "[update]\ncheck = true\n")
	c := &configRun{env: environ{vars: []string{"HOME=" + home}}, home: home}
	f, err := userconfig.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	c.cfg = f
	v := newConfigView(c, "global_limits.agent", false)
	if s, _ := v.current(); s.Key.Name != "global_limits.agent" {
		t.Fatalf("opened at %s", s.Key.Name)
	}
	v = pressKeys(v, "enter", "7", "enter")
	if s, _ := v.current(); s.Value != int64(7) || s.Source.Kind != userconfig.SourceFile {
		t.Errorf("after a change: %+v, note %q", s, v.note)
	}
	v = pressKeys(v, "enter", "ctrl+u", "0", "enter")
	if !strings.Contains(v.note, "at least 1") || !v.editing {
		t.Errorf("a bad value: note %q, editing %v", v.note, v.editing)
	}
	v = pressKeys(v, "esc", "u")
	if s, _ := v.current(); s.Source.Kind != userconfig.SourceDefault {
		t.Errorf("after unset: %+v", s)
	}
	v = pressKeys(v, "/", "update.ch", "tab", "enter")
	if s, _ := v.current(); s.Key.Name != "update.check" || len(v.shown) != 1 {
		t.Errorf("filtered to %v", v.shown)
	}
	v = pressKeys(v, "enter", "ctrl+u", "f", "tab", "enter")
	if s, _ := v.current(); s.Value != false {
		t.Errorf("update.check after tab: %+v, note %q", s, v.note)
	}
	data, _ := os.ReadFile(userconfig.Path(home))
	if string(data) != "[update]\ncheck = false\n\n[global_limits]\n" {
		t.Errorf("the file is %q", data)
	}
	if v = pressKeys(v, "q"); !v.done {
		t.Error("q did not quit")
	}
	if out := v.View(); !strings.Contains(out, "update.check") || strings.Contains(out, "\x1b") || !strings.Contains(out, "> update.check") {
		t.Errorf("the plain view:\n%s", out)
	}
	if out := newConfigView(c, "", true).View(); !strings.Contains(out, "\x1b[") || !strings.Contains(out, "○") {
		t.Errorf("the colored view:\n%s", out)
	}
}

func TestConfigViewOnAManagedFile(t *testing.T) {
	t.Parallel()
	c := &configRun{cfg: &userconfig.File{Managed: true}}
	v := newConfigView(c, "", false)
	written := false
	v.write = func(func(*userconfig.Editor) error) error { written = true; return nil }
	for _, k := range []string{"enter", "u", "e"} {
		v = pressKeys(v, k)
		if !strings.Contains(v.note, "managed and read-only") || v.editing || v.done {
			t.Errorf("%s on a managed file: note %q", k, v.note)
		}
	}
	if written {
		t.Error("the view wrote a managed file")
	}
}

func TestDoctorChecksTheConfigFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if c := checkConfig(); !c.OK {
		t.Errorf("no file: %+v", c)
	}
	path := writeUserConfig(t, home, "")
	open, problem := openMode()
	os.Chmod(path, open)
	c := checkConfig()
	if c.OK || !strings.Contains(c.Error, problem) || c.Fix != "chmod 600 ~/.looprail/config.toml" {
		t.Errorf("%04o: %+v", open, c)
	}
	var b bytes.Buffer
	v := &doctorView{w: &b}
	l := configLine(c)
	l.ready()
	v.lines = []*doctorLine{l}
	v.printPlain(l)
	if !strings.HasPrefix(b.String(), "FAIL  config: ") || !strings.Contains(b.String(), "fix: chmod 600") {
		t.Errorf("doctor prints %q", b.String())
	}
	if doctorExit(doctorReport{Config: c}) != 1 {
		t.Error("a bad config file did not fail doctor")
	}
}
