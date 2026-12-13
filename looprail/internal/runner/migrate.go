package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
	"github.com/SkyG-Org/Looprail/looprail/lrp"
)

// The values of Options.Migrate: whether a run of a looprail of an older
// spec major updates the files before it starts.
const (
	// MigrateNever asks nobody and writes nothing: the run fails, naming
	// the files and the command that updates them.
	MigrateNever = ""
	// MigrateAsk offers the update to a person, when the front end can ask.
	MigrateAsk = "ask"
	// MigrateAuto updates the files without asking, when no step is left by
	// hand.
	MigrateAuto = "auto"
)

// migrater is a front end that offers to update the files of an older spec
// major before the run starts: it sends the migrate event and calls try with
// each update the person replies with, until try finds no error, and gives
// ErrCancelled when the person cancels.
type migrater interface {
	Migrate(ctx context.Context, ev events.Migrate, try func(events.MigrateChoice) []events.Error) error
}

// migratedSender is a front end that shows what an update of the files
// wrote.
type migratedSender interface {
	Migrated(ev events.Migrated)
}

// olderSender is a front end that shows why a run of an older spec major
// did not start, since nobody was offered to update its files.
type olderSender interface {
	OlderSpec(message string, ev events.Migrate)
}

// planMigration plans every file the run would load when the looprail, or a
// looprail it runs, declares an older spec major, or an older minor whose
// update makes it load, and is nil when none does.
// parsed is the looprail when it parsed, which names the looprails it runs
// when it came on stdin.
func planMigration(data []byte, src spec.Source, parsed *spec.File) *migrate.Result {
	if src.Path != "" {
		res, err := migrate.Plan(src.Path, migrate.Options{Base: "."})
		if err != nil || !slices.ContainsFunc(res.Files, rewrites) || !res.Mends() {
			return nil
		}
		return res
	}
	res := &migrate.Result{To: spec.Version}
	if f, after := planStdin(data); f != nil {
		res.Files = append(res.Files, *f)
		if parsed == nil {
			parsed, _ = spec.Parse(after, src)
		}
	}
	if parsed != nil {
		seen := map[string]int{}
		for _, s := range parsed.Steps {
			if s.Kind != spec.KindLooprail {
				continue
			}
			path := s.Looprail
			if !filepath.IsAbs(path) {
				path = filepath.Join(".", path)
			}
			by := []migrate.RunBy{{File: "-", Step: s.Name}}
			child, err := migrate.Plan(path, migrate.Options{Base: "."})
			if err != nil {
				addPlanned(res, seen, migrate.File{Path: path, Status: migrate.Failed, Error: err.Error(), RunBy: by})
				continue
			}
			for _, f := range child.Files {
				if len(f.RunBy) == 0 {
					f.RunBy = by
				}
				addPlanned(res, seen, f)
			}
		}
	}
	if !slices.ContainsFunc(res.Files, rewrites) {
		return nil
	}
	return res
}

// addPlanned adds f to the plan res, or, when a step before already runs
// the same file, which seen holds by its absolute path, adds the steps that
// run f to that file's.
func addPlanned(res *migrate.Result, seen map[string]int, f migrate.File) {
	abs, err := filepath.Abs(f.Path)
	if err != nil {
		abs = f.Path
	}
	i, ok := seen[abs]
	if !ok {
		seen[abs] = len(res.Files)
		res.Files = append(res.Files, f)
		return
	}
	for _, by := range f.RunBy {
		if !slices.Contains(res.Files[i].RunBy, by) {
			res.Files[i].RunBy = append(res.Files[i].RunBy, by)
		}
	}
}

// planStdin plans the looprail on stdin, in memory, when it declares an
// older spec major, with the guides it goes through, and returns it as the
// migrators leave it, which names the looprails it runs.
func planStdin(data []byte) (*migrate.File, []byte) {
	d, err := migrate.Parse("", data)
	if err != nil {
		return nil, nil
	}
	from, ok := d.GetString(migrate.Key{"metadata", "spec_version"})
	if !ok || !versionOfOlderMajor(from) {
		return nil, nil
	}
	f := &migrate.File{Path: "-", From: from, Status: migrate.Rewrite}
	if chain, err := migrate.Path(from, spec.Version); err == nil {
		f.Changes, f.ByHand, _ = migrate.Run(d, chain)
		for _, m := range chain {
			f.Hops = append(f.Hops, m.To)
		}
		if len(f.Hops) > 0 {
			f.To = f.Hops[len(f.Hops)-1]
		}
	}
	return f, d.Bytes()
}

func rewrites(f migrate.File) bool { return f.Status == migrate.Rewrite }

// versionOfOlderMajor says the spec version is of a major older than the
// one this looprail reads.
func versionOfOlderMajor(version string) bool {
	v, err := spec.ParseVersion(version)
	cur, _ := spec.ParseVersion(spec.Version)
	return err == nil && v.Major < cur.Major
}

