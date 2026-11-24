// Package render draws a self-contained Line, Detail and Setup page for a file,
// a folder of looprails, or a live run.
package render

import (
	"bytes"

	"fmt"
	"html/template"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Version is set once at startup by the executable.
var Version = "dev"

// HTML renders f, whose looprail steps must already be loaded.
func HTML(f *spec.File) ([]byte, error) {
	return execute(newDoc(f))
}

// Live renders f as HTML does, for a run's page: each step is marked with
// its path, and the page carries a second script that follows the run's
// events from the address events beside the page, shows what the run asks
// and posts the answers to answer. Every path on the page is absolute: a
// looprail step's path is taken from base, as it was when the files loaded.
func Live(f *spec.File, base string) ([]byte, error) {
	return LiveRun(f, base, RunLimits{})
}

// LiveRun renders f as Live does, and shows on the page's Setup view
// the limits the run uses: run's overrides over the files', and the
// home's kind limits.
func LiveRun(f *spec.File, base string, run RunLimits) ([]byte, error) {
	return execute(newLiveDoc(f, base, run))
}

// Folder renders the files of the folder at path as one page. A looprail
// step's path is relative to base, as it was when the files loaded.
func Folder(path, base string, entries []Entry) ([]byte, error) {
	return execute(newFolderDoc(path, base, entries))
}

func execute(d *doc) ([]byte, error) {
	d.Version = Version
	t, err := template.New("page.html.tmpl").Parse(pageAssets.Template)
	if err != nil {
		return nil, fmt.Errorf("render: page.html.tmpl: %w", err)
	}
	var b bytes.Buffer
	if err := t.Execute(&b, d); err != nil {
		return nil, fmt.Errorf("render: page.html.tmpl: %w", err)
	}
	return b.Bytes(), nil
}
