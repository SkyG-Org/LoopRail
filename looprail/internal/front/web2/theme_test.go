package web2

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// themeProbe drives the Theme dialog of a served Simple page, whose
// server printed the style moss on <html> and refuses the second save.
// It leaves an old looprail-theme of the sun and moon button in the
// browser before the head script runs, which a served page does not take.
const themeProbe = `<script>
try { localStorage.setItem('looprail-theme', 'dark'); } catch (e) {}
window.EventSource = class { constructor() {} set onmessage(fn) {} close() {} };
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var $ = function (s) { return document.querySelector(s); }, $$ = function (s) { return [].slice.call(document.querySelectorAll(s)); };
  var fail = function (m) { throw new Error(m); };
  var until = async function (ok, what) { for (var end = Date.now() + 3000; !ok();) { if (Date.now() > end) fail('timed out waiting for ' + (typeof what === 'function' ? what() : what)); await new Promise(function (r) { setTimeout(r, 10); }); } };
  var root = document.documentElement, btn = $('#theme-open'), dlg = $('#theme-dialog'), status = $('[data-thm-status]');
  var narrow = innerWidth <= 480;
  try {
    if (root.dataset.theme || root.dataset.palette !== 'moss') fail('the page took ' + root.dataset.theme + ' ' + root.dataset.palette + ' over what the server printed');
    if (!(btn instanceof HTMLButtonElement) || btn.type !== 'button' || btn.getAttribute('aria-label') !== 'Theme' || btn.getAttribute('aria-haspopup') !== 'dialog') fail('the Theme button is ' + (btn && btn.outerHTML));
    if ($$('.theme-toggle, [data-theme-toggle], svg.moon, svg.sun').length) fail('the sun and moon button is still on the page');
    var b = btn.getBoundingClientRect();
    if (b.height < 40 || b.width < 44) fail('the Theme button is ' + b.width + 'x' + b.height);
    btn.focus();
    btn.click();
    if (!dlg.open || document.activeElement !== $('#thm-mode') || btn.getAttribute('aria-expanded') !== 'true') fail('the dialog did not open with focus on Mode');
    if ($('#thm-mode').value !== 'auto' || $('#thm-style').value !== 'moss' || $('#thm-vision').value !== 'none') fail('the dialog shows ' + $('#thm-mode').value + ' ' + $('#thm-style').value + ' ' + $('#thm-vision').value);
    if (status.textContent !== 'Saved to ~/.looprail/config.toml') fail('the status says ' + status.textContent);
    dlg.getAnimations().forEach(function (an) { an.finish(); });
    var d = dlg.getBoundingClientRect(), w = document.documentElement.clientWidth;
    if (narrow) {
      if (Math.abs(d.left) > 1 || Math.abs(d.right - w) > 1 || Math.abs(d.bottom - document.documentElement.clientHeight) > 1) fail('at ' + innerWidth + 'px the dialog is no bottom sheet: ' + JSON.stringify(d));
      $$('#theme-dialog select, #theme-dialog button').forEach(function (e) { var r = e.getBoundingClientRect(); if (r.height < 44 || r.width < 44) fail(e.outerHTML.slice(0, 60) + ' is ' + r.width + 'x' + r.height); });
    } else {
      if (Math.abs(d.width - 21.5 * 16) > 2 || d.top < b.bottom || Math.abs(d.right - b.right) > 2) fail('the dialog is not under the button, right-aligned to it: ' + JSON.stringify(d) + ' under ' + JSON.stringify(b));
    }
    if (document.documentElement.scrollWidth > w) fail('the page is ' + document.documentElement.scrollWidth + 'px wide in ' + w);
    if ($$('.thm-sw i').length !== 16) fail('the swatches are ' + $$('.thm-sw i').length);

    var pick = function (choice, value) { var s = $('#thm-' + choice); s.value = value; s.dispatchEvent(new Event('change', { bubbles: true })); };
    pick('mode', 'dark');
    if (root.dataset.theme !== 'dark' || $('#thm-mode-hint').textContent !== 'Stays dark, whatever the device does.') fail('Dark did not show at once');
    await until(function () { return status.dataset.state === 'saved'; }, 'the save of Dark: ' + status.textContent);
    pick('vision', 'deuteranopia');
    if (root.dataset.vision !== 'deuteranopia') fail('Deuteranopia did not show at once');
    await until(function () { return status.dataset.state === 'error'; }, 'the refused save: ' + status.textContent);
    if (status.textContent !== 'Not saved: ~/.looprail/config.toml is managed and read-only: root owns it, and looprail never writes it. This tab keeps your choice.') fail('the status says ' + status.textContent);
    if (root.dataset.vision !== 'deuteranopia' || root.dataset.theme !== 'dark') fail('the refused save dropped the choice');
    if (localStorage.getItem('looprail-theme-style') !== null || localStorage.getItem('looprail-color-vision') !== null) fail('a served page saved in the browser');

    // Escape asks the dialog to close, as requestClose does.
    if (dlg.requestClose) dlg.requestClose(); else dlg.close();
    await until(function () { return !dlg.open && document.activeElement === btn && btn.getAttribute('aria-expanded') === 'false'; }, function () { return 'the dialog closing and giving the focus back: ' + JSON.stringify([dlg.open, document.activeElement && document.activeElement.id, btn.getAttribute('aria-expanded'), typeof dlg.requestClose]); });
    btn.click();
    var r = dlg.getBoundingClientRect();
    dlg.dispatchEvent(new MouseEvent('click', { bubbles: true, clientX: Math.max(0, r.left - 5), clientY: Math.max(0, r.top - 5) }));
    if (dlg.open || document.activeElement !== btn) fail('a click on the backdrop did not close the dialog');
    document.body.dataset.test = 'passed';
  } catch (e) {
    document.body.dataset.failure = e.message;
  }
}, 50); });
</script>`

