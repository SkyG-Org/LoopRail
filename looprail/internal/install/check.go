package install

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Check compares the install in one scope with what this build writes. It
// reads and hashes only: it merges nothing, writes nothing and asks no
// network. The report lists each file that is outdated, missing or to
// remove, and says whether the scope is installed and outdated. A scope is
// outdated only when it is installed: a harness config registers looprail
// there, or the manifest lists files install wrote there. A stray marked
// file alone does not make a scope installed.
func Check(o Options) Report {
	p := newPlan(o)
	m := readManifest(o.Home)
	r := p.report
	r.Files = []File{}
	installed := false
	for _, e := range m.Files {
		if e.Scope == p.scope {
			installed = true
			break
		}
	}
	for _, it := range p.items {
		f, registers := it.check(m)
		installed = installed || registers
		if f.Status != Unchanged {
			r.Files = append(r.Files, f)
		}
	}
	for _, f := range p.stale(m) {
		f.Status = ToRemove
		r.Files = append(r.Files, f)
	}
	r.Notes = append(r.Notes, leftNotes(p.leftConfigs(m))...)
	outdated := installed && len(r.Files) > 0
	r.Installed, r.Outdated = &installed, &outdated
	r.Update = UpdateCommand(o.Global)
	return r
}

// UpdateCommand is the command that brings the install of a scope up to
// date: the global one, or the project's.
func UpdateCommand(global bool) string {
	if global {
		return "looprail install --global"
	}
	return "looprail install"
}

// check compares one file with what this build writes. registers says it
// is a harness config that holds looprail's entry.
func (it *item) check(m Manifest) (File, bool) {
	f := it.file
	data, err := os.ReadFile(it.file.Path)
	if errors.Is(err, fs.ErrNotExist) {
		f.Status = Missing
		return f, false
	}
	if err != nil {
		f.Status, f.Reason = Outdated, err.Error()
		return f, false
	}
	have, found, err := it.sum(data)
	switch {
	case err != nil:
		f.Status, f.Reason = Outdated, err.Error()
		return f, false
	case !found:
		f.Status = Missing
		return f, false
	}
	stamp, held := "", false
	if it.marker != nil {
		stamp, held = it.marker(data)
	}
	if e, ok := m.Files[it.file.Path]; ok && !held {
		stamp = e.Sum
	}
	f.Status = Outdated
	switch {
	case stamp == "":
		f.Reason = ReasonNoMarker
	case stamp != have:
		f.Reason = ReasonEdited
	case have != it.want(data):
		f.Reason = ReasonOlder
	default:
		f.Status = Unchanged
	}
	return f, it.config
}

// staleScanLimit is how much of a file stale reads to find a marker: the
// marker is the first line, or follows a short front matter.
const staleScanLimit = 8 << 10

// planned is the paths of the files this build writes in this scope.
func (p *plan) planned() map[string]bool {
	planned := map[string]bool{}
	for _, it := range p.items {
		planned[filepath.Clean(it.file.Path)] = true
	}
	return planned
}

// retired is the manifest's entries for this scope that this build no
// longer writes. An entry of a harness install does not find is kept, as
// that harness's files are; one of a harness this build no longer knows is
// retired. The tombi.toml entry is never one: whether install writes it is
// the project's choice, which --tombi=no drops.
func (p *plan) retired(m Manifest) map[string]ManifestEntry {
	planned := p.planned()
	found := func(h string) bool { return !slices.Contains(p.report.Skipped, h) }
	out := map[string]ManifestEntry{}
	for path, e := range m.Files {
		if e.Scope != p.scope || planned[filepath.Clean(path)] || e.Kind == KindTombi {
			continue
		}
		if len(e.Harnesses) > 0 && !slices.ContainsFunc(e.Harnesses, found) {
			continue
		}
		out[path] = e
	}
	return out
}

// wholeFile says whether install writes files of kind whole, so it may
// delete one; it only merges its entry into a config, which it never
// deletes.
func wholeFile(kind string) bool { return kind == KindSkill || kind == KindExtension }

// leftConfigs is the configs the manifest lists for this scope that hold
// looprail's entry and that this build no longer writes. They are the
// user's files too, so install leaves them and says so.
func (p *plan) leftConfigs(m Manifest) []string {
	var out []string
	for path, e := range p.retired(m) {
		if wholeFile(e.Kind) {
			continue
		}
		if _, err := os.Lstat(path); err == nil {
			out = append(out, path)
		}
	}
	slices.Sort(out)
	return out
}

// leftNotes is what install says of the configs it leaves.
func leftNotes(paths []string) []string {
	var out []string
	for _, path := range paths {
		out = append(out, fmt.Sprintf("%s was written by an older looprail install, and this looprail no longer writes it: remove its %s entry by hand if no harness uses it.", path, ServerName))
	}
	return out
}

// stale is the files install wrote in this scope that this build no longer
// writes: a file the manifest lists for this scope, or one in the looprail
// folder of a skill or extension of a harness install finds, that carries
// the marker, or that holds no comments and the manifest lists for this
// scope. A file that carries neither is never one, a config is never one,
// and a harness install does not find keeps its files.
func (p *plan) stale(m Manifest) []File {
	planned := p.planned()
	var out []File
	seen := map[string]bool{}
	consider := func(path, kind string, listed bool, harnesses []string) {
		path = filepath.Clean(path)
		if planned[path] || seen[path] {
			return
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return
		}
		_, _, comments := commentStyle(path)
		if !(listed && !comments) && !hasMarker(path) {
			return
		}
		seen[path] = true
		out = append(out, File{Path: path, Kind: kind, Harnesses: harnesses})
	}
	retired := p.retired(m)
	paths := slices.Sorted(maps.Keys(retired))
	for _, path := range paths {
		if e := retired[path]; wholeFile(e.Kind) {
			consider(path, e.Kind, true, append([]string{}, e.Harnesses...))
		}
	}
	for _, dir := range p.dirs {
		kind := KindExtension
		if slices.ContainsFunc(p.items, func(it *item) bool {
			return it.file.Kind == KindSkill && filepath.Dir(it.file.Path) == dir
		}) {
			kind = KindSkill
		}
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if path != dir && (d.Name() == "node_modules" || d.Name()[0] == '.') {
					return filepath.SkipDir
				}
				return nil
			}
			e, listed := m.Files[path]
			consider(path, kind, listed && e.Scope == p.scope, []string{})
			return nil
		})
	}
	return out
}

// hasMarker says whether the file at path carries the marker near its top.
func hasMarker(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head, _ := io.ReadAll(io.LimitReader(f, staleScanLimit))
	return readMarker(head) != ""
}
