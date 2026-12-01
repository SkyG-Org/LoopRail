package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/lrp"
)

// pairFormats are the formats every fix has a before and an after file in.
var pairFormats = []string{"toml", "json"}

// Check fails when a migration guide and its migrator differ: a guide with
// no migrator, or a migrator with no guide; a guide whose steps' ids and
// marks are not its migrator's fixes, in order; a fix with no before and
// after pair in pairs, as <to>/<fix id>/before.toml and after.toml and the
// same in JSON; or a pair its fix does not turn one into the other. pairs
// is this package's testdata folder.
func Check(pairs fs.FS) error {
	guides, err := lrp.Migrations()
	if err != nil {
		return err
	}
	return check(guides, Migrators(), pairs)
}

func check(guides []lrp.Migration, ms []Migrator, pairs fs.FS) error {
	var errs []error
	for _, g := range guides {
		i := slices.IndexFunc(ms, func(m Migrator) bool { return m.To == g.To })
		if i < 0 {
			errs = append(errs, fmt.Errorf("migrations/%s.md has no migrator to %s", g.To, g.To))
			continue
		}
		if ms[i].From != g.From {
			errs = append(errs, fmt.Errorf("the migrator to %s is from %s, and migrations/%s.md from %s", g.To, ms[i].From, g.To, g.From))
		}
		errs = append(errs, checkSteps(g, ms[i])...)
	}
	for _, m := range ms {
		if !slices.ContainsFunc(guides, func(g lrp.Migration) bool { return g.To == m.To }) {
			errs = append(errs, fmt.Errorf("the migrator to %s has no guide, migrations/%s.md", m.To, m.To))
		}
		for _, f := range m.Fixes {
			for _, format := range pairFormats {
				if err := checkPair(pairs, m.To, f, format); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	return errors.Join(errs...)
}

// checkSteps compares a guide's steps with its migrator's fixes, by id,
// mark and order.
func checkSteps(g lrp.Migration, m Migrator) []error {
	var errs []error
	guide := "migrations/" + g.To + ".md"
	for _, s := range g.Steps {
		i := slices.IndexFunc(m.Fixes, func(f Fix) bool { return f.ID == s.ID })
		switch {
		case i < 0:
			errs = append(errs, fmt.Errorf("%s: step %s has no fix in the migrator to %s", guide, s.ID, m.To))
		case m.Fixes[i].Auto != s.Automatic:
			errs = append(errs, fmt.Errorf("%s: step %s is %s, and its fix %s", guide, s.ID, mark(s.Automatic), mark(m.Fixes[i].Auto)))
		}
	}
	for _, f := range m.Fixes {
		if !slices.ContainsFunc(g.Steps, func(s lrp.Step) bool { return s.ID == f.ID }) {
			errs = append(errs, fmt.Errorf("the migrator to %s: fix %s has no step in %s", m.To, f.ID, guide))
		}
	}
	var steps, fixes []string
	for _, s := range g.Steps {
		if slices.ContainsFunc(m.Fixes, func(f Fix) bool { return f.ID == s.ID }) {
			steps = append(steps, s.ID)
		}
	}
	for _, f := range m.Fixes {
		if slices.ContainsFunc(g.Steps, func(s lrp.Step) bool { return s.ID == f.ID }) {
			fixes = append(fixes, f.ID)
		}
	}
	if !slices.Equal(steps, fixes) {
		errs = append(errs, fmt.Errorf("%s lists its steps as %v, and the migrator to %s its fixes as %v", guide, steps, m.To, fixes))
	}
	return errs
}

func mark(auto bool) string {
	if auto {
		return "automatic"
	}
	return "by hand"
}

// checkPair runs the fix alone on its before file: it must find a place,
// and give the after file, which for a fix left by hand is the before file.
func checkPair(pairs fs.FS, to string, f Fix, format string) error {
	dir := path.Join(to, f.ID)
	before, err := fs.ReadFile(pairs, path.Join(dir, "before."+format))
	if err != nil {
		return fmt.Errorf("fix %s of %s has no before.%s: %w", f.ID, to, format, err)
	}
	after, err := fs.ReadFile(pairs, path.Join(dir, "after."+format))
	if err != nil {
		return fmt.Errorf("fix %s of %s has no after.%s: %w", f.ID, to, format, err)
	}
	d, err := Parse(path.Join(dir, "before."+format), before)
	if err != nil {
		return fmt.Errorf("fix %s of %s: %w", f.ID, to, err)
	}
	if len(f.Find(d)) == 0 {
		return fmt.Errorf("fix %s of %s finds nothing in before.%s", f.ID, to, format)
	}
	if _, _, err := Run(d, []Migrator{{To: to, Fixes: []Fix{f}}}); err != nil {
		return err
	}
	if got := d.String(); got != string(after) {
		return fmt.Errorf("fix %s of %s turns before.%s into\n%s\nnot after.%s:\n%s", f.ID, to, format, got, format, after)
	}
	return nil
}
