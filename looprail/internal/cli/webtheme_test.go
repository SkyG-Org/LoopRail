package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Theme dialog of a run's pages saves the look to ~/.looprail/config.toml
// under [web], and both pages paint in it on their next load, with no
// script; Reset unsets the three keys. A post from another site and a file
// others can read are refused, and leave the file as it was.
func TestWebSavesTheLookToTheConfigFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	config := filepath.Join(home, ".looprail", "config.toml")
	r, q := waitingRun(t, context.Background())
	look := map[string]any{"set": map[string]string{"mode": "dark", "style": "moss", "vision": "deuteranopia"}}
	if code, body := reply(t, r.url, "theme", look); code != http.StatusOK {
		t.Fatalf("the look: %d %v", code, body)
	}
	saved, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(saved, []byte("[web]\ntheme_mode = \"dark\"\ntheme_style = \"moss\"\ncolor_vision = \"deuteranopia\"\n")) {
		t.Errorf("the config file holds:\n%s", saved)
	}
	for _, page := range []string{"simple", "expert", ""} {
		resp, err := http.Get(r.url + page)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !bytes.Contains(b, []byte(`<html lang="en" data-theme-store="config" data-theme="dark" data-palette="moss" data-vision="deuteranopia">`)) {
			t.Errorf("the page at %q does not paint in the saved look: %.200s", page, b)
		}
	}

	req, _ := http.NewRequest(http.MethodPost, r.url+"reply", strings.NewReader(`{"reply":"theme","set":{"mode":"light"}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	if code, _ := do(t, req); code != http.StatusForbidden {
		t.Errorf("a theme from another site: %d", code)
	}
	if b, _ := os.ReadFile(config); !bytes.Equal(b, saved) {
		t.Errorf("a refused post changed the file:\n%s", b)
	}

	if err := os.Chmod(config, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, body := reply(t, r.url, "theme", map[string]any{"set": map[string]string{"mode": "light", "style": "plum", "vision": "none"}}); code != http.StatusConflict || !strings.Contains(body["error"].(string), "config.toml") {
		t.Errorf("a file others can read: %d %v", code, body)
	}
	if b, _ := os.ReadFile(config); !bytes.Equal(b, saved) {
		t.Errorf("a refused write changed the file:\n%s", b)
	}
	if err := os.Chmod(config, 0o600); err != nil {
		t.Fatal(err)
	}

	if code, body := reply(t, r.url, "theme", map[string]any{"set": map[string]string{"mode": "auto", "style": "autumn", "vision": "none"}}); code != http.StatusOK {
		t.Fatalf("Reset: %d %v", code, body)
	}
	if b, _ := os.ReadFile(config); bytes.Contains(b, []byte("theme_")) || bytes.Contains(b, []byte("color_vision")) {
		t.Errorf("Reset left a key:\n%s", b)
	}

	if code, _ := r.post(map[string]any{"id": q["id"], "text": "yes"}); code != http.StatusOK {
		t.Fatalf("the page's own post: %d", code)
	}
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
}
