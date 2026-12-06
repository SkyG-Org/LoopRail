// Package migrate rewrites a looprail file to a later spec version where the
// change is mechanical, and names the places a person must change by hand.
//
// A Doc is the file as written, TOML or JSON. It edits the text itself, by
// the byte ranges a lossless scan of the file finds for each key, so every
// comment, blank line, key order, quoting and layout the edit does not touch
// stays as it was. What an edit writes is laid out plainly: a new key goes on
// its own line after the last key of its table, a new table at the end of its
// parent's tables, and a value set is written on one line in TOML, and
// indented as the file is in JSON. Removing a key or a table removes its own
// lines; a comment on a line of its own above a key stays, and one above a
// table header goes with the table.
//
// A Migrator holds the fixes that move a file from one breaking version to
// the next. Plan runs the migrators a file needs, in order, changing nothing
// on disk, and Write writes what a plan holds.
package migrate

import (
	"fmt"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/lrp"
)

// Migrator moves a file of From, or any version below To, to To.
type Migrator struct {
	To    string
	From  string
	Fixes []Fix
}

// Fix is one change a migrator makes. Find lists the places the fix applies
// to. An automatic fix changes each with Apply, which says what it did; the
// places of a fix that is not automatic are left for a person.
type Fix struct {
	ID    string
	Auto  bool
	Find  func(*Doc) []Place
	Apply func(*Doc, Place) (note string)
}

// Place is where a fix applies: the key it names, the line that key is on
// and, for a fix left by hand, what is there and what to do.
type Place struct {
	Key  Key
	Line int
	Note string
}

var migrators = byTo(v1_0_0, v1_1_0)

func byTo(ms ...Migrator) map[string]Migrator {
	out := map[string]Migrator{}
	for _, m := range ms {
		out[m.To] = m
	}
	return out
}

// Migrators lists every migrator, by the version it goes to.
func Migrators() []Migrator {
	var out []Migrator
	for _, m := range migrators {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b Migrator) int { return compareVersions(a.To, b.To) })
	return out
}

// Path is the migrators a file at from runs, in order, to reach to: one for
// each migration guide between them. When the last guide stops below to, as
// a version that broke nothing does, one more sets spec_version to to, so a
// file that is moved at all is moved to to. A file no guide moves stays.
func Path(from, to string) ([]Migrator, error) {
	guides, err := lrp.MigrationsBetween(from, to)
	if err != nil {
		return nil, err
	}
	var out []Migrator
	for _, g := range guides {
		m, ok := migrators[g.To]
		if !ok {
			return nil, fmt.Errorf("no migrator goes to %s; migrations/%s.md says how to move a file there by hand", g.To, g.To)
		}
		out = append(out, m)
	}
	if last := len(out) - 1; last >= 0 && compareVersions(out[last].To, to) < 0 {
		out = append(out, Migrator{From: out[last].To, To: to, Fixes: []Fix{specVersion(to)}})
	}
	return out, nil
}

// Change is one place a migrator changed, or left for a person.
type Change struct {
	Fix  string `json:"fix"`
	Key  string `json:"key"`
	Line int    `json:"line"`
	Note string `json:"note,omitempty"`

	key Key
}

// Run runs each migrator on the output of the one before. A change's line is
// the line in d after the last migrator.
func Run(d *Doc, chain []Migrator) (changes, byHand []Change, err error) {
	from, _ := d.GetString(specVersionKey)
	for _, m := range chain {
		for _, f := range m.Fixes {
			for _, p := range f.Find(d) {
				c := Change{Fix: f.ID, Key: p.Key.String(), Line: p.Line, Note: p.Note, key: p.Key}
				if !f.Auto {
					byHand = append(byHand, c)
					continue
				}
				c.Note = f.Apply(d, p)
				if err := d.takeErr(); err != nil {
					return nil, nil, fmt.Errorf("%s: fix %s at %s: %w", m.To, f.ID, c.Key, err)
				}
				// Each hop sets spec_version again, and the file sees one
				// change, from the version it had to the last.
				if i := slices.IndexFunc(changes, func(o Change) bool { return o.Fix == specVersionFix && c.Fix == specVersionFix }); i >= 0 {
					to, _ := d.GetString(specVersionKey)
					changes[i].Note = specVersionNote(from, to)
					continue
				}
				changes = append(changes, c)
			}
		}
	}
	for _, cs := range [][]Change{changes, byHand} {
		for i := range cs {
			if l := d.Line(cs[i].key); l > 0 {
				cs[i].Line = l
			}
		}
	}
	return changes, byHand, nil
}
