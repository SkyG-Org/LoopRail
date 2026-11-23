package guidedoc

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The committed generated files are current. The guide, docs/looprail.html,
// is not committed, so it is not among them.
func TestGeneratedGuideIsCurrent(t *testing.T) {
	t.Chdir("../../..")
	files, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files[pageFile]; ok {
		t.Errorf("Files holds %s, which is not committed", pageFile)
	}
	for path, want := range files {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v; run go run ./cmd/looprail-gen from looprail/", path, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date: run go run ./cmd/looprail-gen from looprail/", path)
		}
	}
}

func TestEveryExampleLoads(t *testing.T) {
	t.Chdir("../../..")
	if err := loadExamples(); err != nil {
		t.Fatal(err)
	}
}

func TestShowFilesCopiesEachFileIn(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ex", "a.toml"), []byte("a = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := "Intro\n\n<!-- BEGIN generated file ex/a.toml -->\nstale\n<!-- END generated file ex/a.toml -->\n\nEnd\n"
	md := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(md, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := showFiles(md)
	if err != nil {
		t.Fatal(err)
	}
	want := "Intro\n\n<!-- BEGIN generated file ex/a.toml -->\n```toml\na = 1\n```\n<!-- END generated file ex/a.toml -->\n\nEnd\n"
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if err := os.WriteFile(md, []byte("<!-- BEGIN generated file ex/a.toml -->\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := showFiles(md); err == nil {
		t.Error("a marker with no end is accepted")
	}
}

func TestThePageSplitsTheGuideFromTheSpec(t *testing.T) {
	t.Chdir("../../..")
	b, err := Page()
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	guide, specPart, ok := strings.Cut(page, `<p class="part">Specification</p>`)
	if !ok || !strings.Contains(guide, `<p class="part">User guide</p>`) {
		t.Fatal("the contents have no User guide and Specification parts")
	}
	for _, id := range []string{"quickstart", "glossary", "install", "agent-setup"} {
		if !strings.Contains(guide, `href="#`+id+`"`) {
			t.Errorf("the user guide does not list the section %s", id)
		}
	}
	if !strings.Contains(specPart, `<details class="group" data-group="load-rules">`) {
		t.Error("the load rules are not folded")
	}
}
