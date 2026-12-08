// Package install writes the looprail skill and MCP registration for each
// harness it knows, and the pi extension, into a project folder or the home
// directory, and, when a project opts in, the looprail schema's entry into
// its tombi.toml.
package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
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
	Format       ConfigFormat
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
	{Name: "Claude Code", ProjectConfig: ".mcp.json", GlobalConfig: ".claude.json", Format: mcpServersFormat, Skills: ".claude/skills",
		Settings: ".claude/settings.json", SettingsFormat: ClaudeSettings},
	{Name: "Codex", ProjectConfig: ".codex/config.toml", GlobalDir: ".codex", HomeEnv: "CODEX_HOME", GlobalConfig: "config.toml", Format: codexFormat, Skills: ".agents/skills"},
	{Name: "Grok", ProjectConfig: ".grok/config.toml", GlobalDir: ".grok", HomeEnv: "GROK_HOME", GlobalConfig: "config.toml", Format: codexFormat,
		Skills: ".grok/skills", GlobalSkills: "skills", Found: foundAs("grok")},
	{Name: "goose", GlobalDir: ".config/goose", GlobalConfig: "config.yaml", Format: gooseFormat, Skills: ".agents/skills"},
	{Name: "pi", ProjectConfig: ".pi/mcp.json", GlobalDir: ".pi/agent", HomeEnv: "PI_CODING_AGENT_DIR", GlobalConfig: "mcp.json", Format: piMCPFormat, Skills: ".agents/skills",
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

// SamePath says whether a and b are the same place once the symlinks in
// the longest existing prefix of each are followed, so a path that does not
// exist yet compares as it will once it is made. It is how install, and its
// callers, tell that a project is the home directory.
func SamePath(a, b string) bool { return resolve(a) == resolve(b) }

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

Call ` + "`get_looprail_guide`" + ` before you find, start, follow, answer, stop or resume a run, and before you write or change a looprail. It says how, and each tool's argument table gives the values its arguments take.

Before you call a ` + "`looprail`" + ` command you have not used, read its schema first. Call ` + "`get_looprail_cli`" + ` with that command, or run ` + "`looprail help --json <command>`" + ` when the MCP tools are not available. It gives the command's arguments, flags, exit codes and the shape of its ` + "`--json`" + ` output.

## While a run goes

` + "`start_looprail`" + ` returns long before the run ends, so the run is yours to follow and report. Do not go quiet until it ends.

- Tell the user the run started: the looprail, its ` + "`run_id`" + ` and its inputs.
- A status answer is data: the run's state, its steps, what it waits for under ` + "`pending`" + ` and ` + "`next`" + `, the one call to make next. Show the user that data in the way that suits them.
- Follow the run with ` + "`get_looprail_status`" + ` often, with a short ` + "`wait_seconds`" + ` and ` + "`since`" + ` the last cursor, so each change reaches the user soon.
- After each wait, say in a line or two what changed. Show the steps once more when the run ends; on a failure name the failed step and its last output, and after a limited step say when to resume.
- When the run asks for something, say what it asks. Answer with ` + "`provide_looprail_input`" + ` only if the user has already given you the answer; otherwise ask them.
- On a run another process runs, that tool refuses the answer, naming the process. The status's next then says to tell the user and hand them the ` + "`looprail runs answer`" + ` command it shows.
- Report only what the status says; never guess at a step's result.
`

const (
	KindMCP       = "mcp"
	KindSkill     = "skill"
	KindExtension = "extension"
	KindSettings  = "settings"
	// KindManifest is ~/.looprail/install/manifest.json, reported only
	// when install cannot write it.
	KindManifest = "manifest"

	Created   = "created"
	Updated   = "updated"
	Unchanged = "unchanged"
	Failed    = "failed"
	// Removed is a file an older build wrote that this one no longer
	// writes, which install deleted.
	Removed = "removed"

	// The statuses install --check gives a file that is not as this build
	// writes it.
	Outdated = "outdated"
	Missing  = "missing"
	ToRemove = "to remove"
)

// The reasons install --check gives for an outdated file.
const (
	ReasonOlder    = "written by another looprail build"
	ReasonEdited   = "changed by hand"
	ReasonNoMarker = "has no install marker"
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
	// Tombi is whether a project install writes the [[schemas]] entry for
	// the looprail schema into tombi.toml. A global install never does.
	Tombi Tombi
}

// File is one file install wrote or left as it was, or with --check one
// that is not as this build writes it.
type File struct {
	Path      string   `json:"path"`
	Kind      string   `json:"kind"`
	Harnesses []string `json:"harnesses"`
	Status    string   `json:"status" jsonschema:"created, updated, unchanged, removed or failed; with --check outdated, missing or to remove"`
	Error     string   `json:"error,omitempty"`
	Reason    string   `json:"reason,omitempty" jsonschema:"with --check, why an outdated file is: written by another looprail build, changed by hand, or has no install marker"`
}

// Report is what install did, or with --check what it would change.
type Report struct {
	Scope string `json:"scope"`
	// Dir is the folder of the install: the project, or the home directory.
	Dir     string   `json:"dir"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Files   []File   `json:"files"`
	// Skipped is the harnesses install did not find, and wrote nothing for.
	Skipped []string `json:"skipped"`
	Notes   []string `json:"notes"`
	// Installed, with --check, says a harness config registers looprail
	// here or the manifest lists files install wrote here.
	Installed *bool `json:"installed,omitempty" jsonschema:"with --check, whether looprail is installed here"`
	// Outdated, with --check, says the install is not what this build
	// writes: Files lists what differs.
	Outdated *bool `json:"outdated,omitempty" jsonschema:"with --check, whether the install differs from what this build writes"`
	// Update, with --check, is the command that updates it.
	Update string `json:"update,omitempty" jsonschema:"with --check, the command that updates the install"`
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
		what := f.What()
		if f.Status == Failed {
			fmt.Fprintf(w, "failed %s, %s: %s\n", f.Path, what, f.Error)
			continue
		}
		fmt.Fprintf(w, "%s %s: %s\n", f.Status, f.Path, what)
	}
	for _, n := range r.Notes {
		fmt.Fprintln(w, n)
	}
}

