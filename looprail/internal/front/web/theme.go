package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"html"
	"net/http"

	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// Themes reads and saves the look the pages show, which the person's
// config file keeps and their Theme dialog picks: the command line reads it
// on each load of a page, and saves each change the dialog posts. Either
// may be nil: with no Read the pages show the default look, and with no
// Save a theme reply is refused.
type Themes struct {
	Read func() (userconfig.Theme, error)
	Save func(userconfig.Theme) error
}

var (
	errNoTheme   = errors.New(`a theme is posted as {"reply": "theme", "set": {"mode": "...", "style": "...", "vision": "..."}}`)
	errNoSave    = errors.New("this page cannot save the theme")
	htmlTag      = []byte(`<html lang="en">`)
	defaultTheme = userconfig.DefaultTheme()
)

// themeReply saves the look a person picked, posted as {"reply": "theme",
// "set": {"mode": ..., "style": ..., "vision": ...}}, each value missing
// at its default, and answers with the reason when the config file
// refuses it, which keeps the file as it was.
func (w *Web) themeReply(rw http.ResponseWriter, body []byte) {
	var p struct {
		Set json.RawMessage `json:"set"`
	}
	t := defaultTheme
	if err := json.Unmarshal(body, &p); err != nil || len(p.Set) == 0 || json.Unmarshal(p.Set, &t) != nil {
		respond(rw, http.StatusBadRequest, reply{Error: errNoTheme.Error()})
		return
	}
	if err := t.Check(); err != nil {
		respond(rw, http.StatusBadRequest, reply{Error: err.Error()})
		return
	}
	w.mu.Lock()
	save := w.themes.Save
	w.mu.Unlock()
	if save == nil {
		respond(rw, http.StatusConflict, reply{Error: errNoSave.Error()})
		return
	}
	if err := save(t); err != nil {
		respond(rw, http.StatusConflict, reply{Error: err.Error()})
		return
	}
	respond(rw, http.StatusOK, reply{OK: true})
}

// themed is page with the look the config file keeps now on its <html>,
// so it paints in it with no script, and marked as served, so its head
// script takes no look from the browser. A file that does not load shows
// the default look.
func (w *Web) themed(page []byte) []byte {
	w.mu.Lock()
	read := w.themes.Read
	w.mu.Unlock()
	t := defaultTheme
	if read != nil {
		if got, err := read(); err == nil && got.Check() == nil {
			t = got
		}
	}
	return withTheme(page, t)
}

// withTheme is page with the attributes of t on its <html>: data-theme,
// data-palette and data-vision, each but at its default, and
// data-theme-store="config".
func withTheme(page []byte, t userconfig.Theme) []byte {
	attrs := ` data-theme-store="config"`
	for _, a := range []struct{ name, value, def string }{
		{"data-theme", t.Mode, defaultTheme.Mode},
		{"data-palette", t.Style, defaultTheme.Style},
		{"data-vision", t.Vision, defaultTheme.Vision},
	} {
		if a.value != a.def {
			attrs += " " + a.name + `="` + html.EscapeString(a.value) + `"`
		}
	}
	tag := append(append(bytes.Clone(htmlTag[:len(htmlTag)-1]), attrs...), '>')
	return bytes.Replace(page, htmlTag, tag, 1)
}
