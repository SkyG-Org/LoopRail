// Command looprail-gen writes looprail.schema.json,
// looprail-std.schema.json for the --std protocol's lines, the Python
// protocol module and the Python Looprail model, from the code. The spec and reference pages are no files:
// looprail spec serves the spec, and the site is built from both.
// nix/dev/generated-files.toml lists what it writes, and a test
// keeps the list in step.
// Run it from looprail/: go run ./cmd/looprail-gen. looprail-dev gen runs it.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/python"
	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

const dir = "."

const usage = `looprail-gen writes looprail's two JSON Schemas, the Python protocol module and the Python Looprail model from its code.

Usage:
  looprail-gen

Run it from looprail/, as looprail-dev gen does: go run ./cmd/looprail-gen

Flags:
  -h, --help  print this help
`

func main() {
	err := parseArgs(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(usage)
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "looprail-gen: %v\nRun looprail-gen --help for its flags.\n", err)
		os.Exit(2)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// parseArgs reads the command line, which takes no argument and no flag but
// the help. It returns flag.ErrHelp for -h or --help.
func parseArgs(args []string) error {
	set := flag.NewFlagSet("looprail-gen", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	if err := set.Parse(args); err != nil {
		return err
	}
	if set.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q: looprail-gen takes none", set.Arg(0))
	}
	return nil
}

func run() error {
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("run it from looprail/: %w", err)
	}
	files, err := generate()
	if err != nil {
		return err
	}
	for path, data := range files {
		if err := put(filepath.Join("..", path), data); err != nil {
			return err
		}
	}
	return nil
}

// generate is every file run writes, keyed by its path from the repo root.
func generate() (map[string][]byte, error) {
	schema, err := specdoc.JSONSchema()
	if err != nil {
		return nil, err
	}
	std, err := events.JSONSchema()
	if err != nil {
		return nil, err
	}
	py, err := python.Module(std)
	if err != nil {
		return nil, err
	}
	model, err := python.LooprailModel(schema)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		filepath.Join("looprail", specdoc.SchemaFile): schema,
		filepath.Join("looprail", events.SchemaFile):  std,
		python.File:      py,
		python.ModelFile: model,
	}, nil
}

func put(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", path)
	return nil
}
