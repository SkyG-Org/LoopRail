package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// served is the page w serves at sub.
func served(t *testing.T, w *Web, sub string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test/"+sub, nil)
	req.Host = "127.0.0.1:1"
	w.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", sub, rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// Both pages carry the look the config file keeps on <html>, read again on
// each load, each value at its default as no attribute, and marked as
// served; a file that does not load shows the default look.
func TestThePagesPaintInTheSavedLook(t *testing.T) {
	look, readErr := userconfig.Theme{Mode: "dark", Style: "moss", Vision: "deuteranopia"}, error(nil)
	w := New("127.0.0.1:1", "test", nil)
	if err := w.Begin(Page{Themes: Themes{Read: func() (userconfig.Theme, error) { return look, readErr }}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		look userconfig.Theme
		err  error
		tag  string
	}{
		{"a saved look", look, nil, `<html lang="en" data-theme-store="config" data-theme="dark" data-palette="moss" data-vision="deuteranopia">`},
		{"only a style", userconfig.Theme{Mode: "auto", Style: "ink-and-cream", Vision: "none"}, nil, `<html lang="en" data-theme-store="config" data-palette="ink-and-cream">`},
		{"a file that does not load", look, errors.New("open to others"), `<html lang="en" data-theme-store="config">`},
		{"a value no key takes", userconfig.Theme{Mode: "dark", Style: `"><script>`, Vision: "none"}, nil, `<html lang="en" data-theme-store="config">`},
	} {
		look, readErr = c.look, c.err
		for _, sub := range []string{"simple", "expert"} {
			if page := served(t, w, sub); !strings.Contains(page, c.tag+"\n") || strings.Count(page, `<html lang="en"`) != 1 {
				t.Errorf("%s: the %s page starts %q", c.name, sub, page[:min(len(page), 160)])
			}
		}
	}
}

// A theme reply saves the look through the command line, and answers with
// the reason a save was refused; a value no key takes, a post with no set,
// a page with nothing to save with and a post from another site save
// nothing.
func TestAThemeReplySavesTheLook(t *testing.T) {
	var saved []userconfig.Theme
	var refuse error
	w := New("127.0.0.1:1", "test", nil)
	if err := w.Begin(Page{Themes: Themes{Save: func(t userconfig.Theme) error {
		if refuse != nil {
			return refuse
		}
		saved = append(saved, t)
		return nil
	}}}); err != nil {
		t.Fatal(err)
	}
	post := func(body string, edit func(*http.Request)) (int, string) {
		rec := postTo(w, "reply", body, edit)
		return rec.Code, rec.Body.String()
	}
	if code, body := post(`{"reply":"theme","set":{"mode":"dark","style":"moss","vision":"deuteranopia"}}`, nil); code != http.StatusOK {
		t.Errorf("a look: %d %s", code, body)
	}
	if code, body := post(`{"reply":"theme","set":{"style":"plum"}}`, nil); code != http.StatusOK {
		t.Errorf("a look with only a style: %d %s", code, body)
	}
	want := []userconfig.Theme{{Mode: "dark", Style: "moss", Vision: "deuteranopia"}, {Mode: "auto", Style: "plum", Vision: "none"}}
	if len(saved) != 2 || saved[0] != want[0] || saved[1] != want[1] {
		t.Errorf("saved %v, want %v", saved, want)
	}
	for _, c := range []struct {
		name, body string
		edit       func(*http.Request)
		code       int
		says       string
	}{
		{"an unknown style", `{"reply":"theme","set":{"mode":"dark","style":"nope","vision":"none"}}`, nil, http.StatusBadRequest, `web.theme_style: takes autumn, hearth`},
		{"no set", `{"reply":"theme"}`, nil, http.StatusBadRequest, "a theme is posted as"},
		{"another site", `{"reply":"theme","set":{"mode":"dark"}}`, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, http.StatusForbidden, "only the run's own page"},
		{"a cross-site post", `{"reply":"theme","set":{"mode":"dark"}}`, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden, "only the run's own page"},
	} {
		if code, body := post(c.body, c.edit); code != c.code || !strings.Contains(body, c.says) {
			t.Errorf("%s: %d %s", c.name, code, body)
		}
	}
	if len(saved) != 2 {
		t.Errorf("a refused post saved: %v", saved)
	}
	refuse = errors.New("~/.looprail/config.toml is managed and read-only: root owns it, and looprail never writes it")
	if code, body := post(`{"reply":"theme","set":{"mode":"light"}}`, nil); code != http.StatusConflict || !strings.Contains(body, "is managed and read-only") {
		t.Errorf("a refused save: %d %s", code, body)
	}

	none := New("127.0.0.1:1", "test", nil)
	if err := none.Begin(Page{}); err != nil {
		t.Fatal(err)
	}
	if rec := postTo(none, "reply", `{"reply":"theme","set":{"mode":"dark"}}`, nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), errNoSave.Error()) {
		t.Errorf("a page with nothing to save with: %d %s", rec.Code, rec.Body)
	}
}
