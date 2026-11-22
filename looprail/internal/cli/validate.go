package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
)

// errFlagsShown is a parse error the flag set has already printed.
var errFlagsShown = errors.New("flag error shown")

// parseFlags parses fs with flags allowed before and after the arguments,
// and returns the arguments. A flag error, but not a --help request, is
// recorded as an invalid invocation of the command fs is named after.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if !errors.Is(err, flag.ErrHelp) && !quiet(fs.Name()) {
				telemetry.Record(telemetry.ErrorEvent{Class: telemetry.ClassInvalidInvocation, Where: whereName(fs.Name())})
			}
			return nil, errFlagsShown
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func validateCmd(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("validate", stderr)
	asJSON := fs.Bool("json", false, "print the result as JSON")
	sets := spec.Sets{}
	parseSets := setFlag(fs, sets, nil)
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
		fmt.Fprintln(stderr, "looprail: validate needs one looprail file: looprail validate [--json] [--set step|@agent key=V,...]... file")
		return 2
	}
	f, v := catalog.Load(pos[0], ".")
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
	}
	if !v.Valid {
		recordInvalidFile(v.Errors)
		return 2
	}
	printWarnings(warn, deprecationWarnings(f))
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

// deprecationWarnings warns of each deprecated field a looprail sets, and
// each one the looprails it runs set, naming those files.
func deprecationWarnings(f *spec.File) []string {
	var out []string
	seen := map[string]bool{}
	var walk func(f *spec.File, prefix string)
	walk = func(f *spec.File, prefix string) {
		for _, d := range f.Deprecations() {
			out = append(out, prefix+d.String())
		}
		for _, s := range f.Steps {
			if s.Child != nil && !seen[s.Child.Path] {
				seen[s.Child.Path] = true
				walk(s.Child, s.Child.Path+": ")
			}
		}
	}
	walk(f, "")
	return out
}

func printWarnings(w io.Writer, warnings []string) {
	for _, line := range warnings {
		fmt.Fprintf(w, "warning: %s\n", line)
	}
}
