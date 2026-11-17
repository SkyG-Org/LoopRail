package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/SkyG-Org/LoopRail/looprail/internal/catalog"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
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
	sets := looprail.Sets{}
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
	if *asJSON {
		stdout.Write(v.JSON())
	} else {
		io.WriteString(stdout, v.Text())
	}
	if !v.Valid {
		return 2
	}
	return 0
}
