// Package sitetest builds the site from the checkout's site/ for tests, and
// holds the tests of the built site. A page's tests call Build and read the
// page with Page.
package sitetest

import (
	"html/template"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/sitegen/build"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/guide"
)

// Pages are the files a build writes, relative to its output folder.
var Pages = []string{"index.html", "docs/index.html", "cheatsheet/index.html", "guide/index.html"}

// Root is the checkout's top folder.
func Root(t testing.TB) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot find the checkout")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

// Build builds the checkout's site with version, "" for a dev build, into a
// temp folder, and returns that folder.
func Build(t testing.TB, version string) string {
	t.Helper()
	root := Root(t)
	out := t.TempDir()
	err := build.Build(build.Options{
		Site:     filepath.Join(root, "site"),
		Out:      out,
		Examples: filepath.Join(root, "docs", "examples"),
		Guide:    func() (template.HTML, error) { return guide.Body(root) },
		Version:  version,
	})
	if err != nil {
		t.Fatalf("building the site: %v", err)
	}
	return out
}

// Page is the text of the page at name, as Pages names it, in the build out.
func Page(t testing.TB, out, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
