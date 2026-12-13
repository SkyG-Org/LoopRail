package mcpserver

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// UpdateEvery is the most often the server sends a resource's
// notifications/resources/updated, and UpdateSettle how long the first
// change after a quiet spell waits for the changes right behind it. The
// last change is always sent: a change while an update waits rides on it,
// and one after it starts the next.
const (
	UpdateEvery  = time.Second
	UpdateSettle = 100 * time.Millisecond
)

// touch is what one event changed that its model.Change only flags: the
// requests that opened or closed, the names of the operator's turns that
// changed, by the number of their folder and by their id, and the items
// of each step the change names, as rollout[1].
type touch struct {
	requests []string
	turns    []string
	items    map[string][]string
}

// changeURIs are the resources of the run id that an event, whose change
// is c, touched. Every event touches the run's events; a step that changed
// touches its trail, logs and output, which grow outside the events, and
// the resources of its items.
func changeURIs(id string, c model.Change, t touch) []string {
	run := RunURI + url.PathEscape(id)
	part := func(p string) string { return run + "/" + p }
	arg := func(p, a string) string { return run + "/" + p + "/" + uriArg(a) }
	var out []string
	add := func(uris ...string) {
		for _, u := range uris {
			if !slices.Contains(out, u) {
				out = append(out, u)
			}
		}
	}
	if c.Run || c.Session || c.Errors {
		add(run, RunsURI)
	}
	if c.Design {
		add(part(partDesign), run)
	}
	steps := slices.Concat(c.Steps, c.Earlier)
	for _, mv := range c.Moved {
		steps = append(steps, mv.From, mv.To)
	}
	if len(steps) > 0 {
		add(part(partSteps), run, part(partTrail))
	}
	for _, s := range steps {
		for _, name := range append([]string{s}, t.items[s]...) {
			add(arg(partSteps, name), arg(partLogs, name), arg(partOutput, name))
		}
	}
	if c.Requests {
		add(part(partRequests), run)
		for _, r := range t.requests {
			add(arg(partRequests, r))
		}
	}
	if c.Waits {
		add(part(partSteps), run)
	}
	if c.Limits {
		add(part(partLimits))
	}
	if c.Operator {
		add(part(partOperator))
		for _, n := range t.turns {
			add(arg(partTurns, n))
		}
	}
	if len(c.States) > 0 {
		add(part(partState))
		for _, k := range c.States {
			if k != "" {
				add(arg(partState, k))
			}
		}
	}
	add(part(partEvents))
	return out
}

// uriArg is a step, a request, a turn or a state key as a run's resource
// URI names it: as RFC 6570 reserved expansion writes it, so the slashes,
// brackets and @ of a loop path stay as they are.
func uriArg(s string) string {
	const keep = "-._~:/?#[]@!$&'()*+,;="
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte(keep, c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteString(url.PathEscape(string(c)))
	}
	return b.String()
}

// before is what touchOf compares an event's model against: the open
// requests, and the operator's turns queued or running, and as many of its
// latest ended ones as one more than those, as they were before it.
type before struct {
	requests []string
	live     []events.Turn
	ended    []events.Turn
}

// beforeOf is m before an event.
func beforeOf(m *model.Run) before {
	var b before
	for _, r := range m.Requests {
		b.requests = append(b.requests, r.ID)
	}
	if op := m.Operator; op != nil {
		b.live = slices.Concat(op.Running, op.Queue)
		b.ended = latest(op.Turns, len(b.live)+1)
	}
	return b
}

// latest are the last n of turns.
func latest(turns []events.Turn, n int) []events.Turn {
	return turns[max(len(turns)-n, 0):]
}

// touchOf is what the event whose change is c changed in m, which was b
// before it.
func touchOf(m *model.Run, b before, c model.Change) touch {
	var t touch
	if c.Requests {
		var now []string
		for _, r := range m.Requests {
			now = append(now, r.ID)
		}
		for _, id := range b.requests {
			if !slices.Contains(now, id) {
				t.requests = append(t.requests, id)
			}
		}
		for _, id := range now {
			if !slices.Contains(b.requests, id) {
				t.requests = append(t.requests, id)
			}
		}
	}
	if c.Operator && m.Operator != nil {
		op := m.Operator
		// The turns that ended with the event, at most those that were live,
		// join the end of Turns; the ones before them in the same window were
		// in the window before.
		now := slices.Concat(op.Running, op.Queue, latest(op.Turns, len(b.live)+1))
		was := slices.Concat(b.live, b.ended)
		changed := func(x events.Turn, in []events.Turn) bool {
			return !slices.ContainsFunc(in, func(y events.Turn) bool { return reflect.DeepEqual(x, y) })
		}
		for _, x := range now {
			if changed(x, was) {
				t.turns = appendTurn(t.turns, x)
			}
		}
		for _, x := range b.live {
			if changed(x, now) {
				t.turns = appendTurn(t.turns, x)
			}
		}
	}
	for _, name := range c.Steps {
		s := m.Step(name)
		if s == nil || len(s.Items) == 0 {
			continue
		}
		if t.items == nil {
			t.items = map[string][]string{}
		}
		for _, it := range s.Items {
			t.items[name] = append(t.items[name], name+"["+strconv.Itoa(it.Index)+"]")
		}
	}
	return t
}

