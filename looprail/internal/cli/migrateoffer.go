package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
)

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
// step that runs it, faint, the columns lined up.
func writeMigrateFiles(o *ui.Out, ev events.Migrate) {
	pathWidth, countWidth := 0, 0
	for _, f := range ev.Files {
		pathWidth = max(pathWidth, len(shownPath(f.Path)))
		countWidth = max(countWidth, len(f.Counts()))
	}
	for _, f := range ev.Files {
		line := fmt.Sprintf("  %-*s   %*s", pathWidth, shownPath(f.Path), countWidth, f.Counts())
		if f.Step != "" {
			line += o.Faint("   (run by step " + f.Step + ")")
		}
		o.Line(line)
	}
}

// writeMigratePlaces prints each place of ev left by hand under its
// heading: its file and line, its field, and, faint, the guide's step that
// says what to change.
func writeMigratePlaces(o *ui.Out, ev events.Migrate) {
	if !ev.ByHand() {
		return
	}
	o.Line("")
	o.Heading("Left by hand:")
	for _, f := range ev.Files {
		for _, p := range f.Places {
			where := shownPath(f.Path)
			if p.Line > 0 {
				where += fmt.Sprintf(":%d", p.Line)
			}
			o.Line("  " + where + "  " + p.Field)
			text := p.Text
			if text == "" {
				text = "see migration " + ev.To
			}
			o.Line("    " + o.Faint("guide step "+p.Fix+": "+text))
		}
	}
}

