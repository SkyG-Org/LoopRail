package cli

import (
	"flag"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
)

func init() {
	register(&node{
		name: "migrate", group: "Looprails", position: 50, usage: "<looprail | folder>",
		summary: "Update a looprail of an older spec, and the looprails it runs", example: "looprail migrate --write .agents/looprails",
		details: []string{
			"With no flag it changes nothing: it prints the diff of the automatic steps of each file, and the steps left by hand with their file, line, field and the migration guide's step.",
			"A file brings the files its looprail steps run, at any depth, each once. A folder brings every .toml and .json file under it with a spec_version, skipping dot folders but .agents.",
			"--write rewrites each file in place, whole or not at all: a file git tracks is left to git to undo, and any other first gets a copy beside it, <file>.<version>.bak, which it names.",
			"--to picks the spec version to update to, the one this looprail reads by default. --json prints the plan, and what --write did, as JSON; a wrong invocation is still a looprail: line on stderr.",
			"validate, doctor and render offer the same update at a terminal, for a file that does not load because it is of an older major, or because moving it to the current spec makes it load.",
			"A file already at the target prints nothing to do, so a second --write prints only that, and exits 0.",
		},
		arguments: []argument{{name: "looprail", required: true, complete: completeLooprail, about: "A looprail file, with every looprail its looprail steps run, or a folder, with every looprail file under it."}},
		values:    map[string]value{"to": {complete: completeNone}},
		exits: []exitCode{
			{0, "Nothing is left by hand: every file is at the target, or can be updated to it, and loads."},
			{1, "A step is left by hand, or a file does not load once updated."},
			{2, "The invocation was wrong, a file could not be read, planned or written, a file is of a spec above the target, or the folder holds no looprail file."},
		},
		output: outputOf[migrate.Result],
		flags:  func(fs *flag.FlagSet) { migrateFlags(fs) },
		run:    func(c *call) int { return migrateCmd(c.args, c.stdout, c.stderr) },
	})
}

// migrateFlags registers the flags of migrate on fs.
func migrateFlags(fs *flag.FlagSet) (write *bool, to *string, asJSON *bool) {
	write = fs.Bool("write", false, "rewrite the files in place, each whole or not at all; a file that changed since it was planned, or cannot be written, is left as it was, and the others are still written")
	to = fs.String("to", spec.Version, "`version` the spec version to update the files to")
	asJSON = fs.Bool("json", false, "print the plan, and what --write did, as JSON: to, and files, each with path, from, status (rewrite, current, newer or failed), hops, run_by, changes, by_hand, load_errors, before, after, diff and error, and after --write also written, backup, tracked, uncommitted and write_error")
	return write, to, asJSON
}

// migrateCmd shows what updating a looprail, or every looprail of a folder,
// and the looprails their looprail steps run, to a later spec does, and with
// --write does it. The migrate package plans and writes; this prints.
func migrateCmd(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("migrate", stderr)
	write, to, asJSON := migrateFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		drawOn(stderr).Error("migrate needs one looprail file or folder")
		return usageError(stderr, "migrate")
	}
	r, err := migrate.Plan(pos[0], migrate.Options{To: *to})
	if err != nil {
		drawOn(stderr).Error(err.Error())
		return 2
	}
	if r.Files == nil {
		r.Files = []migrate.File{}
	}
	var writeErr error
	if *write {
		writeErr = migrate.Write(r)
	}
	code := migrateExit(r, writeErr)
	if *asJSON {
		printJSON(stdout, r, code)
		return code
	}
	if len(r.Files) == 0 {
		drawOn(stderr).Error(pos[0] + " holds no looprail file: migrate looks for the .toml and .json files that declare a spec_version")
		return 2
	}
	writeMigrateText(drawOn(stdout), r, pos[0], *write)
	if writeErr != nil {
		drawOn(stderr).Error(writeErr.Error())
	}
	return code
}

// migrateExit is 2 when a file could not be planned or written, or is of a
// spec above the target, or the folder holds no looprail; 1 when a step is
// left by hand, or a file would not load once updated; and 0 otherwise.
func migrateExit(r *migrate.Result, writeErr error) int {
	if writeErr != nil || len(r.Files) == 0 {
		return 2
	}
	code := 0
	for _, f := range r.Files {
		switch {
		case f.Status == migrate.Failed || f.Status == migrate.Newer:
			return 2
		case len(f.ByHand) > 0 || len(f.Loads) > 0:
			code = 1
		}
	}
	return code
}

// writeMigrateText prints the plan r of target: each file and what updating
// it does, then under a heading the files it rewrites and their diffs, or
// with written what it wrote, and the places left by hand.
func writeMigrateText(o *ui.Out, r *migrate.Result, target string, written bool) {
	ev := runner.MigrateEvent(r, target)
	steps := r.StepPaths()
	rewrite := false
	for _, f := range r.Files {
		if f.Status == migrate.Rewrite {
			rewrite = true
			continue
		}
		by := ""
		if s := steps[f.Path]; s != "" {
			by = " (run by step " + s + ")"
		}
		o.Line(planLine(f, r.To, by))
	}
	if !rewrite {
		return
	}
	if written {
		o.Heading("Updated to " + r.To + ":")
	} else {
		o.Heading("Can be updated to " + r.To + ", with " + o.Command("--write") + ":")
	}
	writeMigrateFiles(o, ev)
	if written {
		writeWritten(o, r)
		for _, f := range r.Files {
			if f.WriteError != "" {
				o.Line(o.Paint(ui.Bad, shownPath(f.Path)+" was not written: ") + f.WriteError)
			}
		}
	} else {
		o.Line("")
		writeMigrateDiffs(o, ev)
	}
	writeMigratePlaces(o, ev)
	writeLoadErrors(o, r)
}