// MigrateEvent is the offer to update the files of the plan res, for a run
// of the looprail file, - for the one on stdin: the oldest spec version
// among the files the migrators rewrite, and each such file, with the step
// that runs it, its counts, its diff and each place left by hand with its
// guide's step; and a warning for each file that will not load once
// updated, with the step that runs it and why. It runs nothing and touches
// no file: NoteWrites adds what writing each file meets.
func MigrateEvent(res *migrate.Result, file string) events.Migrate {
	ev := events.Migrate{Event: "migrate", File: file, To: res.Reaches()}
	steps := res.StepPaths()
	for _, f := range res.Files {
		if w, ok := MigrateWarning(f, steps[f.Path], res.To); ok {
			ev.Warnings = append(ev.Warnings, w)
		}
		if !rewrites(f) {
			continue
		}
		if ev.From == "" || olderVersion(f.From, ev.From) {
			ev.From = f.From
		}
		mf := events.MigrateFile{Path: f.Path, Version: f.From, Step: steps[f.Path],
			Automatic: len(f.Changes), ByHand: len(f.ByHand)}
		if f.After != f.Before {
			mf.Diff = f.Diff
		}
		texts := guideSteps(f.From, res.To)
		for _, c := range f.ByHand {
			mf.Places = append(mf.Places, events.MigratePlace{Fix: c.Fix, Text: cmp.Or(texts[c.Fix], c.Note), Field: c.Key, Line: c.Line})
		}
		ev.Files = append(ev.Files, mf)
	}
	return ev
}

// MigrateWarning is the warning of the file f of a plan to the spec version
// to, run by the step, when f will not load once the files are updated:
// it is above to, it could not be planned, or it is rewritten and still
// fails to load.
func MigrateWarning(f migrate.File, step, to string) (events.MigrateWarning, bool) {
	w := events.MigrateWarning{Path: f.Path, Step: step, Version: f.From}
	switch {
	case f.Status == migrate.Newer:
		w.Kind, w.Messages = events.WarnNewer, []string{f.Reason(to)}
	case f.Status == migrate.Failed:
		w.Kind, w.Messages = events.WarnFailed, []string{f.Reason(to)}
	case rewrites(f) && len(f.Loads) > 0:
		w.Kind, w.Messages = events.WarnDoesNotLoad, f.Loads
	default:
		return w, false
	}
	return w, true
}

// olderVersion says the spec version a is lower than b. A version that does
// not parse is older than none, and every one that parses is older than it.
func olderVersion(a, b string) bool {
	v, err := spec.ParseVersion(a)
	if err != nil {
		return false
	}
	w, err := spec.ParseVersion(b)
	return err != nil || v.Compare(w) < 0
}

// NoteWrites adds to each file of ev, but the looprail on stdin, what
// writing it meets: whether git tracks it and it has changes not yet
// committed, the copy it would get and whether it can be written. It runs
// git and makes a file beside each, so only an offer that can write calls
// it.
func NoteWrites(ev *events.Migrate) {
	for i := range ev.Files {
		f := &ev.Files[i]
		if f.Path == "-" {
			continue
		}
		tracked, dirty := migrate.GitState(f.Path)
		f.Tracked, f.Dirty = new(tracked), new(dirty)
		if !tracked {
			f.Backup = migrate.BackupPath(f.Path, f.Version)
		}
		f.Writable = new(migrate.Writable(f.Path) == nil)
	}
}

// guideSteps is the text of each step of the guides from one version to
// another, by its fix id.
func guideSteps(from, to string) map[string]string {
	out := map[string]string{}
	guides, err := lrp.MigrationsBetween(from, to)
	if err != nil {
		return out
	}
	for _, g := range guides {
		for _, s := range g.Steps {
			out[s.ID] = s.Text
		}
	}
	return out
}

// offerMigration updates the files of the plan res, as opts and the front
// end allow, before the run loads them. It says whether the files were
// updated so the run goes on and loads them again, and otherwise the exit
// code the run ends with, having said why on stderr.
func offerMigration(ctx context.Context, opts Options, res *migrate.Result, front Front, stderr io.Writer) (bool, int) {
	file := opts.Path
	if FromStdin(file) {
		file = "-"
	}
	ev := MigrateEvent(res, file)
	fail := func(msg string) (bool, int) {
		fmt.Fprintf(stderr, "looprail: %s\n", msg)
		return false, 2
	}
	// refuse fails the run nobody was offered the update of: stderr says
	// why, each file and what to do next, and the front end gets the error
	// with what updating the files would do.
	refuse := func(why, next string) (bool, int) {
		if o, ok := front.(olderSender); ok {
			o.OlderSpec(strings.TrimSuffix(why+". "+next, ". "), ev)
		}
		return fail(why + "\n" + summary(ev) + next)
	}
	// wrote sends the front end what the update wrote.
	wrote := func() {
		if s, ok := front.(migratedSender); ok {
			s.Migrated(migratedEvent(ev, res))
		}
	}
	m, asks := front.(migrater)
	switch {
	case opts.Mode == flow.Continue:
		return refuse(older(ev)+"; a run does not continue across a major, so start it over with looprail run --fresh, which can update the files first", "")
	case FromStdin(opts.Path):
		return refuse(older(ev)+"; the looprail on stdin cannot be rewritten: save it to a file and update it with looprail migrate --write <file>", "")
	case opts.Migrate == MigrateAuto:
		if ev.ByHand() {
			return refuse(older(ev)+", and a step is left by hand, so nothing was written", "Change each place by hand, then run looprail migrate --write "+ShellQuote(opts.Path))
		}
		if err := writePlan(res); err != nil {
			return fail(err.Error())
		}
		fmt.Fprint(stderr, updated(res))
		wrote()
		return true, 0
	case opts.Migrate == MigrateAsk && asks && !opts.Unattended:
		NoteWrites(&ev)
		err := m.Migrate(ctx, ev, func(events.MigrateChoice) []events.Error {
			if err := writePlan(res); err != nil {
				return []events.Error{{Event: "error", Error: events.Refused, Field: "migrate", Message: err.Error()}}
			}
			return nil
		})
		if errors.Is(err, ErrCancelled) {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return false, CancelledExit
		}
		if err != nil {
			return fail(err.Error())
		}
		fmt.Fprint(stderr, updated(res))
		wrote()
		if ev.ByHand() {
			return fail("the automatic steps are written, and a step is left by hand, so the run did not start\n" + places(ev) + "Change each place, then run the looprail again")
		}
		return true, 0
	}
	return refuse(older(ev)+"; update it before it runs", "Update the files with looprail migrate --write "+ShellQuote(opts.Path))
}

