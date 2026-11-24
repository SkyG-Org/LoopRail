package web

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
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

func TestWebServesTheLivePage(t *testing.T) {
	f, base := loadDesignLooprail(t)
	w := New("127.0.0.1:1", "test", nil)
	if err := w.Begin(Page{File: f, Base: base}); err != nil {
		t.Fatal(err)
	}
	page := servedPage(t, w)
	want, err := render.Live(f, base)
	if err != nil || !bytes.Equal(page, want) {
		t.Fatalf("served page differs from live render: %v", err)
	}
	for _, want := range []string{"Served by looprail run --web", `id="runbar"`, "EventSource"} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("the page has no %q", want)
		}
	}
}