// What names what the file holds for whom, as the skill for Claude Code.
func (f File) What() string {
	what := "the MCP registration"
	switch f.Kind {
	case KindSkill:
		what = "the skill"
	case KindExtension:
		what = "the extension"
	case KindSettings:
		what = "the progress hook and status line"
	case KindManifest:
		what = "the install manifest"
	case KindTombi:
		what = "the looprail schema for editors"
	}
	if len(f.Harnesses) > 0 {
		what += " for " + joinNames(f.Harnesses)
	}
	return what
}

func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// item is one file install writes, and how its part of the file is read
// back and compared with what this build writes.
type item struct {
	file  File
	merge func(old []byte) ([]byte, error)
	// sum is the checksum of install's part of data, and false when data
	// has none.
	sum func(data []byte) (string, bool, error)
	// want is the checksum of the part this build writes into data.
	want func(data []byte) string
	// marker is the checksum the file's own marker names, and false when
	// the entry's form holds no marker; nil when the file holds no
	// comments. The manifest holds the checksum of a file without one.
	marker func(data []byte) (string, bool)
	// config says the file is a harness's config, which registers
	// looprail when it holds the entry.
	config bool
}

// textItem is a file install writes whole, with content.
func textItem(path, kind string, content []byte) *item {
	it := &item{
		file:  File{Path: path, Kind: kind},
		merge: func([]byte) ([]byte, error) { return content, nil },
		sum: func(data []byte) (string, bool, error) {
			return checksum(stripMarker(data)), true, nil
		},
		want: func([]byte) string { return checksum(content) },
	}
	if _, _, ok := commentStyle(path); ok {
		stamped := Stamped(path, content)
		it.merge = func([]byte) ([]byte, error) { return stamped, nil }
		it.marker = func(data []byte) (string, bool) { return readMarker(data), true }
	}
	return it
}

// configItem is the registration e in a harness's config file.
func configItem(path string, format ConfigFormat, e Entry) *item {
	return &item{
		file:  File{Path: path, Kind: KindMCP},
		merge: func(old []byte) ([]byte, error) { return format.Merge(old, e) },
		sum: func(data []byte) (string, bool, error) {
			part, ok, err := format.Part(data)
			if err != nil || !ok {
				return "", false, err
			}
			return checksumOf(part), true, nil
		},
		want:   func([]byte) string { return checksumOf(format.Want(e)) },
		marker: format.Marker,
		config: true,
	}
}