// writeMigrateDiffs prints the diff of every file of ev, its added lines
// in Good, its removed lines in Bad and its file and hunk lines set apart.
func writeMigrateDiffs(o *ui.Out, ev events.Migrate) {
	for _, f := range ev.Files {
		for _, line := range strings.SplitAfter(f.Diff, "\n") {
			if line == "" {
				continue
			}
			text, nl := strings.CutSuffix(line, "\n")
			switch {
			case strings.HasPrefix(text, "+++"), strings.HasPrefix(text, "---"):
				text = o.Bold(text)
			case strings.HasPrefix(text, "@@"):
				text = o.Faint(text)
			case strings.HasPrefix(text, "+"):
				text = o.Paint(ui.Good, text)
			case strings.HasPrefix(text, "-"):
				text = o.Paint(ui.Bad, text)
			}
			if nl {
				text += "\n"
			}
			io.WriteString(o.W, text)
		}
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
// an older spec, each file with its counts under a heading, the places left
// by hand, the files of r it does not update and why, what still keeps a
// file from loading once updated, and what keeps a file from being written
// safely.
func writeOffer(o *ui.Out, ev events.Migrate, r *migrate.Result) {
	first := ev.Files[0]
	o.Line(fmt.Sprintf("%s is spec %s; this looprail reads %d.x.", shownPath(first.Path), first.Version, spec.Current().Major))
	o.Heading("It can be updated to " + ev.To + ":")
	writeMigrateFiles(o, ev)
	writeMigratePlaces(o, ev)
	if notUpdated(r) {
		o.Line("")
		writeNotUpdated(o, r)
	}
	writeLoadErrors(o, r)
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
		o.Line("")
		for _, n := range notes {
			o.Line(n)
		}
	}
}

// planLine is the line of a file of the plan r that no update rewrites:
// one already of the target, one above it, or one that could not be
// planned. step names the step that runs it, or is empty. A file the
// update leaves as it is reads as the warning --std, the web page and the
// terminal UI show for it.
func planLine(f migrate.File, to, step string) string {
	path := shownPath(f.Path)
	if unchanged(f) {
		w, _ := runner.MigrateWarning(f, step, to)
		w.Path = path
		return w.Line()
	}
	return fmt.Sprintf("%s is spec %s%s: nothing to do", path, f.From, events.StepSuffix(step))
}

// unchanged says the update leaves the file f as it is, and it still does
// not load: it is above the target, or it could not be planned.
func unchanged(f migrate.File) bool {
	return f.Status == migrate.Newer || f.Status == migrate.Failed
}

// notUpdated says whether the plan r holds a file that the update leaves
// as it is, and that still does not load.
func notUpdated(r *migrate.Result) bool {
	return slices.ContainsFunc(r.Files, unchanged)
}

// writeNotUpdated prints a line for each file of the plan r above the
// target or that could not be planned, with why it is not updated.
func writeNotUpdated(o *ui.Out, r *migrate.Result) {
	steps := r.StepPaths()
	for _, f := range r.Files {
		if unchanged(f) {
			o.Line(planLine(f, r.To, steps[f.Path]))
		}
	}
}

// writeLoadErrors prints, for each file of the plan r that does not load
// once updated, a heading and what fails when it is loaded.
func writeLoadErrors(o *ui.Out, r *migrate.Result) {
	for _, f := range r.Files {
		if len(f.Loads) == 0 {
			continue
		}
		o.Line("")
		o.Heading(shownPath(f.Path) + " does not load once updated:")
		for _, e := range f.Loads {
			o.Line(fmt.Sprintf("  %s", e))
		}
	}
}

// askLine is the line of choices of the offer, such as
// [u] update the files   [d] show the diff   [c] cancel, each key drawn as
// something to type.
func askLine(o *ui.Out, actions []events.MigrateAction) string {
	parts := make([]string, len(actions))
	for i, a := range actions {
		parts[i] = "[" + o.Command(a.Key) + "] " + a.Label
	}
	return strings.Join(parts, "   ")
}

// offerMigrate offers at the terminal to update the files r rewrites, the
// plan of file, the looprail or target the command was given, and says
// whether it updated them all and the command goes on. then is the
// words that follow "update the files" in the choice to update. d prints the
// diff and asks again. With a step left by hand, u writes what is automatic
// and the command stops. c, the end of stdin, an answer that is no choice,
// and Ctrl-C change nothing. An error writing a file goes to stderr.
func offerMigrate(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, r *migrate.Result, file, then string) bool {
	return offerUpdate(ctx, stdin, stdout, stderr, r, file, then) == offerUpdated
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
func offerUpdate(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, r *migrate.Result, file, then string) offerEnd {
	ev := offerEvent(r, file)
	if len(ev.Files) == 0 {
		return offerStopped
	}
	o := drawOn(stdout)
	actions := offerActions(ev, then)
	writeOffer(o, ev, r)
	for {
		fmt.Fprintf(stdout, "\n%s ", askLine(o, actions))
		line, err := readLineCtx(ctx, stdin)
		if err != nil {
			o.Line("")
			o.Line("Nothing was changed.")
			return offerCancelled
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "u":
			if updateFiles(o, drawOn(stderr), r, ev.ByHand()) {
				return offerUpdated
			}
			return offerStopped
		case "d":
			writeMigrateDiffs(o, ev)
		case "c":
			o.Line("Nothing was changed.")
			return offerCancelled
		default:
			o.Line(fmt.Sprintf("%q is no choice; type %s, %s or %s.", strings.TrimSpace(line), o.Command("u"), o.Command("d"), o.Command("c")))
		}
	}
}

// offerEvent is the event the text offer shows for the plan r of file: the
// runner's offer event, with what writing each file meets.
func offerEvent(r *migrate.Result, file string) events.Migrate {
	ev := runner.MigrateEvent(r, file)
	runner.NoteWrites(&ev)
	return ev
}

// updateFiles writes what r rewrites and says what it wrote, and whether
// the command goes on: not when a file could not be written, whose error
// it draws on errs, nor when a step is left by hand.
func updateFiles(o, errs *ui.Out, r *migrate.Result, byHand bool) bool {
	err := migrate.Write(r)
	writeWritten(o, r)
	if err != nil {
		errs.Error(err.Error())
		return false
	}
	if byHand {
		o.Line("Change the places left by hand, as their guide steps say, then run the command again.")
		return false
	}
	return true
}

// writeWritten prints a line for each file Write wrote, naming its copy.
func writeWritten(o *ui.Out, r *migrate.Result) {
	updated := o.Paint(ui.Good, "updated")
	for _, f := range r.Files {
		if !f.Written {
			continue
		}
		switch {
		case f.Backup != "":
			o.Line(fmt.Sprintf("%s %s to spec %s, with a copy in %s", updated, shownPath(f.Path), f.Reaches(), shownPath(f.Backup)))
		case f.Uncommitted:
			o.Line(fmt.Sprintf("%s %s to spec %s; git tracks it, and it had changes not yet committed", updated, shownPath(f.Path), f.Reaches()))
		default:
			o.Line(fmt.Sprintf("%s %s to spec %s; git tracks it", updated, shownPath(f.Path), f.Reaches()))
		}
	}
}

// migrateAsk is how validate, doctor and render offer to update a file that
// did not load because it, or a file it runs, is of an older spec major.
type migrateAsk struct {
	ctx    context.Context
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	// ask is set when a person is at the terminal and no flag keeps the
	// command from asking.
	ask bool
	// hint is set when the command prints text, so a file it cannot update
	// gets a line naming looprail migrate.
	hint bool
}

// newMigrateAsk is the offer of a command, which asks only when allowed and
// both stdin and stdout are terminals.
func newMigrateAsk(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, allowed, text bool) *migrateAsk {
	return &migrateAsk{ctx: ctx, stdin: stdin, stdout: stdout, stderr: stderr, ask: allowed && promptTerminals(stdin, stdout), hint: text}
}

// offer plans the files paths, which did not load, and when one of them, or
// a file one runs, is of an older major, offers at the terminal to update
// them. It says whether it updated them, so the command loads them again.
// Otherwise hint is the lines naming looprail migrate target, plain, for
// the command to print after its errors, or empty.
func (m *migrateAsk) offer(target string, paths ...string) (updated bool, hint string) {
	if !m.ask && !m.hint {
		return false, ""
	}
	r := planAll(paths)
	switch {
	case r == nil:
		return false, ""
	case m.ask:
		return offerMigrate(m.ctx, m.stdin, m.stdout, m.stderr, r, target, ""), ""
	}
	var b strings.Builder
	writeNotUpdated(&ui.Out{W: &b, Width: 80}, r)
	fmt.Fprintf(&b, "Run looprail migrate %s to update it to spec %s.\n", target, r.Reaches())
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
