package migrate

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Result is a plan of one or more files, and once written, what writing did.
// It is what `looprail migrate --json`, the MCP tools and the migrate event
// share. To is the target, the spec version the files move toward: a file
// moves only by the migration guides up to it, so each rewritten file's own
// To says the version it declares once written, which may be below this.
type Result struct {
	To    string `json:"to"`
	Files []File `json:"files"`
}

type Status string

const (
	// Rewrite is a file the migrators rewrite.
	Rewrite Status = "rewrite"
	// Current is a file this looprail reads as it is.
	Current Status = "current"
	// Newer is a file of a spec above the target, which no migrator takes
	// back.
	Newer Status = "newer"
	// Failed is a file that could not be read or planned.
	Failed Status = "failed"
)

// File is the plan of one file. To, Hops, Before, After and Diff are set
// when it changes: To is the spec version it declares once rewritten, that
// of the last guide in Hops. Loads lists what fails when After is loaded at
// To. The fields after Error say what Write did.
type File struct {
	Path    string   `json:"path"`
	From    string   `json:"from,omitempty"`
	Status  Status   `json:"status"`
	To      string   `json:"to,omitempty"`
	Hops    []string `json:"hops,omitempty"`
	RunBy   []RunBy  `json:"run_by,omitempty"`
	Changes []Change `json:"changes,omitempty"`
	ByHand  []Change `json:"by_hand,omitempty"`
	Loads   []string `json:"load_errors,omitempty"`
	Before  string   `json:"before,omitempty"`
	After   string   `json:"after,omitempty"`
	Diff    string   `json:"diff,omitempty"`
	Error   string   `json:"error,omitempty"`

	Written     bool   `json:"written,omitempty"`
	Backup      string `json:"backup,omitempty"`
	Tracked     bool   `json:"tracked,omitempty"`
	Uncommitted bool   `json:"uncommitted,omitempty"`
	WriteError  string `json:"write_error,omitempty"`
}

// RunBy is a looprail step that runs the file: the file it is in and its
// name.
type RunBy struct {
	File string `json:"file"`
	Step string `json:"step"`
}

// Options says where to plan to. To is the target, the one this looprail
// reads when empty: a file moves by the guides up to it. Base is the folder a looprail step's path
// is relative to, the working directory when empty, as for looprail run.
type Options struct {
	To   string
	Base string
}

// Plan plans the file at target, or every looprail file under the folder
// target, with each file a looprail step of those runs, each once. It
// changes nothing.
func Plan(target string, opts Options) (*Result, error) {
	if opts.To == "" {
		opts.To = spec.Version
	}
	if _, err := spec.ParseVersion(opts.To); err != nil {
		return nil, fmt.Errorf("to: %w", err)
	}
	if opts.Base == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		opts.Base = wd
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	files := []string{target}
	if info.IsDir() {
		if files, err = looprailFiles(target); err != nil {
			return nil, err
		}
	}
	p := &planner{opts: opts, seen: map[string]int{}, res: &Result{To: opts.To}}
	for _, f := range files {
		p.plan(f, nil)
	}
	return p.res, nil
}

// ownTestdata is this package's testdata folder, from the top of the repo.
// It holds the looprails of past spec versions as they were written, which
// the migrators are tested against and must never be migrated.
const ownTestdata = "looprail/internal/spec/migrate/testdata"

// looprailFiles lists the .toml and .json files under dir that declare a
// spec_version. It leaves out the folders whose names start with a dot, such
// as .git, .worktrees and run folders, but walks .agents, which holds a
// project's own looprails. It leaves out this package's testdata too, unless
// dir is inside it.
func looprailFiles(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if path == dir {
				return nil
			}
			if strings.HasPrefix(e.Name(), ".") && e.Name() != ".agents" {
				return filepath.SkipDir
			}
			if isOwnTestdata(path) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".toml" && ext != ".json" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Contains(data, []byte("spec_version")) {
			return nil
		}
		if d, err := Parse(path, data); err == nil && !d.Has(Key{"metadata", "spec_version"}) {
			return nil
		}
		out = append(out, path)
		return nil
	})
	return out, err
}

// isOwnTestdata says whether the folder dir is this package's testdata.
func isOwnTestdata(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	return strings.HasSuffix(filepath.ToSlash(abs), "/"+ownTestdata)
}

type planner struct {
	opts Options
	seen map[string]int
	res  *Result
}

func (p *planner) plan(path string, by *RunBy) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	if i, ok := p.seen[abs]; ok {
		if by != nil {
			p.res.Files[i].RunBy = append(p.res.Files[i].RunBy, *by)
		}
		return
	}
	p.seen[abs] = len(p.res.Files)
	f, d := p.planFile(path)
	if by != nil {
		f.RunBy = []RunBy{*by}
	}
	p.res.Files = append(p.res.Files, f)
	if d == nil {
		return
	}
	for _, r := range runs(d) {
		child := r.path
		if !filepath.IsAbs(child) {
			child = filepath.Join(p.opts.Base, child)
		}
		p.plan(child, &RunBy{File: path, Step: r.step})
	}
}

type run struct{ step, path string }

// runs lists the looprail steps of d, in file order, with the path each
// names.
func runs(d *Doc) []run {
	var out []run
	for _, name := range d.Keys(Key{"step"}) {
		for i := range d.Len(Key{"step", name}) {
			s := Key{"step", name, i}
			kind, _ := d.GetString(s.Add("kind"))
			path, ok := d.GetString(s.Add("looprail"))
			if kind == spec.KindLooprail && ok && path != "" {
				out = append(out, run{name, path})
			}
		}
	}
	return out
}

