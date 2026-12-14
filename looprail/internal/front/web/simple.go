package web

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web/simple"
)

const (
	// redrawEvery bounds how often a simple page is drawn again while the
	// run's events come fast, as when it reads what the run wrote
	// before the page opened.
	redrawEvery = 200 * time.Millisecond
	// retimeEvery is how often a simple page is drawn again with no event,
	// as its estimate moves with time.
	retimeEvery = 5 * time.Second
)

func (w *Web) isExpertFirst() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.expertFirst
}

// simpleView is the Simple page as the run stands now, in its view view,
// with the step or item pin pinned and the header's sections open names
// open.
func (w *Web) simpleView(view, pin, open string) simple.View {
	w.mu.Lock()
	in := simple.Input{View: view, Gen: w.gen, Pin: pin, Open: open, Retitle: w.mayRetitle(), Waits: w.waits.Clone(), Over: w.over, Exit: w.exit,
		Version: render.Version, UpdateURL: w.updateURL, Root: w.recorded}
	if pin != "" {
		in.Lines = w.simpleLines()
	}
	if w.titled != nil {
		title := *w.titled
		in.Title = &title
	}
	if w.over && w.exit == nil {
		in.Left = w.verdict
	}
	w.mu.Unlock()
	in.Now = time.Now()
	var v simple.View
	w.model.Read(func(run *model.Run) {
		in.Run = run
		v = simple.Build(in)
	})
	return v
}

// simpleLines are the last lines each step wrote in the run it is on, as
// the Steps panel of the simple page shows a running step's: only a page
// with a stop pinned draws them. w.mu must be held.
func (w *Web) simpleLines() map[string][]simple.Line {
	out := map[string][]simple.Line{}
	for name, ls := range w.live {
		times, ok := w.times[name]
		if !ok {
			continue
		}
		recent := ls.runOf(times.now).recent
		if len(recent) == 0 {
			continue
		}
		lines := make([]simple.Line, len(recent))
		for i, l := range recent {
			lines[i] = simple.Line{Item: l.Item, Kind: l.Kind, Text: l.Text}
		}
		out[name] = lines
	}
	return out
}

// offersGen says the Simple page offers its Gen view: the flag
// features.gen is on, and the run has an operator.
func (w *Web) offersGen() bool {
	w.mu.Lock()
	gen := w.gen
	w.mu.Unlock()
	if !gen {
		return false
	}
	has := false
	w.model.Read(func(run *model.Run) { has = run.Operator != nil })
	return has
}

// serveSimple serves the simple page, drawn whole as the run stands now.
// Its Gen view, simple?view=gen, sends the page to the Simple page, keeping
// open, while the flag features.gen is off or the run has no operator.
// It needs no script to show the run's progress, but its requests, its
// controls, its outputs and its operator are the Expert page's, which its
// scripts draw from the run's events.
func (w *Web) serveSimple(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	begun := w.page != nil
	w.mu.Unlock()
	if !begun {
		http.Error(rw, "the looprail is still loading; reload in a moment", http.StatusServiceUnavailable)
		return
	}
	q := r.URL.Query()
	view := q.Get("view")
	if view == simple.ViewGen && !w.offersGen() {
		to := "simple"
		if open := q.Get("open"); open != "" {
			to += "?open=" + url.QueryEscape(open)
		}
		http.Redirect(rw, r, to, http.StatusFound)
		return
	}
	page, err := simple.Page(w.simpleView(view, q.Get("pin"), q.Get("open")))
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	writePage(rw, w.themed(page))
}

// serveView sends the simple page's parts that changed, drawn again as the
// run's view changes and as time passes, as events of simple.Update, the
// first with every part. A page that follows them counts as open, and the
// run's end waits for it as for one that follows the events.
func (w *Web) serveView(rw http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(rw)
	h := rw.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	q := r.URL.Query()
	pin, view := q.Get("pin"), q.Get("view")
	// A page that draws only some of the parts, as the Expert page draws
	// the header's Ask Operator control, inputs and status bar, names them.
	var only []string
	if ps := q.Get("parts"); ps != "" {
		only = strings.Split(ps, ",")
	}
	w.mu.Lock()
	finished := w.finished
	if w.over {
		finished = nil
	} else {
		w.pages.Add(1)
	}
	w.watching++
	w.stir()
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.watching--
		w.stir()
		w.mu.Unlock()
		if finished != nil {
			w.pages.Done()
		}
	}()
	rw.WriteHeader(http.StatusOK)
	sent := map[string]string{}
	push := func() (bool, error) {
		u, err := simple.UpdateOf(w.simpleView(view, pin, ""))
		if err != nil {
			return false, err
		}
		if only != nil {
			maps.DeleteFunc(u.Parts, func(name, _ string) bool { return !slices.Contains(only, name) })
		}
		changed := false
		for name, html := range u.Parts {
			if last, ok := sent[name]; ok && last == html {
				delete(u.Parts, name)
				continue
			}
			sent[name], changed = html, true
		}
		head := u.Title + "\x00" + u.Icon + "\x00" + u.End + "\x00" + strconv.Itoa(u.Needs)
		if !changed && sent[""] == head {
			return false, nil
		}
		sent[""] = head
		b, err := json.Marshal(u)
		if err != nil {
			return false, err
		}
		if err := writeEvent(rw, b); err != nil {
			return false, err
		}
		return true, rc.Flush()
	}
	if _, err := push(); err != nil {
		return
	}
	tick := time.NewTicker(retimeEvery)
	defer tick.Stop()
	for {
		w.mu.Lock()
		redrawn := w.redrawn
		w.mu.Unlock()
		select {
		case <-redrawn:
			select {
			case <-time.After(redrawEvery):
			case <-r.Context().Done():
				return
			}
		case <-finished:
			_, err := push()
			finished = nil
			w.pages.Done()
			if err != nil {
				return
			}
			continue
		case <-tick.C:
			wrote, err := push()
			if err == nil && !wrote {
				_, err = io.WriteString(rw, ": keep-alive\n\n")
				if err == nil {
					err = rc.Flush()
				}
			}
			if err != nil {
				return
			}
			continue
		case <-w.closing:
			push()
			return
		case <-r.Context().Done():
			return
		}
		if _, err := push(); err != nil {
			return
		}
	}
}
