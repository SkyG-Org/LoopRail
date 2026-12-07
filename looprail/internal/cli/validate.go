package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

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
// and returns the arguments, or the flag set's error.
func scanFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func init() {
	register(&node{
		name: "validate", group: "Looprails", position: 20, usage: "looprail",
		summary: "Check a looprail and every looprail it runs", example: "looprail validate --json .agents/looprails/checks.toml",
		details: []string{
			"Loads the looprail and every looprail its looprail steps run, and lists every error by field. Nothing runs. It exits 2 when a file is not valid.",
			"--set and --set-file take run's settings, for steps, @<agent> and [operator], and their errors are listed too.",
			"At a terminal, without --json, a looprail, or one it runs, of an older spec major, or loading only once moved to the current spec, is offered migrate --write's update, and checked again once updated.",
			"A valid file that sets a deprecated field gets a warning line and still exits 0. No field is deprecated in spec 1.1.2. run prints the warnings on stderr as it starts, and goes on.",
			"A warning for a file a looprail step runs starts with that file's path. With --json the warnings go to stderr.",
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

func validateCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("validate", stderr)
	sets := spec.Sets{}
	asJSON, parseSets := validateFlags(fs, sets, stderr)
	args, err := pairSets(args)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if err := parseSets(); err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "looprail: validate needs one looprail file")
		return usageError(stderr, "validate")
	}
	f, v := catalog.Load(pos[0], ".")
	hint := ""
	if !v.Valid {
		var updated bool
		updated, hint = newMigrateAsk(ctx, stdin, stdout, !*asJSON, !*asJSON).offer(pos[0], pos[0])
		if updated {
			f, v = catalog.Load(pos[0], ".")
			hint = ""
		}
	}
	if f != nil {
		if err := f.ApplySets(sets); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
	}
	warn := stdout
	if *asJSON {
		stdout.Write(v.JSON())
		warn = stderr
	} else {
		io.WriteString(stdout, v.Text())
		io.WriteString(stdout, hint)
	}
	if !v.Valid {
		recordInvalidFile(v.Errors)
		return 2
	}
	printWarnings(warn, f.DeprecationLines())
	return 0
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

func printWarnings(w io.Writer, warnings []string) {
	for _, line := range warnings {
		fmt.Fprintf(w, "warning: %s\n", line)
	}
}
