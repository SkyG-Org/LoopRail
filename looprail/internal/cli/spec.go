package cli

import (
	"fmt"
	"io"

	"github.com/SkyG-Org/LoopRail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/LoopRail/looprail/lrinfo"
)

func specCmd(args []string, stdout, stderr io.Writer) int {
	// nbot serves the spec from lrinfo too, so both print the same bytes.
	fs := newFlags("spec", stderr)
	asJSON := fs.Bool("json", false, "print a JSON Schema instead of Markdown")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "looprail: spec takes no arguments but --json: looprail spec [--json]\n")
		return 2
	}
	gen := lrinfo.Spec
	if *asJSON {
		gen = specdoc.JSONSchema
	}
	out, err := gen()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 1
	}
	if _, err := stdout.Write(out); err != nil {
		return 1
	}
	return 0
}
