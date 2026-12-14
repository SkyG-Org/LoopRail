package simple

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Head is the identity line of the page's header, as the Expert page's
// header draws it: the run id beside the looprail's name, the run's title,
// and a chip for each path the run has, which the page's script copies.
type Head struct {
	// RunID is the run's id, from its folder, and Short its first seven
	// characters; both empty before the run has a folder.
	RunID, Short string
	// Title is the run's title a person or its operator set; empty while
	// it has none, and the header shows the looprail's name alone.
	Title string
	// Retitle says a person may set the run's title from the page.
	Retitle bool
	Chips   []PathChip
}

// PathChip is a chip of the header: its name, what it names, its absolute
// path, and that path relative to the folder the run started in.
type PathChip struct {
	Chip, What, Path, Rel string
}

// runHash is the hash a run folder's name ends with.
var runHash = regexp.MustCompile(`-([0-9a-f]{12})$`)

// runID is the run's id, from its folder dir: the hash its name ends with,
// else the whole name, as looprail.chips.runId in
// ../../ts/common/live-chips.ts says. The two follow the cases of
// ../../ts/common/head.cases.json.
func runID(dir string) string {
	name := strings.TrimRight(dir, `/\`)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if m := runHash.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return name
}

// relative is path as the header shows it, as looprail.chips.relative in
// ../../ts/common/live-chips.ts says: relative to root, the folder the run started
// in, or its last two parts after …/ when it lies outside root or the page
// was not told it. The two follow the cases of ../../ts/common/head.cases.json,
// and the page's script reads the result from data-rel.
func relative(path, root string) string {
	if root != "" {
		r := strings.TrimRight(root, `/\`)
		if path == r {
			return "."
		}
		if strings.HasPrefix(path, r) && len(path) > len(r) && strings.ContainsRune(`/\`, rune(path[len(r)])) {
			return path[len(r)+1:]
		}
	}
	if parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' }); len(parts) > 2 {
		return "…/" + strings.Join(parts[len(parts)-2:], "/")
	}
	return path
}

// head is the header's identity line.
func (b *builder) head() Head {
	var h Head
	h.RunID = runID(b.run.Dir)
	h.Short = h.RunID
	if len(h.Short) > 7 {
		h.Short = h.Short[:7]
	}
	h.Title, h.Retitle = b.run.Title, b.Retitle
	if b.Title != nil {
		h.Title = *b.Title
	}
	var checkpoint string
	if b.run.Dir != "" && b.run.Checkpoint != "" {
		checkpoint = filepath.Join(b.run.Dir, filepath.FromSlash(b.run.Checkpoint))
	}
	var toml string
	if d := b.run.Design; d != nil {
		toml = d.Path
	}
	for _, c := range []PathChip{
		{Chip: "toml", What: "the looprail file", Path: toml},
		{Chip: "run", What: "the run folder", Path: b.run.Dir},
		{Chip: "checkpoint", What: "the checkpoint", Path: checkpoint},
	} {
		if c.Path == "" {
			continue
		}
		c.Rel = relative(c.Path, b.Root)
		h.Chips = append(h.Chips, c)
	}
	return h
}
