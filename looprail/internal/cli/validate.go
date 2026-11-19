package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/catalog"
)

// errFlagsShown is a parse error the flag set has already printed.
var errFlagsShown = errors.New("flag error shown")

// parseFlags parses fs with flags allowed before and after the arguments,
// and returns the arguments.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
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
	parseSets := setFlag(fs, sets)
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
		return 2
	}
	printWarnings(warn, deprecationWarnings(f))
	return 0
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
