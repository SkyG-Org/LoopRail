package cli

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// errFlagsShown is a parse error the flag set has already printed.
var errFlagsShown = errors.New("flag error shown")

// parseFlags parses fs with flags allowed before and after the arguments,
// and returns the arguments. A flag error, but not a --help request, is
// recorded as an invalid invocation of the command fs is named after.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	pos, err := scanFlags(fs, args)
	if err != nil {
		if !errors.Is(err, flag.ErrHelp) && !quiet(fs.Name()) {
			telemetry.Record(telemetry.ErrorEvent{Class: telemetry.ClassInvalidInvocation, Where: whereName(fs.Name())})
		}
		return nil, errFlagsShown
	}
	return pos, nil
}

// scanFlags parses fs with flags allowed before and after the arguments,
// and returns the arguments, or the flag set's error. Every argument after
// a -- that ends the flags is an argument, as completion takes it.
func scanFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if endsFlags(fs, args[:len(args)-len(rest)]) {
			return append(pos, rest...), nil
		}
		if len(rest) == 0 {
			return pos, nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// endsFlags says whether parsed, the flags and values fs.Parse took, ends
// with the -- that ends the flags, rather than a flag's value that is --.
func endsFlags(fs *flag.FlagSet, parsed []string) bool {
	for i := 0; i < len(parsed); i++ {
		a := parsed[i]
		if a == "--" {
			return i == len(parsed)-1
		}
		name, _, inline := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if f := fs.Lookup(name); !inline && f != nil && !isBoolFlag(f) {
			i++ // the next argument is its value
		}
	}
	return false
}

func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

func init() {
	register(&node{
		name: "validate", group: "Looprails", position: 20, usage: "looprail",
		summary: "Check a looprail and every looprail it runs", example: "looprail validate --json .agents/looprails/checks.toml",
		details: []string{
			"Loads the looprail and every looprail its looprail steps run, and lists every error by field. Nothing runs. It exits 2 when a file is not valid.",
			"--set and --set-file take run's settings, for steps, @<agent> and [operator], and their errors are listed too.",
			"At a terminal, without --json, a looprail, or one it runs, of an older spec major, or loading only once moved to the current spec, is offered migrate --write's update, and checked again once updated.",
			"Its errors go to stderr, and stdout stays empty. A deprecated field gets a looprail: warning: line on stderr and still exits 0; none is in spec 1.2.0. run prints the same warnings as it starts.",
			"A warning for a file a looprail step runs starts with that file's path. With --json a wrong invocation is still a looprail: line on stderr, and exits 2.",
		},
		arguments: []argument{{name: "looprail", required: true, complete: completeLooprail, about: "The looprail file to check, with every looprail it runs."}},
		values:    setValues,
		exits: []exitCode{
			{0, "The file and every file it runs are valid."},
			{2, "The file or a file it runs is not valid, or the invocation was wrong."},
		},
		output: outputOf[catalog.Validation],
		flags:  func(fs *flag.FlagSet) { validateFlags(fs, spec.Sets{}, io.Discard) },
		run:    func(c *call) int { return validateCmd(c.ctx, c.args, c.stdin, c.stdout, c.stderr) },
	})
}

// validateFlags registers validate's flags on fs, its --sets going to
// sets, and returns --json and what parses the --sets.
func validateFlags(fs *flag.FlagSet, sets spec.Sets, stderr io.Writer) (asJSON *bool, parseSets func() error) {
	asJSON = fs.Bool("json", false, "print the result as JSON: each error with its field, its message and the rule it breaks, as the spec's load rules list them")
	return asJSON, setFlag(fs, sets, nil, stderr)
}

// drawOn is the Out that draws on w, under this process's environment.
func drawOn(w io.Writer) *ui.Out { return ui.New(w, os.Getenv) }

// validateCmd checks a looprail. As #1132 decided, a wrong invocation is a
// looprail: line on stderr with its exit code even with --json: only the
// result of the check is JSON.
func validateCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("validate", stderr)
	sets := spec.Sets{}
	asJSON, parseSets := validateFlags(fs, sets, stderr)
	args, err := pairSets(args)
	if err != nil {
		drawOn(stderr).Error(err.Error())
		return 2
	}
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if err := parseSets(); err != nil {
		drawOn(stderr).Error(err.Error())
		return 2
	}
	if len(pos) != 1 {
		drawOn(stderr).Error("validate needs one looprail file")
		return usageError(stderr, "validate")
	}
	f, v := catalog.Load(pos[0], ".")
	hint := ""
	if !v.Valid {
		var updated bool
		updated, hint = newMigrateAsk(ctx, stdin, stdout, stderr, !*asJSON, !*asJSON).offer(pos[0], pos[0])
		if updated {
			f, v = catalog.Load(pos[0], ".")
			hint = ""
		}
	}
	if f != nil {
		if err := f.ApplySets(sets); err != nil {
			drawOn(stderr).Error(err.Error())
			return 2
		}
	}
	switch {
	case *asJSON:
		stdout.Write(v.JSON())
	case v.Valid:
		io.WriteString(stdout, v.Text())
	default:
		printInvalid(stderr, v, hint)
	}
	if !v.Valid {
		recordInvalidFile(v.Errors)
		return 2
	}
	printWarnings(stderr, f.DeprecationLines())
	return 0
}

// printInvalid prints the looprail: line that says the file of v is not
// valid, its errors by field under it, as run and doctor print them, then
// hint, which names looprail migrate, or is empty.
func printInvalid(w io.Writer, v catalog.Validation, hint string) {
	o := drawOn(w)
	head, errs, _ := strings.Cut(strings.TrimSuffix(v.Text(), "\n"), "\n")
	o.Error(head)
	if errs != "" {
		o.Line(errs)
	}
	io.WriteString(w, hint)
}

// whereName is a command's name as an event's where: "runs resume" is
// runs_resume, since an event's names hold no spaces.
func whereName(name string) string { return strings.ReplaceAll(name, " ", "_") }

// maxRuleEvents caps the invalid_file events one validate records.
const maxRuleEvents = 10

// recordInvalidFile records an invalid_file event for each distinct rule
// the errors break, nested ones included. An error with no rule counts as
// one rule of its own. Nothing of the file's path or text is recorded.
func recordInvalidFile(errs []catalog.LoadError) {
	var rules []string
	var walk func([]catalog.LoadError)
	walk = func(errs []catalog.LoadError) {
		for _, e := range errs {
			if !slices.Contains(rules, e.Rule) {
				rules = append(rules, e.Rule)
			}
			walk(e.Errors)
		}
	}
	walk(errs)
	for _, rule := range rules[:min(len(rules), maxRuleEvents)] {
		telemetry.Record(telemetry.ErrorEvent{Class: telemetry.ClassInvalidFile, Where: "validate", Rule: rule})
	}
}

// printWarnings prints each of warnings as a looprail: warning: line.
func printWarnings(w io.Writer, warnings []string) {
	o := drawOn(w)
	for _, line := range warnings {
		o.Warning(line)
	}
}
