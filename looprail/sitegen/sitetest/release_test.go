package sitetest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// releaseFiles are the files of a release: a binary for each release target
// and SHA256SUMS.
func releaseFiles(t *testing.T) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(Root(t), "nix", "packages", "release-targets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var targets []struct{ OS, Arch string }
	if err := json.Unmarshal(b, &targets); err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{"SHA256SUMS": true}
	for _, target := range targets {
		files["looprail-"+target.OS+"-"+target.Arch] = true
	}
	return files
}

var hrefAttr = regexp.MustCompile(`\shref="([^"]*)"`)

// Home and the docs page each link every file of the latest GitHub release,
// and no other download.
func TestTheDownloadsAreTheReleaseTargets(t *testing.T) {
	t.Parallel()
	want := map[string]bool{}
	for file := range releaseFiles(t) {
		want[releaseDownloads+file] = true
	}
	out := Build(t, "")
	for _, name := range []string{"index.html", "docs/index.html"} {
		page := inlineScript.ReplaceAllString(Page(t, out, name), "<script></script>")
		got := map[string]bool{}
		for _, m := range hrefAttr.FindAllStringSubmatch(page, -1) {
			if strings.HasPrefix(m[1], releaseDownloads) {
				got[m[1]] = true
			}
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s links %v, the release has %v", name, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
		}
	}
}

// install.sh downloads from the release the pages' downloads are in.
func TestTheInstallScriptDownloadsFromTheRelease(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(Root(t), "nix", "packages", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*base=(\S+)$`).FindSubmatch(b)
	if m == nil {
		t.Fatal("install.sh sets no base")
	}
	if got := string(m[1]) + "/"; got != releaseDownloads {
		t.Errorf("install.sh downloads from %s, the pages from %s", got, releaseDownloads)
	}
}

// The docs page's Install, site/mds/install.md, links each file of the
// latest release where Home does.
func TestTheInstallGuideDownloadsFromTheRelease(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(Root(t), "site", "mds", "install.md"))
	if err != nil {
		t.Fatal(err)
	}
	files := releaseFiles(t)
	got := map[string]bool{}
	for _, m := range regexp.MustCompile(`\]\(([^)\s]+)\)`).FindAllStringSubmatch(string(b), -1) {
		file := m[1][strings.LastIndex(m[1], "/")+1:]
		if !files[file] {
			continue
		}
		got[file] = true
		if m[1] != releaseDownloads+file {
			t.Errorf("Install links %s, Home %s", m[1], releaseDownloads+file)
		}
	}
	if !maps.Equal(got, files) {
		t.Errorf("Install links %v, the release has %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(files)))
	}
}

// schemaID is the schema's $id. The site's address is its scheme and host,
// as the site serves the schema at its root.
func schemaID(t *testing.T) *url.URL {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(Root(t), "looprail", "looprail.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatal(err)
	}
	id, err := url.Parse(schema.ID)
	if err != nil {
		t.Fatalf("the schema's $id %q: %v", schema.ID, err)
	}
	return id
}

// The install command Home shows before its script names the host it is
// served from is on the site's address.
func TestHomesInstallCommandIsOnTheSite(t *testing.T) {
	t.Parallel()
	id := schemaID(t)
	want := "curl -fsSL " + id.Scheme + "://" + id.Host + "/install.sh | sh"
	if !strings.Contains(Page(t, Build(t, ""), "index.html"), `<code id="install-cmd">`+want+"\n") {
		t.Errorf("Home's install command is not %q", want)
	}
}

// The schema's $id is a file at the root of an https site, named for the
// spec's major version, which is where looprail-site.nix puts the schema.
// The address install writes into tombi.toml is the same file on Pages.
func TestTheSiteServesTheSchemasID(t *testing.T) {
	t.Parallel()
	id := schemaID(t)
	if id.Scheme != "https" || id.Host == "" || id.User != nil || id.RawQuery != "" || id.Fragment != "" {
		t.Errorf("the schema's $id %s is not a plain https address", id)
	}
	if want := fmt.Sprintf("/looprail-%d.schema.json", spec.Current().Major); id.Path != want {
		t.Errorf("the schema's $id %s is not at %s on the site", id, want)
	}
	if path.Base(install.SchemaURL) != path.Base(id.Path) || !strings.HasPrefix(install.SchemaURL, "https://skyg-org.github.io/LoopRail/") {
		t.Errorf("tombi.toml's schema %s is not the file the site serves at %s on its Pages", install.SchemaURL, path.Base(id.Path))
	}
}