// planFile plans one file, and returns its Doc as read so the looprails it
// runs can be followed.
func (p *planner) planFile(path string) (File, *Doc) {
	f := File{Path: path, Status: Failed}
	data, err := os.ReadFile(path)
	if err != nil {
		f.Error = err.Error()
		return f, nil
	}
	d, err := Parse(path, data)
	if err != nil {
		f.Error = err.Error()
		return f, nil
	}
	from, ok := d.GetString(Key{"metadata", "spec_version"})
	if !ok {
		f.Error = path + " declares no spec_version in [metadata]"
		return f, d
	}
	f.From = from
	if _, err := spec.ParseVersion(from); err != nil {
		f.Error = fmt.Sprintf("%s: spec_version: %v", path, err)
		return f, d
	}
	if compareVersions(from, p.opts.To) > 0 {
		f.Status = Newer
		return f, d
	}
	chain, err := Path(from, p.opts.To)
	if err != nil {
		f.Error = err.Error()
		return f, d
	}
	if len(chain) == 0 {
		f.Status = Current
		return f, d
	}
	work, _ := Parse(path, data)
	f.Changes, f.ByHand, err = Run(work, chain)
	if err != nil {
		f.Error = err.Error()
		return f, d
	}
	for _, m := range chain {
		f.Hops = append(f.Hops, m.To)
	}
	f.To = f.Hops[len(f.Hops)-1]
	f.Status = Rewrite
	f.Before, f.After = string(data), work.String()
	f.Diff = unifiedDiff(path, f.Before, f.After)
	f.Loads = loadErrors(path, work, f.Reaches())
	return f, d
}

// loadErrors loads the migrated file alone, as this looprail would, when it
// reads the version the file now declares.
func loadErrors(path string, d *Doc, to string) []string {
	tv, _ := spec.ParseVersion(to)
	rv, _ := spec.ParseVersion(spec.Version)
	if !tv.SupportedBy(rv) {
		return nil
	}
	_, err := spec.Parse(d.Bytes(), spec.Source{Path: path, Dir: filepath.Dir(path), JSON: d.JSON()})
	if err == nil {
		return nil
	}
	var errs spec.Errors
	if !errors.As(err, &errs) {
		return []string{err.Error()}
	}
	var out []string
	for _, e := range errs {
		out = append(out, e.Error())
	}
	return out
}

func compareVersions(a, b string) int {
	va, errA := spec.ParseVersion(a)
	vb, errB := spec.ParseVersion(b)
	if errA != nil || errB != nil {
		return strings.Compare(a, b)
	}
	return va.Compare(vb)
}

// OlderMajor tells whether the plan rewrites a file of an older spec major
// than it moves the files to. A file of the same major, older only in its
// minor, loads as it is unless a breaking minor changed what it uses.
func (r *Result) OlderMajor() bool {
	to, err := spec.ParseVersion(r.To)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(r.Files, func(f File) bool {
		v, err := spec.ParseVersion(f.From)
		return f.Status == Rewrite && err == nil && v.Major < to.Major
	})
}

// StepPaths names, for each file a looprail step runs, the step that runs it
// as a path from the first file that runs it, such as code/review, through
// the first step that runs each file. A file no step runs has an empty path,
// and a file the looprail on stdin runs, which RunBy names -, has the step's
// name alone. When files run each other, the one the plan reached first
// started them, and has an empty path.
func (r *Result) StepPaths() map[string]string {
	by := map[string]RunBy{}
	for _, f := range r.Files {
		if len(f.RunBy) > 0 {
			by[f.Path] = f.RunBy[0]
		}
	}
	// In plan order, the first file of a cycle found is the one the plan
	// reached first, so the cycle is cut there.
	for _, f := range r.Files {
		seen := map[string]bool{}
		for p := f.Path; !seen[p]; {
			seen[p] = true
			b, ok := by[p]
			if !ok {
				break
			}
			if b.File == f.Path {
				delete(by, f.Path)
				break
			}
			p = b.File
		}
	}
	out := map[string]string{}
	for _, f := range r.Files {
		var parts []string
		seen := map[string]bool{}
		for p := f.Path; !seen[p]; {
			seen[p] = true
			b, ok := by[p]
			if !ok {
				break
			}
			parts = append([]string{b.Step}, parts...)
			p = b.File
		}
		out[f.Path] = strings.Join(parts, "/")
	}
	return out
}

// Mends tells whether the plan is worth offering for files that do not
// load: it moves a file of an older major, or every file it rewrites loads
// once rewritten. A file of the current major that fails for another reason
// is not mended by moving its spec_version.
func (r *Result) Mends() bool {
	return r.OlderMajor() || !slices.ContainsFunc(r.Files, func(f File) bool { return f.Status == Rewrite && len(f.Loads) > 0 })
}

// Reaches is the spec version the file declares once rewritten, its To. A
// file not rewritten keeps its own.
func (f File) Reaches() string {
	if f.To == "" {
		return f.From
	}
	return f.To
}

// Reaches is the spec version the files the plan rewrites declare once
// written: that of the last guide at or below To, the same for each. A plan
// that rewrites nothing reaches To.
func (r *Result) Reaches() string {
	for _, f := range r.Files {
		if f.Status == Rewrite {
			return f.Reaches()
		}
	}
	return r.To
}

// Reason says why an update to the spec version to leaves the file as it
// is: for a file above to, that no migrator takes it back, and for one that
// could not be read or planned, its error, or that no reason was recorded
// when it has none. It is empty for any other file.
func (f File) Reason(to string) string {
	switch f.Status {
	case Newer:
		return "above " + to + ": no migrator takes a file back"
	case Failed:
		return cmp.Or(f.Error, "no reason was recorded")
	}
	return ""
}
