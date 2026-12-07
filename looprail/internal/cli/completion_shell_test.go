package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// testedNushell is the nushell the nushell script was tested on. Its
// completion API changes between releases, so a dev shell with another
// nushell fails TestNushellCompletionShell until the script is tested on it.
const testedNushell = "0.117.0"

// shellLines are the lines each shell completes in its smoke test, the
// words after looprail, the last the one being completed.
var shellLines = [][]string{
	{""},
	{"run", ""},
	{"run", "--"},
	{"config", "set", ""},
}

// shellProject is the project the shells complete in, with a home that
// holds no looprail: two looprails, one named in its [metadata], and a
// file beside them, which only a line that offers files offers.
type shellProject struct {
	dir, home, bin string
}

const shellProjectFile = "notes.txt"

func newShellProject(t *testing.T) shellProject {
	t.Helper()
	p := shellProject{dir: t.TempDir(), home: t.TempDir(), bin: looprailOnPath(t)}
	writeFile(t, filepath.Join(p.dir, ".agents", "looprails", "code.toml"), "[metadata]\nname = \"code\"\n")
	writeFile(t, filepath.Join(p.dir, ".agents", "looprails", "ship.toml"), "[metadata]\nname = \"release\"\n")
	writeFile(t, filepath.Join(p.dir, shellProjectFile), "not a looprail\n")
	return p
}

// env is the shell's environment: a home of its own, no vendor completion
// folders, and looprail's folder first on PATH. Each shell puts the folder
// first again once it starts, since a system startup file such as NixOS's
// /etc/zshenv puts an older looprail, with no __complete, before it.
func (p shellProject) env() []string {
	return append(os.Environ(),
		"HOME="+p.home,
		"XDG_CONFIG_HOME="+filepath.Join(p.home, ".config"),
		"XDG_DATA_HOME="+filepath.Join(p.home, ".local", "share"),
		"XDG_DATA_DIRS="+filepath.Join(p.home, "share"),
		"PATH="+p.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
}

// shellRun runs the shell at path with args in the project, and returns
// what it printed.
func (p shellProject) run(t *testing.T, path string, args ...string) string {
	t.Helper()
	cmd := exec.Command(path, args...)
	cmd.Dir = p.dir
	cmd.Env = p.env()
	var errOut strings.Builder
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", filepath.Base(path), args, err, errOut.String())
	}
	return string(out)
}

// want is the engine's completion of words in the project: what a shell
// offers, besides files when the directive asks for them.
func (p shellProject) want(words []string) *completion {
	return completions(environ{vars: []string{"HOME=" + p.home}, wd: p.dir}, words)
}

// lookShell is the shell's path, or skips the test when it is not on PATH.
func lookShell(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is not on PATH; nix develop has it", name)
	}
	return path
}

