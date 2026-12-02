// Package install writes the looprail skill and MCP registration for each
// harness it knows, and the pi extension, into a project folder or the home
// directory.
package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/install/pi"
)

// ServerName is the name the MCP server and the skill are registered under.
const ServerName = "looprail"

// Harness is where one harness reads MCP servers, skills and extensions.
// Project paths and Skills are relative to the project folder or the home
// directory; GlobalConfig and GlobalExtensions are relative to the
// harness's own folder. An empty ProjectConfig means the harness has no
// project config file.
type Harness struct {
	Name          string
	ProjectConfig string
	// GlobalDir is the harness's folder, relative to the home directory.
	// HomeEnv, when it is set, is the variable that names it instead.
	GlobalDir    string
	HomeEnv      string
	GlobalConfig string
	Format       Format
	Skills       string
	// GlobalSkills, when set, is the skills folder of a global install,
	// relative to the harness's own folder, in place of Skills in the
	// home directory: it moves with HomeEnv.
	GlobalSkills string
	// Extension is an extension install writes into a folder named
	// looprail under ProjectExtensions or GlobalExtensions; nil for none.
	Extension         fs.FS
	ProjectExtensions string
	GlobalExtensions  string
	// Settings is a settings file, relative to the project folder or the
	// harness's folder, that SettingsFormat merges a progress hook and a
	// status line into; empty for none.
	Settings       string
	SettingsFormat SettingsFormat
	// Found says whether the harness is on this machine. Install writes
	// nothing for a harness it does not find; nil means always.
	Found func(o Options, h Harness) bool
}

// Harnesses is every harness install writes for. A new harness is one entry.
var Harnesses = []Harness{
	{Name: "Claude Code", ProjectConfig: ".mcp.json", GlobalConfig: ".claude.json", Format: MCPServersJSON, Skills: ".claude/skills",
		Settings: ".claude/settings.json", SettingsFormat: ClaudeSettings},
	{Name: "Codex", ProjectConfig: ".codex/config.toml", GlobalDir: ".codex", HomeEnv: "CODEX_HOME", GlobalConfig: "config.toml", Format: CodexTOML, Skills: ".agents/skills"},
	{Name: "Grok", ProjectConfig: ".grok/config.toml", GlobalDir: ".grok", HomeEnv: "GROK_HOME", GlobalConfig: "config.toml", Format: CodexTOML,
		Skills: ".grok/skills", GlobalSkills: "skills", Found: foundAs("grok")},
	{Name: "goose", GlobalDir: ".config/goose", GlobalConfig: "config.yaml", Format: GooseYAML, Skills: ".agents/skills"},
	{Name: "pi", ProjectConfig: ".pi/mcp.json", GlobalDir: ".pi/agent", HomeEnv: "PI_CODING_AGENT_DIR", GlobalConfig: "mcp.json", Format: PiMCPJSON, Skills: ".agents/skills",
		Extension: pi.Files, ProjectExtensions: ".pi/extensions", GlobalExtensions: "extensions", Found: foundAs("pi")},
}

// foundAs finds a harness by its command on PATH, or by its folder.
func foundAs(command string) func(o Options, h Harness) bool {
	return func(o Options, h Harness) bool {
		if onPath(o.Path, command) {
			return true
		}
		info, err := os.Stat(o.globalDir(h))
		return err == nil && info.IsDir()
	}
}

// globalDir is the harness's folder: the one its HomeEnv names, with a
// leading ~ for the home directory, or GlobalDir in the home directory.
func (o Options) globalDir(h Harness) string {
	dir := ""
	if h.HomeEnv != "" && o.Getenv != nil {
		dir = o.Getenv(h.HomeEnv)
	}
	switch {
	case dir == "":
		return filepath.Join(o.Home, h.GlobalDir)
	case dir == "~" || strings.HasPrefix(dir, "~/"):
		return filepath.Join(o.Home, dir[1:])
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// resolve is p with the symlinks in its longest existing prefix followed.
func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}
	return filepath.Join(resolve(parent), filepath.Base(p))
}

func onPath(path, name string) bool {
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, name))
		if err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
			return true
		}
	}
	return false
}

// Entry is the MCP registration: the stdio command and its arguments.
type Entry struct {
	Command string
	Args    []string
}

// Format merges the registration into a config file's bytes. It returns
// old itself when the file already holds it.
type Format func(old []byte, e Entry) ([]byte, error)