// The Theme button of a served Simple page opens its dialog: by a native
// button, with focus on Mode, under the button and right-aligned to it on
// a desktop and a sheet across the bottom of a phone with 44px controls.
// A change shows at once and posts the whole look as a theme reply; a
// refused save says why and keeps the choice; the browser keeps nothing.
func TestTheThemeDialogPostsTheLook(t *testing.T) {
	browsertest.Chromium(t)
	run := model.New()
	run.Apply(&events.Run{Event: "run", State: events.RunRunning})
	run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "build", Kind: "shell"}}})
	page, err := Page(Build(Input{Run: run, Now: time.Now()}))
	if err != nil {
		t.Fatal(err)
	}
	html := strings.Replace(string(page), `<html lang="en">`, `<html lang="en" data-theme-store="config" data-palette="moss">`, 1)
	html = strings.Replace(html, "<head>", "<head>"+themeProbe, 1)
	var mu sync.Mutex
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(rw, html)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/reply" {
			http.NotFound(rw, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		posts = append(posts, string(b))
		n := len(posts)
		mu.Unlock()
		rw.Header().Set("Content-Type", "application/json")
		if n%2 == 0 {
			rw.WriteHeader(http.StatusConflict)
			json.NewEncoder(rw).Encode(map[string]string{"error": "~/.looprail/config.toml is managed and read-only: root owns it, and looprail never writes it"})
			return
		}
		json.NewEncoder(rw).Encode(map[string]bool{"ok": true})
	}))
	defer srv.Close()
	for _, size := range []string{"390,844", "1440,900"} {
		mu.Lock()
		posts = nil
		mu.Unlock()
		browsertest.Browse(t, 10*time.Second, size, srv.URL+"/")
		mu.Lock()
		want := []string{`{"reply":"theme","set":{"mode":"dark","style":"moss","vision":"none"}}`, `{"reply":"theme","set":{"mode":"dark","style":"moss","vision":"deuteranopia"}}`}
		if strings.Join(posts, "\n") != strings.Join(want, "\n") {
			t.Errorf("at %s the page posted:\n%s\nwant:\n%s", size, strings.Join(posts, "\n"), strings.Join(want, "\n"))
		}
		mu.Unlock()
	}
}