// checkShellLine checks a shell's candidates for words against the engine:
// every candidate the engine offers, the project's looprails after run and
// --tui and --std after run --. With descriptions, each candidate the
// engine offers carries the engine's description.
func checkShellLine(t *testing.T, shell string, p shellProject, words []string, got []candidate, descriptions bool) {
	t.Helper()
	want := p.want(words)
	if len(want.candidates) == 0 {
		t.Fatalf("the engine offers nothing for %q", words)
	}
	byValue := map[string]string{}
	for _, c := range got {
		byValue[c.value] = c.about
	}
	for _, c := range want.candidates {
		about, ok := byValue[c.value]
		switch {
		case !ok:
			t.Errorf("%s does not offer %q for looprail %s", shell, c.value, strings.Join(words, " "))
		case descriptions && about != shortAbout(c.about):
			t.Errorf("%s describes %q as %q, want %q", shell, c.value, about, shortAbout(c.about))
		}
	}
	var must []string
	switch strings.Join(words, " ") {
	case "run ":
		must = []string{"code", "ship", "release"}
	case "run --":
		must = []string{"--tui", "--std"}
	}
	for _, v := range must {
		if _, ok := byValue[v]; !ok {
			t.Errorf("%s does not offer %q for looprail %s: %v", shell, v, strings.Join(words, " "), got)
		}
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// bashComplete sources script, a command that prints a bash script, then
// completes looprail and words as bash's completion would, with no
// terminal, and returns the candidates.
func bashComplete(t *testing.T, bash string, p shellProject, script string, words []string) []candidate {
	t.Helper()
	quoted := []string{"looprail"}
	for _, w := range words {
		quoted = append(quoted, shellQuote(w))
	}
	probe := "PATH=" + shellQuote(p.bin) + ":$PATH\n" +
		"source <(" + script + ")\n" +
		"COMP_WORDS=(" + strings.Join(quoted, " ") + "); COMP_CWORD=" + strconv.Itoa(len(words)) + "\n" +
		"_looprail\n" +
		"printf '%s\\n' \"${COMPREPLY[@]}\"\n"
	var got []candidate
	for line := range strings.Lines(p.run(t, bash, "--norc", "--noprofile", "-c", probe)) {
		if line = strings.TrimSuffix(line, "\n"); line != "" {
			got = append(got, candidate{value: line})
		}
	}
	return got
}

func TestBashCompletionShell(t *testing.T) {
	t.Parallel()
	bash := lookShell(t, "bash")
	p := newShellProject(t)
	for _, words := range shellLines {
		got := bashComplete(t, bash, p, "looprail completion bash", words)
		checkShellLine(t, "bash", p, words, got, false)
		if strings.Join(words, " ") == "config set " && slices.ContainsFunc(got, func(c candidate) bool { return c.value == shellProjectFile }) {
			t.Errorf("bash offers the file %s for looprail config set: %v", shellProjectFile, got)
		}
	}
}

// TestOldBashCompletionShell runs the bash script looprail printed before
// the completion protocol, as a user may still have it installed, against
// this binary: the first word and the setting keys still complete.
func TestOldBashCompletionShell(t *testing.T) {
	t.Parallel()
	bash := lookShell(t, "bash")
	p := newShellProject(t)
	fixture, err := filepath.Abs(filepath.Join("testdata", "completion", "looprail-v1.bash"))
	if err != nil {
		t.Fatal(err)
	}
	for _, words := range [][]string{{""}, {"config", "set", ""}, {"config", "set", "notify.e"}} {
		got := bashComplete(t, bash, p, "cat "+shellQuote(fixture), words)
		values := make([]string, len(got))
		for i, c := range got {
			values[i] = c.value
		}
		if want := p.want(words).values(); len(want) == 0 || !slices.Equal(values, want) {
			t.Errorf("the old bash script completes looprail %s to %q, want %q", strings.Join(words, " "), values, want)
		}
	}
}

// TestZshCompletionShell sources the zsh script and calls _looprail with
// no terminal. compdef, _describe and _files only work inside zsh's
// completion widget, so they stand in for it: _describe prints the
// value:description entries it is given, and _files a :files line.
func TestZshCompletionShell(t *testing.T) {
	t.Parallel()
	zsh := lookShell(t, "zsh")
	p := newShellProject(t)
	for _, words := range shellLines {
		quoted := []string{"looprail"}
		for _, w := range words {
			quoted = append(quoted, shellQuote(w))
		}
		probe := "path=(" + shellQuote(p.bin) + " $path)\n" +
			"compdef() { : }\n" +
			"_describe() { print -rl -- \"${(@P)4}\" }\n" +
			"_files() { print -r -- :files }\n" +
			"eval \"$(looprail completion zsh)\"\n" +
			"words=(" + strings.Join(quoted, " ") + "); CURRENT=" + strconv.Itoa(len(words)+1) + "\n" +
			"_looprail\n"
		var got []candidate
		files := false
		for line := range strings.Lines(p.run(t, zsh, "-f", "-c", probe)) {
			line = strings.TrimSuffix(line, "\n")
			if line == ":files" {
				files = true
				continue
			}
			got = append(got, zshEntry(line))
		}
		checkShellLine(t, "zsh", p, words, got, true)
		if wantFiles := p.want(words).offer == offerFiles; files != wantFiles {
			t.Errorf("zsh offers files for looprail %s: %v, want %v", strings.Join(words, " "), files, wantFiles)
		}
	}
}

// zshEntry reads a _describe entry: the value, with each : escaped as \:,
// then a : and the description.
func zshEntry(line string) candidate {
	var value strings.Builder
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && line[i+1] == ':':
			value.WriteByte(':')
			i++
		case line[i] == ':':
			return candidate{value.String(), line[i+1:]}
		default:
			value.WriteByte(line[i])
		}
	}
	return candidate{value: value.String()}
}

