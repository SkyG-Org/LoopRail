// Package render draws a self-contained Line, Detail and Setup page for a file,
// a folder of looprails, or a live run.
package render

import (
	"bytes"
	"fmt"
	"html/template"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Version is set once at startup by the executable.
var Version = "dev"

// HTML renders f, whose looprail steps must already be loaded.
func HTML(f *spec.File) ([]byte, error) {
	return execute(newDoc(f))
}

// Live renders the page of a live run: the run bar and the requests, and
// no looprail. With updateURL, the version links "update available" to it. Its scripts draw the looprail from the run's design event,
// follow the run's events from the address events beside the page, and
// hand what a person does to reply and read what the events point to from
// content.
func Live(updateURL string) ([]byte, error) {
	d := newLiveDoc()
	d.UpdateURL = updateURL
	return execute(d)
}

// LiveServed renders the page Live does as run --web serves it, beside the
// Simple page: its header switches to the Simple page, at simple, and
// draws the run's Ask Operator control, its inputs and its status bar
// from the Simple page's changes, at view.
func LiveServed(updateURL string) ([]byte, error) {
	d := newLiveDoc()
	d.UpdateURL, d.SimpleURL = updateURL, "simple"
	return execute(d)
}

// Folder renders the files of the folder at path as one page. A looprail
// step's path is relative to base, as it was when the files loaded.
func Folder(path, base string, entries []Entry) ([]byte, error) {
	return execute(newFolderDoc(path, base, entries))
}

func execute(d *doc) ([]byte, error) {
	d.Version = Version
	if !d.Live && slices.ContainsFunc(d.Views, func(v *view) bool { return v.State != nil }) {
		d.StateCSS, d.StateJS = template.CSS(pageAssets.StateCSS), template.JS(pageAssets.StateJS)
	}
	t, err := template.New("page.html.tmpl").Parse(pageAssets.Template)
	if err != nil {
		return nil, fmt.Errorf("render: page.html.tmpl: %w", err)
	}
	if _, err := t.New("selector.html.tmpl").Parse(pageAssets.Selector); err != nil {
		return nil, fmt.Errorf("render: selector.html.tmpl: %w", err)
	}
	var b bytes.Buffer
	if err := t.Execute(&b, d); err != nil {
		return nil, fmt.Errorf("render: page.html.tmpl: %w", err)
	}
	return b.Bytes(), nil
}
