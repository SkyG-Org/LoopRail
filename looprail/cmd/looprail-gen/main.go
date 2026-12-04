// Command looprail-gen writes looprail's spec pages in docs/LRPS,
// looprail.schema.json, looprail-std.schema.json for the --std protocol's
// lines, the reference pages in docs/reference, for the MCP
// tools, the --std protocol and telemetry, and docs/looprail.html from the
// code. It removes any other file of those two folders. With -pages it
// writes only docs/looprail.html, which Git ignores: the site's Nix build
// runs it too. nix/dev/generated-files.toml lists what it writes, and a test
// keeps the two in step.
// Run it from looprail/: go run ./cmd/looprail-gen
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/guidedoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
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
	files, page, err := generate()
	if err != nil {
		return err
	}
	for path, data := range files {
		if err := put(filepath.Join(dir, path), data); err != nil {
			return err
		}
	}
	for _, root := range []string{specdoc.Dir, guidedoc.ReferenceDir} {
		if err := prune(filepath.Join(dir, root), files); err != nil {
			return err
		}
	}
	return put(filepath.Join(dir, guidedoc.PageFile), page)
}

// generate is every file run writes but the guide, keyed by its path from
// looprail/, and the guide, which run writes last to guidedoc.PageFile.
func generate() (map[string][]byte, []byte, error) {
	spec, err := specdoc.Pages()
	if err != nil {
		return nil, nil, err
	}
	schema, err := specdoc.JSONSchema()
	if err != nil {
		return nil, nil, err
	}
	std, err := events.JSONSchema()
	if err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{specdoc.SchemaFile: schema, events.SchemaFile: std}
	for _, p := range spec {
		files[filepath.Join(specdoc.Dir, p.Path)] = p.Text
	}
	guide, page, err := guidedoc.Generate()
	if err != nil {
		return nil, nil, err
	}
	for path, data := range guide {
		files[path] = data
	}
	return files, page, nil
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

// prune removes every file of a generated folder that the generator did not
// write, and the folders that leaves empty.
func prune(root string, written map[string][]byte) error {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if _, ok := written[rel]; ok {
			return nil
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		fmt.Printf("removed %s\n", path)
		return nil
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i > 0; i-- {
		if entries, err := os.ReadDir(dirs[i]); err == nil && len(entries) == 0 {
			if err := os.Remove(dirs[i]); err != nil {
				return err
			}
		}
	}
	return nil
}