// plan is every file install writes in one scope, with what install says
// of the harnesses it skips and the configs it leaves alone.
type plan struct {
	o      Options
	report Report
	// scope is the manifest's name for it: global, or the project folder.
	scope string
	items []*item
	// failed is the files install cannot plan, such as an extension it
	// cannot read.
	failed []File
	// dirs is the folders install alone writes into: each skill's and
	// extension's looprail folder.
	dirs              []string
	keptLine          []string
	noProject, shared []string
}

func newPlan(o Options) *plan {
	base, scope := o.Dir, "project"
	if o.Global {
		base, scope = o.Home, "global"
	}
	e := Entry{Command: o.Command[0], Args: append(append([]string{}, o.Command[1:]...), "mcp")}
	if o.Global {
		e.Args = append(e.Args, "--global")
	}
	p := &plan{o: o, scope: o.Dir, report: Report{Scope: scope, Dir: base, Command: e.Command, Args: e.Args, Skipped: []string{}, Notes: []string{}}}
	if o.Global {
		p.scope = "global"
	}
	byPath := map[string]*item{}
	add := func(harness string, it *item) {
		if have := byPath[it.file.Path]; have != nil {
			have.file.Harnesses = append(have.file.Harnesses, harness)
			return
		}
		it.file.Harnesses = []string{harness}
		byPath[it.file.Path] = it
		p.items = append(p.items, it)
	}
	addDir := func(dir string) {
		if !slices.Contains(p.dirs, dir) {
			p.dirs = append(p.dirs, dir)
		}
	}
	var found []Harness
	for _, h := range Harnesses {
		if h.Found != nil && !h.Found(o, h) {
			p.report.Skipped = append(p.report.Skipped, h.Name)
			continue
		}
		found = append(found, h)
	}
	for _, h := range found {
		global := filepath.Join(o.globalDir(h), h.GlobalConfig)
		path := global
		if !o.Global {
			if h.ProjectConfig == "" {
				p.noProject = append(p.noProject, h.Name)
				continue
			}
			path = filepath.Join(o.Dir, h.ProjectConfig)
			if SamePath(path, global) {
				p.shared = append(p.shared, h.Name+"'s "+global)
				continue
			}
		}
		add(h.Name, configItem(path, h.Format, e))
	}
	for _, h := range found {
		dir := filepath.Join(base, h.Skills)
		if o.Global && h.GlobalSkills != "" {
			dir = filepath.Join(o.globalDir(h), h.GlobalSkills)
		}
		addDir(filepath.Join(dir, ServerName))
		add(h.Name, textItem(filepath.Join(dir, ServerName, "SKILL.md"), KindSkill, []byte(Skill)))
	}
	for _, h := range found {
		if h.Extension == nil {
			continue
		}
		dir := filepath.Join(o.globalDir(h), h.GlobalExtensions)
		if !o.Global {
			dir = filepath.Join(o.Dir, h.ProjectExtensions)
		}
		addDir(filepath.Join(dir, ServerName))
		err := fs.WalkDir(h.Extension, ".", func(rel string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(h.Extension, rel)
			if err != nil {
				return err
			}
			add(h.Name, textItem(filepath.Join(dir, ServerName, filepath.FromSlash(rel)), KindExtension, b))
			return nil
		})
		if err != nil {
			p.failed = append(p.failed, File{Path: filepath.Join(dir, ServerName), Kind: KindExtension, Harnesses: []string{h.Name}, Status: Failed, Error: err.Error()})
		}
	}
	if !o.Global && (o.Tombi == TombiYes || o.Tombi == TombiKeep && TombiOptedIn(o)) {
		p.items = append(p.items, tombiItem(o))
	}
	for _, h := range found {
		if h.Settings == "" {
			continue
		}
		global := filepath.Join(o.globalDir(h), h.Settings)
		path := global
		if !o.Global {
			path = filepath.Join(o.Dir, h.Settings)
			if SamePath(path, global) {
				p.shared = append(p.shared, h.Name+"'s "+global)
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
		add(h.Name, &item{
			file: File{Path: path, Kind: KindSettings},
			merge: func(old []byte) ([]byte, error) {
				out, kept, err := format(old, command, addLine)
				switch {
				case err != nil:
				case kept:
					p.keptLine = append(p.keptLine, path)
				case !addLine:
					p.keptLine = append(p.keptLine, global)
				}
				return out, err
			},
			sum: func(data []byte) (string, bool, error) {
				part, ok, err := settingsPart(data, command)
				if err != nil || !ok {
					return "", false, err
				}
				return checksumOf(part), true, nil
			},
			want: func(data []byte) string { return checksumOf(settingsWant(data, command, addLine)) },
		})
	}
	return p
}

// notes is what install says after the files: the status lines it left,
// the harnesses it skipped and the configs it left to another scope.
func (p *plan) notes() []string {
	o := p.o
	var notes []string
	if len(p.keptLine) > 0 {
		notes = append(notes, fmt.Sprintf("%s already sets a status line, so it was left as it is. To show the active looprail runs in it, have your status line script pass the JSON it reads on stdin to `%s statusline` too and print that line after its own, for example: input=$(cat); echo \"$(printf '%%s' \"$input\" | your-script) $(printf '%%s' \"$input\" | %s statusline)\"", p.keptLine[len(p.keptLine)-1], ShellCommand(o.Command), ShellCommand(o.Command)))
	}
	for _, name := range p.report.Skipped {
		notes = append(notes, name+" not found, skipped. Install it, then run looprail install again.")
	}
	if len(p.noProject) > 0 {
		notes = append(notes, fmt.Sprintf("%s has no project config file, so it is not registered here: looprail install --global registers it in the home directory.", joinNames(p.noProject)))
	}
	switch len(p.shared) {
	case 0:
	case 1:
		notes = append(notes, fmt.Sprintf("This project is the home directory, so %s is the global config: it is left to looprail install --global, and not registered for the project.", p.shared[0]))
	default:
		notes = append(notes, fmt.Sprintf("This project is the home directory, so %s are the global configs: they are left to looprail install --global, and not registered for the project.", joinNames(p.shared)))
	}
	if !o.Global {
		notes = append(notes, "The project registration runs looprail from PATH, so it needs to be on PATH wherever the harness starts it.")
		notes = append(notes, "A harness may ask you to trust the project before it starts a server from a project config file.")
	}
	return append(notes, "Restart the harness sessions to load the tools and the skill.")
}

// Install writes the registration, the skill and the extension for every
// harness it finds, each with its marker or its manifest entry, removes the
// files an older build wrote that this one no longer writes, and reports
// each file. A file that cannot be merged is left as it was and reported
// failed; the others are still written.
func Install(o Options) Report {
	p := newPlan(o)
	r := p.report
	r.Files = append(r.Files, p.failed...)
	stamps := map[string]ManifestEntry{}
	for _, it := range p.items {
		var out []byte
		merge := func(old []byte) ([]byte, error) {
			b, err := it.merge(old)
			out = b
			return b, err
		}
		it.file.Status, it.file.Error = write(it.file.Path, merge)
		if it.file.Status != Failed {
			if sum, ok, err := it.sum(out); err == nil && ok {
				stamps[it.file.Path] = ManifestEntry{Sum: sum, Kind: it.file.Kind, Scope: p.scope, Harnesses: slices.Clone(it.file.Harnesses)}
			}
		}
		r.Files = append(r.Files, it.file)
	}
	m := readManifest(o.Home)
	// forget is the manifest entries this build no longer writes that
	// install drops: a file gone, a file it removes, a config it leaves.
	var forget []string
	left := p.leftConfigs(m)
	forget = append(forget, left...)
	if !o.Global && o.Tombi == TombiNo {
		forget = append(forget, TombiPath(o))
	}
	for path := range p.retired(m) {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			forget = append(forget, path)
		}
	}
	for _, f := range p.stale(m) {
		if err := os.Remove(f.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			f.Status, f.Error = Failed, err.Error()
		} else {
			f.Status = Removed
			forget = append(forget, f.Path)
			os.Remove(filepath.Dir(f.Path))
		}
		r.Files = append(r.Files, f)
	}
	err := saveManifest(o.Home, func(m Manifest) {
		maps.Copy(m.Files, stamps)
		for _, path := range forget {
			delete(m.Files, path)
		}
	})
	if err != nil {
		// Without the manifest the JSON files still count as outdated, so
		// install has failed: an auto-update says so once a day, rather
		// than updating again on every command.
		r.Files = append(r.Files, File{Path: manifestPath(o.Home), Kind: KindManifest, Harnesses: []string{}, Status: Failed,
			Error: fmt.Sprintf("%v, so the JSON files will count as outdated", err)})
	}
	r.Notes = append(r.Notes, leftNotes(left)...)
	r.Notes = append(r.Notes, p.notes()...)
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
