package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

const specUsage = "looprail spec [<page> | --all | --json | --std]"

// specCmd prints the format, and sets page to the page telemetry records.
func specCmd(args []string, stdout, stderr io.Writer, page *string) int {
	// Another program can serve the spec from lrinfo, so both print the same bytes.
	fs := newFlags("spec", stderr)
	asJSON := fs.Bool("json", false, "print a JSON Schema instead of Markdown")
	all := fs.Bool("all", false, "print every page as one document")
	std := fs.Bool("std", false, "print the JSON Schema of the --std protocol's lines instead of the format")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	picked := 0
	for _, on := range []bool{len(pos) > 0, *asJSON, *all, *std} {
		if on {
			picked++
		}
	}
	if len(pos) > 1 || picked > 1 {
		fmt.Fprintf(stderr, "looprail: spec takes one page, --all, --json or --std: %s\n", specUsage)
		return 2
	}
	var out []byte
	switch {
	case *std:
		*page = "std"
		out, err = events.JSONSchema()
	case *asJSON:
		*page = "json"
		out, err = specdoc.JSONSchema()
	case *all:
		*page = "all"
		out, err = lrinfo.SpecAll()
	case len(pos) == 1:
		// The page is named only once it is found, so a typed word is never recorded.
		*page = "unknown"
		out, err = lrinfo.SpecPageText(pos[0])
	default:
		*page = specdoc.IndexName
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
	if len(pos) == 1 {
		*page = specdoc.PageName(pos[0])
	}
	if _, err := stdout.Write(out); err != nil {
		return 1
	}
	return 0
}