// replaced is what changed when the model was became now, as it does when
// a replay built afresh caught up: no event names it, so it is every part
// of the run, each step and state of either, and the requests and turns
// that differ.
func replaced(was, now *model.Run) (model.Change, touch) {
	c := model.Change{Run: true, Design: true, Requests: true, Waits: true, Limits: true, Operator: true, Errors: true}
	for _, m := range []*model.Run{was, now} {
		for _, s := range m.Steps {
			if !slices.Contains(c.Steps, s.Name) {
				c.Steps = append(c.Steps, s.Name)
			}
		}
		for _, s := range m.Earlier {
			if !slices.Contains(c.Earlier, s.Name) {
				c.Earlier = append(c.Earlier, s.Name)
			}
		}
		for _, s := range m.States {
			if !slices.Contains(c.States, s.Key) {
				c.States = append(c.States, s.Key)
			}
		}
	}
	return c, touchOf(now, beforeOf(was), c)
}

// appendTurn adds the names a turn's resource goes by: the number of its
// folder, and its id.
func appendTurn(names []string, x events.Turn) []string {
	for _, n := range []string{strings.TrimPrefix(x.Dir, partTurns+"/"), x.ID} {
		if n != "" && n != x.Dir && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names
}

// runChanged takes one event of the run id, whose change is c, and sends
// the resources/updated of each resource it touched that a session
// watches.
func (h *handlers) runChanged(id string, c model.Change, t touch) {
	h.touched(changeURIs(id, c, t))
}

// factsURIs are the resources of the run id that show the server's facts
// of it and its follow besides its events: its state, process, exit and
// output, which change with no event when its process ends or is
// interrupted.
func factsURIs(id string) []string {
	return []string{RunURI + url.PathEscape(id), RunsURI}
}

// factsChanged takes a change of the facts or the follow of the run id,
// which no event brought, and sends the resources/updated of the run and
// the runs to the sessions that watch them.
func (h *handlers) factsChanged(id string) {
	h.touched(factsURIs(id))
}

// touched sends the resources/updated of each of uris that a session
// watches.
func (h *handlers) touched(uris []string) {
	for _, uri := range uris {
		if h.subs.watched(uri) {
			h.updates.touch(uri)
		}
	}
}

func (h *handlers) sendUpdated(uri string) {
	h.s.ResourceUpdated(context.Background(), &mcp.ResourceUpdatedNotificationParams{URI: uri})
}

// listChanged sends notifications/resources/list_changed to each session
// that takes it, when a run joined or left the runs the server reports.
// resources/list is resourcesMiddleware's, so the SDK's own resources never
// change with the runs, and the server sends it itself.
func (h *handlers) listChanged() {
	h.connMu.Lock()
	conns := slices.Collect(maps.Keys(h.conns))
	h.connMu.Unlock()
	for _, c := range conns {
		c.listChanged()
	}
}

// connected notes c open, or closed when open is false.
func (h *handlers) connected(c *extConn, open bool) {
	h.connMu.Lock()
	defer h.connMu.Unlock()
	if !open {
		delete(h.conns, c)
		return
	}
	if h.conns == nil {
		h.conns = map[*extConn]bool{}
	}
	h.conns[c] = true
}

const resourceListChanged = "notifications/resources/list_changed"

// listChanged sends notifications/resources/list_changed on c as its
// protocol asks: once a session from before 2026-07-28 is initialized, and
// on each subscriptions/listen stream that opted in to it, with the
// stream's id in its _meta.
func (c *extConn) listChanged() {
	c.mu.Lock()
	initialized := c.initialized
	listens := slices.Collect(maps.Keys(c.listens))
	c.mu.Unlock()
	if initialized {
		c.notify(resourceListChanged, struct{}{})
	}
	for _, id := range listens {
		c.notify(resourceListChanged, map[string]any{"_meta": map[string]any{mcp.MetaKeySubscriptionID: id.Raw()}})
	}
}

// listen notes the subscriptions/listen call req when it opts in to
// notifications/resources/list_changed. The SDK still answers it.
func (c *extConn) listen(req *jsonrpc.Request) {
	var p struct {
		Notifications struct {
			ResourcesListChanged bool `json:"resourcesListChanged"`
		} `json:"notifications"`
	}
	if json.Unmarshal(req.Params, &p) != nil || !p.Notifications.ResourcesListChanged {
		return
	}
	c.mu.Lock()
	c.listens[req.ID] = true
	c.mu.Unlock()
}

// unlisten forgets the subscriptions/listen stream id, which ended or the
// client cancelled.
func (c *extConn) unlisten(id jsonrpc.ID) {
	c.mu.Lock()
	delete(c.listens, id)
	c.mu.Unlock()
}

// coalescer sends at most one update of each resource every every: the
// first change after a quiet spell goes out after settle, and a change
// while one waits rides on it. The update carries no content, so the one
// sent after the last change always gives its reader the latest.
type coalescer struct {
	every, settle time.Duration
	send          func(uri string)
	// now and after are the clock: time.Now and time.AfterFunc but in a
	// test.
	now   func() time.Time
	after func(d time.Duration, f func())

	mu      sync.Mutex
	last    map[string]time.Time
	pending map[string]bool
}

func newCoalescer(every, settle time.Duration, send func(string)) *coalescer {
	return &coalescer{every: every, settle: settle, send: send, last: map[string]time.Time{}, pending: map[string]bool{},
		now: time.Now, after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }}
}

// touch says uri changed.
func (c *coalescer) touch(uri string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending[uri] {
		return
	}
	c.pending[uri] = true
	now := c.now()
	at := now.Add(c.settle)
	if last, ok := c.last[uri]; ok && last.Add(c.every).After(at) {
		at = last.Add(c.every)
	}
	c.after(at.Sub(now), func() { c.flush(uri) })
}

func (c *coalescer) flush(uri string) {
	c.mu.Lock()
	delete(c.pending, uri)
	now := c.now()
	c.last[uri] = now
	// What was sent longer ago than every holds back nothing.
	for u, at := range c.last {
		if now.Sub(at) > c.every && !c.pending[u] {
			delete(c.last, u)
		}
	}
	c.mu.Unlock()
	c.send(uri)
}