const description = "Run, watch, answer, stop and resume looprails."

// Skill is the SKILL.md install writes.
const Skill = `---
name: looprail
description: When anything to do with looprails comes up, use the looprail MCP tools; if they are not available, run looprail install and restart the session.
---

When anything to do with looprails comes up, use the looprail MCP tools; if they are not available, run ` + "`looprail install`" + ` and restart the session.

The ` + "`get_looprail_guide`" + ` tool explains how to find, run, watch, answer, stop, resume, write and update a looprail.

Before you call a ` + "`looprail`" + ` command you have not used, read its schema first: call ` + "`get_looprail_cli`" + ` with that command (the resource ` + "`looprail://cli`" + ` holds every command), or run ` + "`looprail help --json <command>`" + ` when the MCP tools are not available. It gives the command's arguments, flags, exit codes and the shape of its ` + "`--json`" + ` output.

## Report progress while a run goes

` + "`start_looprail`" + ` returns after a few seconds, long before the run ends, so the run is yours to follow and report. Do not go quiet until it ends. Every status answer starts with ` + "`## Show the user`" + `, the part to show the user after each call, and ends with ` + "`## Next`" + `, the one call to make next: follow it.

- Tell the user the run started: the looprail, its ` + "`run_id`" + ` and its inputs.
- Follow it with the call ` + "`## Next`" + ` gives: ` + "`get_looprail_status`" + ` with ` + "`wait_seconds`" + ` 60 to 120 (5 when left out, at most 300), not a quick polling loop. Pass ` + "`detail`" + ` ` + "`brief`" + ` and ` + "`wait_for`" + ` ` + "`step`" + ` for a short answer that comes when a step starts or finishes, or ` + "`since`" + ` with the cursor the last answer ended with (` + "`cursor: <n>`" + `) for only what changed.
- After each wait, say in a line or two what changed: the steps that finished, the step now running and any output that matters. Do not copy the steps table again on every poll.
- Show the user the steps as a table when they ask and when the run ends, copied from the status's ` + "`Steps:`" + ` table: Step, Status, Elapsed, Model (which model runs an agent step), Tokens (input and output tokens spent, and the context of a running turn), Brief (a link to its brief file), Input and Output (the one-line summaries), with ` + "`-`" + ` where a step has none, and the ` + "`Tokens spent:`" + ` total line and the ` + "`Changes:`" + ` line (the lines the run's agents added and removed, and how many files they read) under it. A brief answer gives that table once the run ended.
- In Claude Code, ` + "`looprail install`" + ` adds a status line and a PostToolUse hook that show the user each run's progress after every looprail tool call, a looprail's own tool included, so say only what changed.
- When the state is ` + "`needs_input`" + ` or ` + "`awaiting_inputs`" + `, say what the run asks and answer with ` + "`provide_looprail_input`" + ` only if the user has already given you the answer; otherwise ask them.
- When it ends, report the state (` + "`passed`" + `, ` + "`failed`" + `, ` + "`cancelled`" + ` or ` + "`interrupted`" + `), the table with the outcome of each step and, on a failure, the step that failed and its last output. For ` + "`limited`" + `, say when to resume.
- Report what the status says; never guess at a step's result.
`

const (
	KindMCP       = "mcp"
	KindSkill     = "skill"
	KindExtension = "extension"
	KindSettings  = "settings"

	Created   = "created"
	Updated   = "updated"
	Unchanged = "unchanged"
	Failed    = "failed"
)

// Options says where to install and what the registration runs.
type Options struct {
	// Dir is the project folder, an absolute path.
	Dir    string
	Home   string
	Global bool
	// Path is the PATH a harness's command is looked for in.
	Path string
	// Getenv reads the variables that move a harness's folder, such as
	// CODEX_HOME; nil reads none.
	Getenv func(string) string
	// Command starts looprail: the binary and any arguments before "mcp".
	// In project scope it is run with no --dir, so from the folder the
	// harness starts it in: the project.
	Command []string
}

// File is one file install wrote or left as it was.
type File struct {
	Path      string   `json:"path"`
	Kind      string   `json:"kind"`
	Harnesses []string `json:"harnesses"`
	Status    string   `json:"status"`
	Error     string   `json:"error,omitempty"`
}