// TestFishCompletionShell sources the fish script and asks complete -C,
// which prints each candidate and its description as fish would offer
// them. fish's vendor completion folders are left out, so an installed
// looprail.fish does not load over the script.
func TestFishCompletionShell(t *testing.T) {
	t.Parallel()
	fish := lookShell(t, "fish")
	p := newShellProject(t)
	for _, words := range shellLines {
		line := "looprail " + strings.Join(words, " ")
		probe := "set -gx PATH " + shellQuote(p.bin) + " $PATH\n" +
			"set -g fish_complete_path (string match -v -- '*vendor_completions.d' $fish_complete_path)\n" +
			"looprail completion fish | source\n" +
			"complete -C " + shellQuote(line) + "\n"
		var got []candidate
		for out := range strings.Lines(p.run(t, fish, "--no-config", "-c", probe)) {
			value, about, _ := strings.Cut(strings.TrimSuffix(out, "\n"), "\t")
			got = append(got, candidate{value, about})
		}
		checkShellLine(t, "fish", p, words, got, true)
		if strings.Join(words, " ") == "config set " {
			for _, c := range got {
				if _, err := os.Lstat(filepath.Join(p.dir, c.value)); err == nil || strings.Contains(c.value, "/") {
					t.Errorf("fish offers the file %q for looprail config set", c.value)
				}
			}
		}
	}
}

// TestNushellCompletionShell sources the nushell script and calls its
// completer with the line, as nushell's completion does.
func TestNushellCompletionShell(t *testing.T) {
	t.Parallel()
	nu := lookShell(t, "nu")
	p := newShellProject(t)
	if v := strings.TrimSpace(p.run(t, nu, "-n", "-c", "version | get version")); v != testedNushell {
		t.Fatalf("the dev shell's nushell is %s, and the nushell completion script was tested on %s: nushell's completion API changes between releases, so test the script on %s, fix it in completion.go if it needs it, and set testedNushell to %s", v, testedNushell, v, v)
	}
	script := filepath.Join(t.TempDir(), "looprail.nu")
	cmd := exec.Command(filepath.Join(p.bin, "looprail"), "completion", "nushell")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("looprail completion nushell: %v", err)
	}
	if err := os.WriteFile(script, out, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, words := range shellLines {
		line := "looprail " + strings.Join(words, " ")
		probe := "$env.PATH = ($env.PATH | split row (char esep) | prepend " + strconv.Quote(p.bin) + ")\n" +
			"source " + strconv.Quote(script) + "\n" +
			"nu-complete looprail " + strconv.Quote(line) + " | to json\n"
		var result *struct {
			Completions []struct {
				Value       string `json:"value"`
				Description string `json:"description"`
			} `json:"completions"`
		}
		if err := json.Unmarshal([]byte(p.run(t, nu, "-n", "-c", probe)), &result); err != nil {
			t.Fatalf("nushell completes %q: %v", line, err)
		}
		if result == nil {
			t.Fatalf("nushell's completer returned null for %q, which leaves nushell to complete files", line)
		}
		var got []candidate
		for _, c := range result.Completions {
			got = append(got, candidate{c.Value, c.Description})
		}
		checkShellLine(t, "nushell", p, words, got, true)
	}
}
