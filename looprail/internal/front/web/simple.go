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
	// defaultGenBatch is how long the Gen view collects the live steps'
	// activity before it sends it, unless gen.batch_seconds says otherwise.
	defaultGenBatch = 2 * time.Second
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
	if pin != "" || view == simple.ViewGen {
		in.Lines = w.simpleLines()
	}
	if view == simple.ViewGen {
		in.Agents, in.Decisions = w.genAgents(), w.genDecisions()
		in.QuietOK, in.RedrawEvery = w.genQuiet, w.genRedraw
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

// simpleLines are the last lines each step wrote in the run it is on, with
// when each was written, as the Steps panel of the simple page shows a
// running step's and the Gen view's cards their last: only a page with a
// stop pinned, or the Gen view, draws them. w.mu must be held.
func (w *Web) simpleLines() map[string][]simple.Line {
	out := map[string][]simple.Line{}
	for name, ls := range w.live {
		times, ok := w.times[name]
		if !ok {
			continue
		}
		recent := withinTimed(ls.lines, times.now.win, recentEntries)
		if len(recent) == 0 {
			continue
		}
		lines := make([]simple.Line, len(recent))
		for i, l := range recent {
			lines[i] = simple.Line{Item: l.Item, Kind: l.Kind, Text: l.Text, At: l.at}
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
//
// On the Gen view a change of state goes out at once, within redrawEvery:
// a step that starts, passes, fails or is sent back, an item, a request
// that opens or closes, a report. The live steps' activity, their last
// lines and their counts, is batched: a change of the ActivityParts alone,
// with the same live key, opens a window of w.genBatch from that first
// change, and the window's end sends the newest of each part at once. A
// change of state inside a window sends the activity waiting with it.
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
	batch := w.genBatch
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
	liveKey := ""
	// window is the batch window's end, nil while none is open.
	var window <-chan time.Time
	var timer *time.Timer
	closeWindow := func() {
		if timer != nil {
			timer.Stop()
		}
		timer, window = nil, nil
	}
	defer closeWindow()
	// push sends what changed; with hold, a change of activity alone waits
	// for the batch window, which it opens when none is.
	// redrawn and active are the channels a change closes, taken before
	// each render, so a change during one wakes the next.
	var redrawn, active chan struct{}
	push := func(hold bool) (bool, error) {
		w.mu.Lock()
		redrawn, active = w.redrawn, w.active
		w.mu.Unlock()
		v := w.simpleView(view, pin, "")
		u, err := simple.UpdateOf(v)
		if err != nil {
			return false, err
		}
		if only != nil {
			maps.DeleteFunc(u.Parts, func(name, _ string) bool { return !slices.Contains(only, name) })
		}
		changed := map[string]string{}
		for name, html := range u.Parts {
			if last, ok := sent[name]; !ok || last != html {
				changed[name] = html
			}
		}
		head := u.Title + "\x00" + u.Icon + "\x00" + u.End + "\x00" + strconv.Itoa(u.Needs)
		key := v.LiveKey()
		activity := len(changed) > 0 && sent[""] == head && key == liveKey && !slices.ContainsFunc(slices.Collect(maps.Keys(changed)), func(name string) bool {
			return !slices.Contains(simple.ActivityParts, name)
		})
		if hold && activity && v.Gen != nil {
			if window == nil {
				timer = time.NewTimer(batch)
				window = timer.C
			}
			return false, nil
		}
		if len(changed) == 0 && sent[""] == head {
			return false, nil
		}
		closeWindow()
		maps.Copy(sent, changed)
		sent[""], liveKey = head, key
		u.Parts = changed
		b, err := json.Marshal(u)
		if err != nil {
			return false, err
		}
		if err := writeEvent(rw, b); err != nil {
			return false, err
		}
		return true, rc.Flush()
	}
	if _, err := push(false); err != nil {
		return
	}
	tick := time.NewTicker(retimeEvery)
	defer tick.Stop()
	for {
		if view != simple.ViewGen {
			active = nil
		}
		select {
		case <-redrawn:
		case <-active:
		case <-window:
			timer, window = nil, nil
			if _, err := push(false); err != nil {
				return
			}
			continue
		case <-finished:
			_, err := push(false)
			finished = nil
			w.pages.Done()
			if err != nil {
				return
			}
			continue
		case <-tick.C:
			wrote, err := push(true)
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
			push(false)
			return
		case <-r.Context().Done():
			return
		}
		select {
		case <-time.After(redrawEvery):
		case <-r.Context().Done():
			return
		}
		if _, err := push(true); err != nil {
			return
		}
	}
}
