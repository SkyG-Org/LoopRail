package cli

import (
	"errors"
	"flag"
	"io"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

func init() {
	register(&node{
		name: "spec", group: "Looprails", position: 60, usage: "[page]",
		summary: "Print the looprail file format", example: "looprail spec kinds/api",
		details: []string{
			"With no page, the index, which names every page but each proposal's own, which the proposals page names; with a page, such as kinds/api, that page; with --all, every page as one document.",
			"A page that does not exist exits 2, naming the pages. --json prints the format as a JSON Schema instead.",
			"--std prints the JSON Schema of the --std protocol's lines instead, the bytes of looprail-std.schema.json: a definition per event and per reply, and event and reply, which match any of them.",
			"The MCP tool get_looprail_file_spec serves the same pages.",
		},
		arguments: []argument{{name: "page", complete: completeSpecPage, about: "A page of the format, such as kinds/api. The index when left out. Not with --all, --json or --std."}},
		conflicts: [][]string{{"json", "all", "std"}},
		exits: []exitCode{
			{0, "Printed."},
			{1, "It could not print."},
			{2, "No such page, or the invocation was wrong."},
		},
		output: func() (*jsonschema.Schema, error) {
			return &jsonschema.Schema{
				Ref:         "https://json-schema.org/draft/2020-12/schema",
				Description: "The looprail file format, or with --std the --std protocol's lines, as a JSON Schema.",
			}, nil
		},
		flags: func(fs *flag.FlagSet) { specFlags(fs) },
		run:   func(c *call) int { return specCmd(c.args, c.stdout, c.stderr, &c.ev.Page) },
	})
}

// specFlags registers the flags of spec on fs.
func specFlags(fs *flag.FlagSet) (asJSON, all, std *bool) {
	asJSON = fs.Bool("json", false, "print a JSON Schema instead of Markdown")
	all = fs.Bool("all", false, "print every page as one document")
	std = fs.Bool("std", false, "print the JSON Schema of the --std protocol's lines instead of the format")
	return asJSON, all, std
}

// specCmd prints the format, and sets page to the page telemetry records.
func specCmd(args []string, stdout, stderr io.Writer, page *string) int {
	// Another program can serve the spec from lrinfo, so both print the same bytes.
	fs := newFlags("spec", stderr)
	asJSON, all, std := specFlags(fs)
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
		drawOn(stderr).Error("spec takes one page, --all, --json or --std")
		return usageError(stderr, "spec")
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
		drawOn(stderr).Error(err.Error())
		return 2
	}
	if err != nil {
		drawOn(stderr).Error(err.Error())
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
