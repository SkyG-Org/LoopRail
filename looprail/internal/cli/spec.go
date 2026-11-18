package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/SkyG-Org/LoopRail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/LoopRail/looprail/lrinfo"
)

const specUsage = "looprail spec [<page> | --all | --json]"

func specCmd(args []string, stdout, stderr io.Writer) int {
	// Another program can serve the spec from lrinfo, so both print the same bytes.
	fs := newFlags("spec", stderr)
	asJSON := fs.Bool("json", false, "print a JSON Schema instead of Markdown")
	all := fs.Bool("all", false, "print every page as one document")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 1 || len(pos) == 1 && (*asJSON || *all) || *asJSON && *all {
		fmt.Fprintf(stderr, "looprail: spec takes one page, --all or --json: %s\n", specUsage)
		return 2
	}
	var out []byte
	switch {
	case *asJSON:
		out, err = specdoc.JSONSchema()
	case *all:
		out, err = lrinfo.SpecAll()
	case len(pos) == 1:
		out, err = lrinfo.SpecPageText(pos[0])
	default:
		out, err = lrinfo.Spec()
	}
	var noPage specdoc.NoPageError
	if errors.As(err, &noPage) {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 1
	}
	if _, err := stdout.Write(out); err != nil {
		return 1
	}
	return 0
}
