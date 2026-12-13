package engine

import (
	"path/filepath"
	"slices"
	"sync"
)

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
