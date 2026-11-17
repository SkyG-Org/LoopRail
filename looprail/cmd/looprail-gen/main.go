// Command looprail-gen writes looprail's SPEC.md, looprail.schema.json, PROTOCOL.md and
// MCP.md from the code. With -pages it writes only docs/looprail.html.
// Run it from looprail/: go run ./cmd/looprail-gen
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SkyG-Org/LoopRail/looprail/internal/docgen/guidedoc"
	"github.com/SkyG-Org/LoopRail/looprail/internal/docgen/specdoc"
)

const dir = "."

func main() {
	pages := flag.Bool("pages", false, "write only docs/looprail.html")
	flag.Parse()
	if err := run(*pages); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(pages bool) error {
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("run it from looprail/: %w", err)
	}
	if pages {
		return guidedoc.WritePage()
	}
	md, err := specdoc.Markdown()
	if err != nil {
		return err
	}
	schema, err := specdoc.JSONSchema()
	if err != nil {
		return err
	}
	for name, data := range map[string][]byte{specdoc.MarkdownFile: md, specdoc.SchemaFile: schema} {
		path := filepath.Join(dir, name)
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
			continue
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
		fmt.Printf("wrote %s\n", path)
	}
	return guidedoc.Write()
}
