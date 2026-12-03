package cli

import (
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
)

// migrateCmd shows what updating a looprail, or every looprail of a folder,
// and the looprails their looprail steps run, to a later spec does, and with
// --write does it. The migrate package plans and writes; this prints.
func migrateCmd(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("migrate", stderr)
	write := fs.Bool("write", false, "rewrite the files in place, each whole or not at all; a file that changed since it was planned, or cannot be written, is left as it was, and the others are still written")
	to := fs.String("to", spec.Version, "`version` the spec version to update the files to")
	asJSON := fs.Bool("json", false, "print the plan, and what --write did, as JSON: to, and files, each with path, from, status (rewrite, current, newer or failed), hops, run_by, changes, by_hand, load_errors, before, after, diff and error, and after --write also written, backup, tracked, uncommitted and write_error")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "looprail: migrate needs one looprail file or folder: looprail migrate [--write] [--to version] [--json] <looprail | folder>")
		return 2
	}
	r, err := migrate.Plan(pos[0], migrate.Options{To: *to})
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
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
		fmt.Fprintf(stderr, "looprail: %s holds no looprail file: migrate looks for the .toml and .json files that declare a spec_version\n", pos[0])
		return 2
	}
	writeMigrateText(stdout, r, *write)
	if writeErr != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", writeErr)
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

// writeMigrateText prints the plan r: each file and what updating it does,
// the diff of each file it rewrites, or with written what it wrote, and the
// places left by hand.
func writeMigrateText(w io.Writer, r *migrate.Result, written bool) {
	ev := migrateEvent(r)
	steps := stepPaths(r)
	rewrite := false
	for _, f := range r.Files {
		path := shownPath(f.Path)
		by := ""
		if s := steps[f.Path]; s != "" {
			by = " (run by step " + s + ")"
		}
		switch f.Status {
		case migrate.Rewrite:
			rewrite = true
		case migrate.Current:
			fmt.Fprintf(w, "%s is spec %s%s: nothing to do\n", path, f.From, by)
		case migrate.Newer:
			fmt.Fprintf(w, "%s is spec %s%s, above %s: no migrator takes a file back\n", path, f.From, by, r.To)
		case migrate.Failed:
			fmt.Fprintf(w, "%s%s cannot be updated: %s\n", path, by, f.Error)
		}
	}
	if !rewrite {
		return
	}
	if written {
		fmt.Fprintf(w, "Updated to %s:\n", r.To)
	} else {
		fmt.Fprintf(w, "Can be updated to %s, with --write:\n", r.To)
	}
	writeMigrateFiles(w, ev)
	if written {
		writeWritten(w, r)
		for _, f := range r.Files {
			if f.WriteError != "" {
				fmt.Fprintf(w, "%s was not written: %s\n", shownPath(f.Path), f.WriteError)
			}
		}
	} else {
		fmt.Fprintln(w)
		writeMigrateDiffs(w, ev)
	}
	writeMigratePlaces(w, ev)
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