// migratedEvent is what writing the plan res wrote, as the offer ev showed
// it: each file written, with its copy, and the places left by hand.
func migratedEvent(ev events.Migrate, res *migrate.Result) events.Migrated {
	out := events.Migrated{Event: "migrated", File: ev.File, To: ev.To}
	byHand := map[string]int{}
	for _, f := range ev.Files {
		byHand[f.Path] = f.ByHand
		out.ByHand += f.ByHand
	}
	for _, f := range res.Files {
		if f.Written {
			out.Files = append(out.Files, events.MigratedFile{Path: f.Path, Backup: f.Backup, ByHand: byHand[f.Path]})
		}
	}
	return out
}

// older says the looprail, or a looprail it runs, is of an older spec major.
func older(ev events.Migrate) string {
	name := ev.File
	if name == "-" {
		name = "the looprail on stdin"
	}
	if len(ev.Files) > 0 && ev.Files[0].Step == "" {
		return fmt.Sprintf("%s declares spec %s, and this looprail reads %s", name, ev.Files[0].Version, spec.Version)
	}
	return fmt.Sprintf("%s runs a looprail of an older spec major, and this looprail reads %s", name, spec.Version)
}

// summary lists each file of ev with its counts, each place left by hand,
// and each file that will not load once updated, with why, a line each.
func summary(ev events.Migrate) string {
	var b strings.Builder
	for _, f := range ev.Files {
		by := ""
		if f.Step != "" {
			by = ", run by step " + f.Step
		}
		fmt.Fprintf(&b, "  %s (spec %s%s): %s\n", f.Path, f.Version, by, f.Counts())
	}
	b.WriteString(places(ev))
	for _, w := range ev.Warnings {
		fmt.Fprintf(&b, "  %s\n", w.Line())
		for _, m := range w.Listed() {
			fmt.Fprintf(&b, "    %s\n", m)
		}
	}
	return b.String()
}

// places lists each place of ev left by hand, with its guide's step.
func places(ev events.Migrate) string {
	var b strings.Builder
	for _, f := range ev.Files {
		for _, p := range f.Places {
			fmt.Fprintf(&b, "  %s:%d %s (%s): %s\n", f.Path, p.Line, p.Field, p.Fix, p.Text)
		}
	}
	return b.String()
}

// updated says what writing the plan res did, a line for each file written.
func updated(res *migrate.Result) string {
	var b strings.Builder
	for _, f := range res.Files {
		if !f.Written {
			continue
		}
		kept := ""
		if f.Backup != "" {
			kept = ", the old file kept as " + f.Backup
		}
		fmt.Fprintf(&b, "looprail: updated %s from spec %s to %s%s\n", f.Path, f.From, f.Reaches(), kept)
	}
	return b.String()
}

// writePlan writes each file of the plan res not yet written. It first
// checks every one can be written, and writes none when one cannot.
func writePlan(res *migrate.Result) error {
	var pending []int
	var bad []string
	for i, f := range res.Files {
		if !rewrites(f) || f.Written || f.After == f.Before {
			continue
		}
		pending = append(pending, i)
		if err := migrate.Writable(f.Path); err != nil {
			bad = append(bad, fmt.Sprintf("  %s: %v", f.Path, err))
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("these files cannot be written, so none was:\n%s", strings.Join(bad, "\n"))
	}
	sub := &migrate.Result{To: res.To}
	for _, i := range pending {
		sub.Files = append(sub.Files, res.Files[i])
	}
	err := migrate.Write(sub)
	for j, i := range pending {
		res.Files[i] = sub.Files[j]
	}
	if err != nil {
		return fmt.Errorf("updating the files failed: %w", err)
	}
	return nil
}
