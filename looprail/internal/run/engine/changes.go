package engine

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Changes is what agents changed and read, counted from their tool calls:
// the lines their edits added and removed, and how many distinct files they
// edited and read.
type Changes struct {
	Added       int `json:"added"`
	Removed     int `json:"removed"`
	FilesEdited int `json:"files_edited,omitempty"`
	FilesRead   int `json:"files_read"`
}

// String is the changes as a table shows them: "+12 -3, 4 files read", or
// "-" for none.
func (c *Changes) String() string {
	if c == nil || *c == (Changes{}) {
		return "-"
	}
	edited := ""
	if c.FilesEdited > 0 {
		edited = FilesEdited(c.FilesEdited) + ", "
	}
	return "+" + strconv.Itoa(c.Added) + " -" + strconv.Itoa(c.Removed) + ", " + edited + FilesRead(c.FilesRead)
}

// FilesEdited is a count of files edited: "1 file edited", "4 files edited".
func FilesEdited(n int) string {
	if n == 1 {
		return "1 file edited"
	}
	return strconv.Itoa(n) + " files edited"
}

// FilesRead is a count of files read: "1 file read", "4 files read".
func FilesRead(n int) string {
	if n == 1 {
		return "1 file read"
	}
	return strconv.Itoa(n) + " files read"
}

// Latest is the later of two run totals. Each count only grows, but the
// events of looprail steps running at once can arrive out of order, so it
// keeps the larger of each.
func Latest(a, b *Changes) *Changes {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return &Changes{Added: max(a.Added, b.Added), Removed: max(a.Removed, b.Removed), FilesEdited: max(a.FilesEdited, b.FilesEdited), FilesRead: max(a.FilesRead, b.FilesRead)}
}

// Change is what one finished tool call of an agent did, or one command of
// a shell step: the lines it added and removed, the files it edited and
// read, and the commands it ran.
type Change struct {
	Added, Removed int
	Edited         []string
	Read           []string
	Commands       []string
}

// FilesCap caps each list of a step's Files.
const FilesCap = 200

// Files is what a step's agents read and edited and the commands the step
// ran, over all its loops: the files once each, in the order first touched,
// relative to the step's working directory when inside it, and the commands
// in the order run. Each list keeps its first FilesCap entries and counts
// the rest it dropped.
type Files struct {
	Read            []string `json:"read,omitempty"`
	ReadDropped     int      `json:"read_dropped,omitempty"`
	Edited          []string `json:"edited,omitempty"`
	EditedDropped   int      `json:"edited_dropped,omitempty"`
	Commands        []string `json:"commands,omitempty"`
	CommandsDropped int      `json:"commands_dropped,omitempty"`
}

// capList appends v to list unless the list is full, when it counts it in
// dropped instead. It never writes to list's array, which the Files of
// earlier snapshots share.
func capList(list []string, dropped *int, v string) []string {
	if len(list) >= FilesCap {
		*dropped++
		return list
	}
	return append(slices.Clip(list), v)
}

// relTo is p relative to dir when p is an absolute path inside dir.
func relTo(dir, p string) string {
	if dir == "" || !filepath.IsAbs(p) {
		return p
	}
	r, err := filepath.Rel(dir, p)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return p
	}
	return r
}

// Tally counts the changes of a run, and of the runs its looprail steps run:
// a child's tally adds what it hears to its parent's too. Files edited and
// read count once each, however often and by whichever step.
type Tally struct {
	parent *Tally

	mu           sync.Mutex
	c            Changes
	edited, read map[string]bool
}

// NewTally makes a run's tally, under parent's when parent is set.
func NewTally(parent *Tally) *Tally {
	return &Tally{parent: parent, edited: map[string]bool{}, read: map[string]bool{}}
}

// Add counts one change.
func (t *Tally) Add(c Change) {
	for ; t != nil; t = t.parent {
		t.mu.Lock()
		t.c.Added += c.Added
		t.c.Removed += c.Removed
		for _, p := range c.Edited {
			if p = filepath.Clean(p); !t.edited[p] {
				t.edited[p] = true
				t.c.FilesEdited++
			}
		}
		for _, p := range c.Read {
			if p = filepath.Clean(p); !t.read[p] {
				t.read[p] = true
				t.c.FilesRead++
			}
		}
		t.mu.Unlock()
	}
}

// Total is what the tally counted, nil before anything.
func (t *Tally) Total() *Changes {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.c == (Changes{}) {
		return nil
	}
	c := t.c
	return &c
}
