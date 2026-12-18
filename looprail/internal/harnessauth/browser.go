package harnessauth

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/httpx"
)

// shimNames are the commands a harness may open a browser with, which the
// shim stands in for first on its PATH.
var shimNames = []string{"xdg-open", "open", "gio", "gnome-open", "kde-open", "wslview", "sensible-browser", "x-www-browser", "www-browser"}

// shim is a folder of scripts that stand in for a browser: each writes the
// arguments it was given to a file, from which the sign-in takes the link
// the harness opened.
type shim struct {
	dir string
}

func newShim() (*shim, error) {
	dir, err := os.MkdirTemp("", "looprail-browser-")
	if err != nil {
		return nil, err
	}
	log := filepath.Join(dir, "links")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\n"
	for _, name := range shimNames {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			os.RemoveAll(dir)
			return nil, err
		}
	}
	return &shim{dir: dir}, nil
}

// env is base with the shim first on PATH and as BROWSER.
func (s *shim) env(base []string) []string {
	path := s.dir
	for _, kv := range base {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok && v != "" {
			path += string(os.PathListSeparator) + v
		}
	}
	return harness.MergeEnv(base, map[string]string{"PATH": path, "BROWSER": filepath.Join(s.dir, "xdg-open")})
}

// links are the links the harness opened so far.
func (s *shim) links() []string {
	b, err := os.ReadFile(filepath.Join(s.dir, "links"))
	if err != nil {
		return nil
	}
	return findLinks(string(b))
}

func (s *shim) close() { os.RemoveAll(s.dir) }

var linkPattern = regexp.MustCompile(`https?://[^\s"'<>\x60]+`)

// findLinks are the web addresses text holds, in order.
func findLinks(text string) []string {
	var out []string
	for _, l := range linkPattern.FindAllString(text, -1) {
		out = append(out, strings.TrimRight(l, ".,;:)]}"))
	}
	return out
}

// loopbackRedirect is the redirect_uri of link when it is an address on
// this machine, where the browser comes back to: "" when it is none.
func loopbackRedirect(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	r := u.Query().Get("redirect_uri")
	ru, err := url.Parse(r)
	if err != nil || ru.Scheme != "http" {
		return ""
	}
	if httpx.Loopback(ru.Hostname()) {
		return r
	}
	return ""
}
