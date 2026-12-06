package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/lrp"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
)

// migrateEvent is the migrate event of a plan: one entry for each file the
// plan rewrites, in the plan's order, with the places left by hand and the
// text of the guide's step for each.
func migrateEvent(r *migrate.Result) events.Migrate {
	ev := events.Migrate{Event: "migrate", To: r.To, Files: []events.MigrateFile{}}
	if len(r.Files) > 0 {
		ev.File, ev.From = r.Files[0].Path, r.Files[0].From
	}
	steps := stepPaths(r)
	for _, f := range r.Files {
		if f.Status != migrate.Rewrite {
			continue
		}
		mf := events.MigrateFile{
			Path: f.Path, Version: f.From, Step: steps[f.Path],
			Automatic: len(f.Changes), ByHand: len(f.ByHand), Diff: f.Diff,
		}
		texts := guideSteps(f.Hops)
		for _, c := range f.ByHand {
			mf.Places = append(mf.Places, events.MigratePlace{Fix: c.Fix, Text: texts[c.Fix], Field: c.Key, Line: c.Line})
		}
		ev.Files = append(ev.Files, mf)
	}
	return ev
}

// stepPaths names, for each file a looprail step runs, the step that runs it
// as a path from the first file that runs it, such as code/review.
func stepPaths(r *migrate.Result) map[string]string {
	by := map[string]migrate.RunBy{}
	for _, f := range r.Files {
		if len(f.RunBy) > 0 {
			by[f.Path] = f.RunBy[0]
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

// guideSteps maps each fix id of the guides to the versions hops to the
// text of its step.
func guideSteps(hops []string) map[string]string {
	out := map[string]string{}
	guides, err := lrp.Migrations()
	if err != nil {
		return out
	}
	for _, g := range guides {
		for _, h := range hops {
			if g.To != h {
				continue
			}
			for _, s := range g.Steps {
				out[s.ID] = s.Text
			}
		}
	}
	return out
}

// noteFiles fills in, for each file of ev, whether git tracks it, whether
// it has changes git has not committed, and whether it can be written.
func noteFiles(ev *events.Migrate) {
	for i := range ev.Files {
		f := &ev.Files[i]
		tracked, dirty := gitState(f.Path)
		f.Tracked, f.Dirty = new(tracked), new(dirty)
		f.Writable = new(writable(f.Path))
	}
}

// gitState says whether git tracks path, and whether it has changes not yet
// committed. Without git, or outside a repository, it tracks nothing.
func gitState(path string) (tracked, dirty bool) {
	dir, base := filepath.Dir(path), filepath.Base(path)
	if exec.Command("git", "-C", dir, "ls-files", "--error-unmatch", "--", base).Run() != nil {
		return false, false
	}
	out, err := exec.Command("git", "-C", dir, "status", "--porcelain", "--", base).Output()
	return true, err == nil && len(bytes.TrimSpace(out)) > 0
}

// writable says whether path, and the folder its new text is written
// through, can be written.
func writable(path string) bool {
	return unix.Access(path, unix.W_OK) == nil && unix.Access(filepath.Dir(path), unix.W_OK) == nil
}

// shownPath is path as the offer prints it: relative to the working
// directory when it is under it.
func shownPath(path string) string {
	wd, err := os.Getwd()
	if err != nil {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(wd, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return rel
}

// writeMigrateFiles prints a line per file of ev, with its counts and the
// step that runs it, the columns lined up.
func writeMigrateFiles(w io.Writer, ev events.Migrate) {
	pathWidth, countWidth := 0, 0
	for _, f := range ev.Files {
		pathWidth = max(pathWidth, len(shownPath(f.Path)))
		countWidth = max(countWidth, len(f.Counts()))
	}
	for _, f := range ev.Files {
		line := fmt.Sprintf("  %-*s   %*s", pathWidth, shownPath(f.Path), countWidth, f.Counts())
		if f.Step != "" {
			line += "   (run by step " + f.Step + ")"
		}
		fmt.Fprintln(w, line)
	}
}

// writeMigratePlaces prints each place of ev left by hand: its file and
// line, its field, and the guide's step that says what to change.
func writeMigratePlaces(w io.Writer, ev events.Migrate) {
	if !ev.ByHand() {
		return
	}
	fmt.Fprintln(w, "\nLeft by hand:")
	for _, f := range ev.Files {
		for _, p := range f.Places {
			where := shownPath(f.Path)
			if p.Line > 0 {
				where += fmt.Sprintf(":%d", p.Line)
			}
			fmt.Fprintf(w, "  %s  %s\n", where, p.Field)
			text := p.Text
			if text == "" {
				text = "see migration " + ev.To
			}
			fmt.Fprintf(w, "    guide step %s: %s\n", p.Fix, text)
		}
	}
}

// writeMigrateDiffs prints the diff of every file of ev.
func writeMigrateDiffs(w io.Writer, ev events.Migrate) {
	for _, f := range ev.Files {
		io.WriteString(w, f.Diff)
	}
}

// offerActions are the choices of the text offer, as ev.Actions gives them,
// with the update of a plan that leaves nothing by hand reading "update the
// files" and then the caller's words.
func offerActions(ev events.Migrate, then string) []events.MigrateAction {
	actions := ev.Actions()
	if !ev.ByHand() {
		actions[0].Label = strings.TrimSpace("update the files " + then)
	}
	return actions
}

// writeOffer prints the offer of ev, the event of the plan r: the file of
// an older spec, each file with its counts, the places left by hand, the
// files of r it does not update and why, what still keeps a file from
// loading once updated, and what keeps a file from being written safely.
func writeOffer(w io.Writer, ev events.Migrate, r *migrate.Result) {
	first := ev.Files[0]
	fmt.Fprintf(w, "%s is spec %s; this looprail reads %d.x.\n", shownPath(first.Path), first.Version, spec.Current().Major)
	fmt.Fprintf(w, "It can be updated to %s:\n", ev.To)
	writeMigrateFiles(w, ev)
	writeMigratePlaces(w, ev)
	if notUpdated(r) {
		fmt.Fprintln(w)
		writeNotUpdated(w, r)
	}
	writeLoadErrors(w, r)
	var notes []string
	for _, f := range ev.Files {
		if f.Uncommitted() {
			notes = append(notes, fmt.Sprintf("%s has changes git has not committed.", shownPath(f.Path)))
		}
		if f.Unwritable() {
			notes = append(notes, fmt.Sprintf("%s cannot be written.", shownPath(f.Path)))
		}
	}
	if len(notes) > 0 {
		fmt.Fprintln(w)
		for _, n := range notes {
			fmt.Fprintln(w, n)
		}
	}
}

// planLine is the line of a file of the plan r that no update rewrites:
// one already of the target, one above it, or one that could not be
// planned. by names the step that runs it, or is empty.
func planLine(f migrate.File, to, by string) string {
	path := shownPath(f.Path)
	switch f.Status {
	case migrate.Current:
		return fmt.Sprintf("%s is spec %s%s: nothing to do", path, f.From, by)
	case migrate.Newer:
		return fmt.Sprintf("%s is spec %s%s, above %s: no migrator takes a file back", path, f.From, by, to)
	}
	return fmt.Sprintf("%s%s cannot be updated: %s", path, by, f.Error)
}

// notUpdated says whether the plan r holds a file that the update leaves
// as it is, and that still does not load: one above the target, or one
// that could not be planned.
func notUpdated(r *migrate.Result) bool {
	for _, f := range r.Files {
		if f.Status == migrate.Newer || f.Status == migrate.Failed {
			return true
		}
	}
	return false
}

// writeNotUpdated prints a line for each file of the plan r above the
// target or that could not be planned, with why it is not updated.
func writeNotUpdated(w io.Writer, r *migrate.Result) {
	steps := stepPaths(r)
	for _, f := range r.Files {
		if f.Status != migrate.Newer && f.Status != migrate.Failed {
			continue
		}
		by := ""
		if s := steps[f.Path]; s != "" {
			by = " (run by step " + s + ")"
		}
		fmt.Fprintln(w, planLine(f, r.To, by))
	}
}

// writeLoadErrors prints, for each file of the plan r that does not load
// once updated, what fails when it is loaded.
func writeLoadErrors(w io.Writer, r *migrate.Result) {
	for _, f := range r.Files {
		if len(f.Loads) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s does not load once updated:\n", shownPath(f.Path))
		for _, e := range f.Loads {
			fmt.Fprintf(w, "  %s\n", e)
		}
	}
}

// askLine is the line of choices of the offer, such as
// [u] update the files   [d] show the diff   [c] cancel.
func askLine(actions []events.MigrateAction) string {
	parts := make([]string, len(actions))
	for i, a := range actions {
		parts[i] = "[" + a.Key + "] " + a.Label
	}
	return strings.Join(parts, "   ")
}

// offerMigrate offers at the terminal to update the files r rewrites, and
// says whether it updated them all and the command goes on. then is the
// words that follow "update the files" in the choice to update. d prints the
// diff and asks again. With a step left by hand, u writes what is automatic
// and the command stops. c, the end of stdin, an answer that is no choice,
// and Ctrl-C change nothing.
func offerMigrate(ctx context.Context, stdin io.Reader, stdout io.Writer, r *migrate.Result, then string) bool {
	return offerUpdate(ctx, stdin, stdout, r, then) == offerUpdated
}

// How the text offer ended: the files updated and the command goes on, the
// person cancelled and nothing changed, or it stopped, with a step left by
// hand or a file that could not be written.
type offerEnd int

const (
	offerUpdated offerEnd = iota
	offerCancelled
	offerStopped
)

// offerUpdate is offerMigrate, which says how the offer ended.
func offerUpdate(ctx context.Context, stdin io.Reader, stdout io.Writer, r *migrate.Result, then string) offerEnd {
	ev := migrateEvent(r)
	if len(ev.Files) == 0 {
		return offerStopped
	}
	noteFiles(&ev)
	actions := offerActions(ev, then)
	writeOffer(stdout, ev, r)
	for {
		fmt.Fprintf(stdout, "\n%s ", askLine(actions))
		line, err := readLineCtx(ctx, stdin)
		if err != nil {
			fmt.Fprintln(stdout)
			fmt.Fprintln(stdout, "Nothing was changed.")
			return offerCancelled
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "u":
			if updateFiles(stdout, r, ev.ByHand()) {
				return offerUpdated
			}
			return offerStopped
		case "d":
			writeMigrateDiffs(stdout, ev)
		case "c":
			fmt.Fprintln(stdout, "Nothing was changed.")
			return offerCancelled
		default:
			fmt.Fprintf(stdout, "%q is no choice; type u, d or c.\n", strings.TrimSpace(line))
		}
	}
}

// updateFiles writes what r rewrites and says what it wrote, and whether
// the command goes on: not when a file could not be written, nor when a
// step is left by hand.
func updateFiles(w io.Writer, r *migrate.Result, byHand bool) bool {
	err := migrate.Write(r)
	writeWritten(w, r)
	if err != nil {
		fmt.Fprintf(w, "looprail: %v\n", err)
		return false
	}
	if byHand {
		fmt.Fprintln(w, "Change the places left by hand, as their guide steps say, then run the command again.")
		return false
	}
	return true
}

// writeWritten prints a line for each file Write wrote, naming its copy.
func writeWritten(w io.Writer, r *migrate.Result) {
	for _, f := range r.Files {
		if !f.Written {
			continue
		}
		switch {
		case f.Backup != "":
			fmt.Fprintf(w, "updated %s to spec %s, with a copy in %s\n", shownPath(f.Path), r.To, shownPath(f.Backup))
		case f.Uncommitted:
			fmt.Fprintf(w, "updated %s to spec %s; git tracks it, and it had changes not yet committed\n", shownPath(f.Path), r.To)
		default:
			fmt.Fprintf(w, "updated %s to spec %s; git tracks it\n", shownPath(f.Path), r.To)
		}
	}
}

// migrateAsk is how validate, doctor and render offer to update a file that
// did not load because it, or a file it runs, is of an older spec major.
type migrateAsk struct {
	ctx    context.Context
	stdin  io.Reader
	stdout io.Writer
	// ask is set when a person is at the terminal and no flag keeps the
	// command from asking.
	ask bool
	// hint is set when the command prints text, so a file it cannot update
	// gets a line naming looprail migrate.
	hint bool
}

// newMigrateAsk is the offer of a command, which asks only when allowed and
// both stdin and stdout are terminals.
func newMigrateAsk(ctx context.Context, stdin io.Reader, stdout io.Writer, allowed, text bool) *migrateAsk {
	return &migrateAsk{ctx: ctx, stdin: stdin, stdout: stdout, ask: allowed && promptTerminals(stdin, stdout), hint: text}
}

// offer plans the files paths, which did not load, and when one of them, or
// a file one runs, is of an older major, offers at the terminal to update
// them. It says whether it updated them, so the command loads them again.
// Otherwise hint is the line naming looprail migrate target, for the
// command to print after its errors, or empty.
func (m *migrateAsk) offer(target string, paths ...string) (updated bool, hint string) {
	if !m.ask && !m.hint {
		return false, ""
	}
	r := planAll(paths)
	switch {
	case r == nil:
		return false, ""
	case m.ask:
		return offerMigrate(m.ctx, m.stdin, m.stdout, r, ""), ""
	}
	var b strings.Builder
	writeNotUpdated(&b, r)
	fmt.Fprintf(&b, "Run looprail migrate %s to update it to spec %s.\n", target, r.To)
	return false, b.String()
}

// planAll plans each of paths, each file once, and is nil when none of them
// is rewritten. A path that cannot be planned is a failed file of the plan,
// which is never written, so the others are still offered.
func planAll(paths []string) *migrate.Result {
	return planWith(migrate.Plan, paths)
}

// planWith is planAll, which plans each file with plan.
func planWith(plan func(string, migrate.Options) (*migrate.Result, error), paths []string) *migrate.Result {
	all := &migrate.Result{To: spec.Version}
	seen := map[string]bool{}
	rewrite := false
	for _, p := range paths {
		r, err := plan(p, migrate.Options{})
		if err != nil {
			r = &migrate.Result{Files: []migrate.File{{Path: p, Status: migrate.Failed, Error: err.Error()}}}
		}
		for _, f := range r.Files {
			abs, err := filepath.Abs(f.Path)
			if err != nil {
				abs = f.Path
			}
			if seen[abs] {
				continue
			}
			seen[abs] = true
			all.Files = append(all.Files, f)
			rewrite = rewrite || f.Status == migrate.Rewrite
		}
	}
	if !rewrite || !all.Mends() {
		return nil
	}
	return all
}
