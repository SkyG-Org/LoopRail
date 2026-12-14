// Command sitegen builds the website from site/ into site/out/. Run it from
// looprail/: go run ./sitegen --version <YYYY.M.D>. With no version the
// build is a dev build. It reads the examples and the guides of the checkout
// the site folder is in. The build package says how a page is made.
// looprail-dev gen site runs it, and docs/contributing/site.md covers it.
//
// Its packages: build builds site/ into site/out/, guide builds the Spec
// page's body from the code, highlight colours code at build time,
// linkcheck checks the built pages' links, and sitetest tests the built
// site.
package main

import (
	"flag"
	"fmt"
	"html/template"
	"os"
	"path/filepath"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/build"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/guide"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "sitegen:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("sitegen", flag.ContinueOnError)
	version := fs.String("version", "", "the release's `YYYY.M.D`; none makes a dev build")
	site := fs.String("site", "../site", "the site `folder`, with templates/, static/ and mds/")
	out := fs.String("out", "", "the `folder` to write the pages to (default <site>/out)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *out == "" {
		*out = filepath.Join(*site, "out")
	}
	return build.Build(options(*site, *out, *version))
}

// options are the build's options for the site folder site: the examples and
// the guides it reads are those of the checkout that holds site.
func options(site, out, version string) build.Options {
	root := filepath.Join(site, "..")
	return build.Options{
		Site:     site,
		Out:      out,
		Examples: filepath.Join(root, "docs", "examples"),
		Guide:    func() (template.HTML, error) { return guide.Body(root) },
		Version:  version,
		Served:   served(),
	}
}

// served are the files the Nix package adds beside the pages: install.sh, the
// link previews' pictures og.gif and og.png and the JSON Schema, named as its
// $id names it.
func served() []string {
	return []string{"install.sh", "og.gif", "og.png", fmt.Sprintf("looprail-%d.schema.json", spec.Current().Major)}
}
