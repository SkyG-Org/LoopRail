package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

// postControl is the answer to POST control, under token, on w, with body
// and the headers the page's own fetch sends, changed by edit.
func postControl(w *Web, token, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/"+token+"/control", strings.NewReader(body))
	req.Host = "127.0.0.1:1"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:1")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if edit != nil {
		edit(req)
	}
	w.Handler().ServeHTTP(rec, req)
	return rec
}

func (w *Web) view() runView {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.run
}

func TestControlDoesTheActionThePagePosts(t *testing.T) {
	w := New(render.V2, "127.0.0.1:1", "test", nil)
	var did []string
	w.SetControlNote(func(action string) error {
		if action == "resume" {
			return errors.New("the run is not paused")
		}
		did = append(did, action)
		return nil
	}, "a note")
	if v := w.view(); !v.Controls || v.ControlNote != "a note" {
		t.Errorf("the run view offers controls %v, note %q", v.Controls, v.ControlNote)
	}
	for _, action := range []string{"pause", "kill"} {
		if rec := postControl(w, "test", `{"action":"`+action+`"}`, nil); rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", action, rec.Code, rec.Body)
		}
	}
	if strings.Join(did, ",") != "pause,kill" {
		t.Errorf("did %v", did)
	}
	if rec := postControl(w, "test", `{"action":"resume"}`, nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not paused") {
		t.Errorf("an action that does not apply: %d %s", rec.Code, rec.Body)
	}
	w.Paused(engine.Paused)
	if v := w.view(); v.Pause != engine.Paused {
		t.Errorf("the run view's pause is %q", v.Pause)
	}
}

func TestControlRefusesWhatIsNotThePage(t *testing.T) {
	w := New(render.V2, "127.0.0.1:1", "test", nil)
	did := 0
	w.SetControl(func(string) error { did++; return nil })
	for _, tt := range []struct {
		name  string
		token string
		body  string
		edit  func(*http.Request)
		want  int
	}{
		{"a GET", "test", "", func(r *http.Request) { r.Method = http.MethodGet }, http.StatusMethodNotAllowed},
		{"a wrong token", "0123456789abcdef", `{"action":"kill"}`, nil, http.StatusNotFound},
		{"a foreign host", "test", `{"action":"kill"}`, func(r *http.Request) { r.Host = "evil.example:1" }, http.StatusMisdirectedRequest},
		{"another origin", "test", `{"action":"kill"}`, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, http.StatusForbidden},
		{"another site", "test", `{"action":"kill"}`, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		{"a form", "test", `{"action":"kill"}`, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusForbidden},
		{"no JSON", "test", `kill`, nil, http.StatusBadRequest},
		{"an unknown action", "test", `{"action":"nap"}`, nil, http.StatusBadRequest},
	} {
		if rec := postControl(w, tt.token, tt.body, tt.edit); rec.Code != tt.want {
			t.Errorf("%s: %d, want %d: %s", tt.name, rec.Code, tt.want, rec.Body)
		}
	}
	if did != 0 {
		t.Errorf("a refused post did %d actions", did)
	}
}

func TestControlIsAConflictWithNoHookOrOnceTheRunIsOver(t *testing.T) {
	w := New(render.V2, "127.0.0.1:1", "test", nil)
	if rec := postControl(w, "test", `{"action":"pause"}`, nil); rec.Code != http.StatusConflict {
		t.Errorf("with no hook: %d", rec.Code)
	}
	did := 0
	w.SetControl(func(string) error { did++; return nil })
	w.SetControl(nil)
	if rec := postControl(w, "test", `{"action":"pause"}`, nil); rec.Code != http.StatusConflict || did != 0 {
		t.Errorf("with the hook taken away: %d, did %d", rec.Code, did)
	}
	w.SetControl(func(string) error { did++; return nil })
	w.Paused(engine.Pausing)
	w.Done(1)
	if rec := postControl(w, "test", `{"action":"kill"}`, nil); rec.Code != http.StatusConflict || did != 0 {
		t.Errorf("once the run is over: %d, did %d", rec.Code, did)
	}
	if v := w.view(); v.Controls || v.Pause != "" {
		t.Errorf("an ended run still offers controls %v, pause %q", v.Controls, v.Pause)
	}
}
