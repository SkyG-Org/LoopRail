package web

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

const designLooprail = `
[metadata]
spec_version = "0.1.0"
name = "design"

[[step.first]]
kind = "shell"
description = "Passes."
run = ["true"]
`

func loadDesignLooprail(t *testing.T) (*spec.File, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "design.toml")
	if err := os.WriteFile(path, []byte(designLooprail), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return f, dir
}

// servedPage is the page w serves after Begin.
func servedPage(t *testing.T, w *Web) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test/", nil)
	req.Host = "127.0.0.1:1"
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET the page: %d %s", rec.Code, rec.Body)
	}
	page, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// The page a Web serves is the live page of the design it was made with.
func TestWebServesItsDesign(t *testing.T) {
	f, base := loadDesignLooprail(t)
	classic, err := render.Live(f, base)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := render.V2.Live(f, base)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(classic, v2) {
		t.Fatal("the classic and V2 live pages are the same")
	}
	for _, c := range []struct {
		name   string
		design render.Design
		want   []byte
	}{
		{"classic", render.Classic, classic},
		{"v2", render.V2, v2},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := New(c.design, "127.0.0.1:1", "test", nil)
			if err := w.Begin(f, base); err != nil {
				t.Fatal(err)
			}
			if page := servedPage(t, w); !bytes.Equal(page, c.want) {
				t.Errorf("the page is not the %s live page", c.name)
			}
		})
	}
	w := New(render.V2, "127.0.0.1:1", "test", nil)
	if err := w.Begin(f, base); err != nil {
		t.Fatal(err)
	}
	page := servedPage(t, w)
	for _, want := range []string{"Served by looprail run --web2", `id="runbar"`, "EventSource"} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("the V2 page has no %q", want)
		}
	}
}
