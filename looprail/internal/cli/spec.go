package cli

import (
	"errors"
	"flag"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

func init() {
	register(&node{
		name: "spec", group: "Looprails", position: 60, usage: "[page]",
		summary: "Print the looprail file format", example: "looprail spec kinds/api",
		details: []string{
			"With no page, the index, which names every page; with a page, such as kinds/api, that page; with --all, every page as one document.",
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
		flags: specFlags,
		run:   specCmd,
	})
}

// specOptions are the flags of spec.
type specOptions struct{ asJSON, all, std bool }

func specFlags(fs *flag.FlagSet) any {
	o := &specOptions{}
	fs.BoolVar(&o.asJSON, "json", false, "print a JSON Schema instead of Markdown")
	fs.BoolVar(&o.all, "all", false, "print every page as one document")
	fs.BoolVar(&o.std, "std", false, "print the JSON Schema of the --std protocol's lines instead of the format")
	return o
}

// specCmd prints the format, and sets the call event's page to the page
// telemetry records.
func specCmd(c *call) int {
	// Another program can serve the spec from lrinfo, so both print the same bytes.
	stdout, stderr, pos, o, page := c.stdout, c.stderr, c.pos, c.opts.(*specOptions), &c.ev.Page
	var err error
	picked := 0
	for _, on := range []bool{len(pos) > 0, o.asJSON, o.all, o.std} {
		if on {
			picked++
		}
	}
	if len(pos) > 1 || picked > 1 {
		drawOn(stderr).Error("spec takes one page, --all, --json or --std")
		return c.usage()
	}
	var out []byte
	switch {
	case o.std:
		*page = "std"
		out, err = events.JSONSchema()
	case o.asJSON:
		*page = "json"
		out, err = specdoc.JSONSchema()
	case o.all:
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
