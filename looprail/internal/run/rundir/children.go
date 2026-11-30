package rundir

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ChildRun is the run folder of a looprail step of a run, inside the run's
// folder: its record, its path relative to the run folder, with slashes,
// the prefix its steps show under in the run, as code[0]/, and that prefix
// with the loop of each looprail step in it, as code@2[0]/, which the step
// events' loop_path has.
type ChildRun struct {
	State  State
	Rel    string
	Prefix string
	Looped string
}

// ChildRuns are the run folders of the looprail steps of the run folder
// dir, recursively: for each step the run of each of its loops, oldest
// first, or the run of each item of each loop, each followed by its own.
// A folder with no record is left out.
func ChildRuns(dir string) []ChildRun {
	return childRuns(dir, "", "", "")
}

func childRuns(root, rel, prefix, looped string) []ChildRun {
	var out []ChildRun
	steps, _ := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel), "steps"))
	for _, s := range steps {
		name, err := url.PathUnescape(s.Name())
		if err != nil || !s.IsDir() {
			continue
		}
		for _, loop := range loopFolders(filepath.Join(root, filepath.FromSlash(rel), "steps", s.Name())) {
			base := path.Join(rel, "steps", s.Name(), strconv.Itoa(loop))
			at := looped + name + "@" + strconv.Itoa(loop)
			found := []ChildRun{{Rel: path.Join(base, "run"), Prefix: prefix + name + "/", Looped: at + "/"}}
			items, _ := os.ReadDir(filepath.Join(root, filepath.FromSlash(base), "items"))
			slices.SortFunc(items, func(a, b os.DirEntry) int { return byNumber(a.Name(), b.Name()) })
			for _, it := range items {
				found = append(found, ChildRun{Rel: path.Join(base, "items", it.Name(), "run"), Prefix: prefix + name + "[" + it.Name() + "]/",
					Looped: at + "[" + it.Name() + "]/"})
			}
			for _, c := range found {
				st, err := Read(filepath.Join(root, filepath.FromSlash(c.Rel)))
				if err != nil {
					continue
				}
				c.State = st
				out = append(out, c)
				out = append(out, childRuns(root, c.Rel, c.Prefix, c.Looped)...)
			}
		}
	}
	return out
}

// loopFolders are the numbers of the loop folders of a step's folder, in
// order.
func loopFolders(dir string) []int {
	entries, _ := os.ReadDir(dir)
	var out []int
	for _, e := range entries {
		if n, err := strconv.Atoi(e.Name()); err == nil && e.IsDir() {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// byNumber orders two folder names by their numbers, and any other name
// after them by its text.
func byNumber(a, b string) int {
	x, errA := strconv.Atoi(a)
	y, errB := strconv.Atoi(b)
	switch {
	case errA == nil && errB == nil:
		return x - y
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	}
	return strings.Compare(a, b)
}