// Report is what install did.
type Report struct {
	Scope   string   `json:"scope"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Files   []File   `json:"files"`
	// Skipped is the harnesses install did not find, and wrote nothing for.
	Skipped []string `json:"skipped"`
	Notes   []string `json:"notes"`
}

func (r Report) Failed() bool {
	for _, f := range r.Files {
		if f.Status == Failed {
			return true
		}
	}
	return false
}

func (r Report) JSON() []byte {
	b, _ := json.MarshalIndent(r, "", "  ")
	return append(b, '\n')
}

func (r Report) WriteText(w io.Writer) {
	for _, f := range r.Files {
		what := "the MCP registration"
		switch f.Kind {
		case KindSkill:
			what = "the skill"
		case KindExtension:
			what = "the extension"
		case KindSettings:
			what = "the progress hook and status line"
		}
		if f.Status == Failed {
			fmt.Fprintf(w, "failed %s, %s for %s: %s\n", f.Path, what, joinNames(f.Harnesses), f.Error)
			continue
		}
		fmt.Fprintf(w, "%s %s: %s for %s\n", f.Status, f.Path, what, joinNames(f.Harnesses))
	}
	for _, n := range r.Notes {
		fmt.Fprintln(w, n)
	}
}

func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

type target struct {
	file  File
	merge func(old []byte) ([]byte, error)
}

func fixed(b []byte) func([]byte) ([]byte, error) {
	return func([]byte) ([]byte, error) { return b, nil }
}

// Install writes the registration, the skill and the extension for every
// harness it finds, and reports each file. A file that cannot be merged is
// left as it was and reported failed; the others are still written.
func Install(o Options) Report {
	base, scope := o.Dir, "project"
	if o.Global {
		base, scope = o.Home, "global"
	}
	e := Entry{Command: o.Command[0], Args: append(append([]string{}, o.Command[1:]...), "mcp")}
	if o.Global {
		e.Args = append(e.Args, "--global")
	}
	r := Report{Scope: scope, Command: e.Command, Args: e.Args, Skipped: []string{}, Notes: []string{}}
	var targets []*target
	byPath := map[string]*target{}
	add := func(path, kind, harness string, merge func([]byte) ([]byte, error)) {
		t := byPath[path]
		if t == nil {
			t = &target{file: File{Path: path, Kind: kind}, merge: merge}
			byPath[path] = t
			targets = append(targets, t)
		}
		t.file.Harnesses = append(t.file.Harnesses, harness)
	}
	var found []Harness
	for _, h := range Harnesses {
		if h.Found != nil && !h.Found(o, h) {
			r.Skipped = append(r.Skipped, h.Name)
			continue
		}
		found = append(found, h)
	}
	var noProject, shared []string
	for _, h := range found {
		global := filepath.Join(o.globalDir(h), h.GlobalConfig)
		path := global
		if !o.Global {
			if h.ProjectConfig == "" {
				noProject = append(noProject, h.Name)
				continue
			}
			path = filepath.Join(o.Dir, h.ProjectConfig)
			if resolve(path) == resolve(global) {
				shared = append(shared, h.Name+"'s "+global)
				continue
			}
		}
		format := h.Format
		add(path, KindMCP, h.Name, func(old []byte) ([]byte, error) { return format(old, e) })
	}
	for _, h := range found {
		dir := filepath.Join(base, h.Skills)
		if o.Global && h.GlobalSkills != "" {
			dir = filepath.Join(o.globalDir(h), h.GlobalSkills)
		}
		add(filepath.Join(dir, ServerName, "SKILL.md"), KindSkill, h.Name, fixed([]byte(Skill)))
	}
	for _, h := range found {
		if h.Extension == nil {
			continue
		}
		dir := filepath.Join(o.globalDir(h), h.GlobalExtensions)
		if !o.Global {
			dir = filepath.Join(o.Dir, h.ProjectExtensions)
		}
		err := fs.WalkDir(h.Extension, ".", func(rel string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(h.Extension, rel)
			if err != nil {
				return err
			}
			add(filepath.Join(dir, ServerName, filepath.FromSlash(rel)), KindExtension, h.Name, fixed(b))
			return nil
		})
		if err != nil {
			r.Files = append(r.Files, File{Path: filepath.Join(dir, ServerName), Kind: KindExtension, Harnesses: []string{h.Name}, Status: Failed, Error: err.Error()})
		}
	}
	var keptLine []string
	for _, h := range found {
		if h.Settings == "" {
			continue
		}
		global := filepath.Join(o.globalDir(h), h.Settings)
		path := global
		if !o.Global {
			path = filepath.Join(o.Dir, h.Settings)
			if resolve(path) == resolve(global) {
				shared = append(shared, h.Name+"'s "+global)
				continue
			}
		}
		format, command := h.SettingsFormat, ShellCommand(o.Command)
		addLine := true
		if !o.Global {
			// Project settings win over the global file, so a status line
			// set only there would be hidden by the one install adds.
			if data, err := os.ReadFile(global); err == nil {
				if _, kept, err := format(data, command, false); err == nil && kept {
					addLine = false
				}
			}
		}
		add(path, KindSettings, h.Name, func(old []byte) ([]byte, error) {
			out, kept, err := format(old, command, addLine)
			switch {
			case err != nil:
			case kept:
				keptLine = append(keptLine, path)
			case !addLine:
				keptLine = append(keptLine, global)
			}
			return out, err
		})
	}
	for _, t := range targets {
		t.file.Status, t.file.Error = write(t.file.Path, t.merge)
		r.Files = append(r.Files, t.file)
	}
	if len(keptLine) > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("%s already sets a status line, so it was left as it is. To show the active looprail runs in it, have your status line script pass the JSON it reads on stdin to `%s statusline` too and print that line after its own, for example: input=$(cat); echo \"$(printf '%%s' \"$input\" | your-script) $(printf '%%s' \"$input\" | %s statusline)\"", keptLine[len(keptLine)-1], ShellCommand(o.Command), ShellCommand(o.Command)))
	}
	for _, name := range r.Skipped {
		r.Notes = append(r.Notes, name+" not found, skipped. Install it, then run looprail install again.")
	}
	if len(noProject) > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("%s has no project config file, so it is not registered here: looprail install --global registers it in the home directory.", joinNames(noProject)))
	}
	switch len(shared) {
	case 0:
	case 1:
		r.Notes = append(r.Notes, fmt.Sprintf("This project is the home directory, so %s is the global config: it is left to looprail install --global, and not registered for the project.", shared[0]))
	default:
		r.Notes = append(r.Notes, fmt.Sprintf("This project is the home directory, so %s are the global configs: they are left to looprail install --global, and not registered for the project.", joinNames(shared)))
	}
	if !o.Global {
		r.Notes = append(r.Notes, "The project registration runs looprail from PATH, so it needs to be on PATH wherever the harness starts it.")
		r.Notes = append(r.Notes, "A harness may ask you to trust the project before it starts a server from a project config file.")
	}
	r.Notes = append(r.Notes, "Restart the harness sessions to load the tools and the skill.")
	return r
}

// writeTries is how many times write merges again into a file that changed
// while it was writing, as ~/.claude.json does under a running session.
const writeTries = 3

var errChanged = errors.New("it changed while looprail was writing it")

// write merges into the file at path and writes the result only when it
// differs, and says what it did. The file is replaced only while it still
// has the size and mtime it had when it was read.
func write(path string, merge func(old []byte) ([]byte, error)) (string, string) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	for try := 1; ; try++ {
		status, err := writeOnce(path, merge)
		switch {
		case err == nil:
			return status, ""
		case !errors.Is(err, errChanged):
			return Failed, err.Error()
		case try == writeTries:
			return Failed, fmt.Sprintf("%v, %d times: close the sessions that use it and run looprail install again", err, writeTries)
		}
	}
}

func writeOnce(path string, merge func(old []byte) ([]byte, error)) (string, error) {
	before, err := os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	old, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	data, err := merge(old)
	if err != nil {
		return "", err
	}
	if exists && bytes.Equal(data, old) {
		return Unchanged, nil
	}
	mode := fs.FileMode(0o644)
	if before != nil {
		mode = before.Mode().Perm()
	}
	if err := writeAtomic(path, data, mode, func() bool { return sameStat(path, before) }); err != nil {
		return "", err
	}
	if exists {
		return Updated, nil
	}
	return Created, nil
}

// sameStat says whether the file at path still has the size and mtime of
// before, or is still missing when before is nil.
func sameStat(path string, before fs.FileInfo) bool {
	now, err := os.Stat(path)
	if before == nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	return err == nil && now.Size() == before.Size() && now.ModTime().Equal(before.ModTime())
}

// writeAtomic writes data to a temporary file beside path and renames it
// over path, unless unchanged reports false just before the rename.
func writeAtomic(path string, data []byte, mode fs.FileMode, unchanged func() bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if !unchanged() {
		return errChanged
	}
	return os.Rename(tmp.Name(), path)
}
