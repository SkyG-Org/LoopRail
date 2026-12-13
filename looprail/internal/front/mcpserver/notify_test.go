package mcpserver

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// Each field of model.Change has its row of resources: a field the
// mapping does not handle fails here, as does a row that touches only the
// events, which every event touches.
func TestEachFieldOfAChangeHasItsResources(t *testing.T) {
	const run = RunURI + "r-1"
	tc := touch{requests: []string{"q1"}, turns: []string{"3", "t3"}, items: map[string][]string{"each": {"each[0]"}}, inputs: []string{"", "w[0]/"}}
	step := func(name string) []string {
		return []string{run + "/steps/" + name, run + "/logs/" + name, run + "/output/" + name}
	}
	steps := func(names ...string) []string {
		out := []string{run + "/steps", run, run + "/trail"}
		for _, n := range names {
			out = append(out, step(n)...)
		}
		return append(out, run+"/events")
	}
	rows := map[string]struct {
		set  func(*model.Change)
		want []string
	}{
		"Run":      {func(c *model.Change) { c.Run = true }, []string{run, RunsURI, run + "/inputs", run + "/inputs/w[0]/", run + "/events"}},
		"Session":  {func(c *model.Change) { c.Session = true }, []string{run, RunsURI, run + "/events"}},
		"Errors":   {func(c *model.Change) { c.Errors = true }, []string{run, RunsURI, run + "/events"}},
		"Design":   {func(c *model.Change) { c.Design = true }, []string{run + "/design", run, run + "/events"}},
		"Steps":    {func(c *model.Change) { c.Steps = []string{"each"} }, steps("each", "each[0]")},
		"Earlier":  {func(c *model.Change) { c.Earlier = []string{"w@1[0]/probe"} }, steps("w@1[0]/probe")},
		"Moved":    {func(c *model.Change) { c.Moved = []model.Move{{From: "w[0]/probe", To: "w@1[0]/probe"}} }, steps("w[0]/probe", "w@1[0]/probe")},
		"Requests": {func(c *model.Change) { c.Requests = true }, []string{run + "/requests", run, run + "/requests/q1", run + "/events"}},
		"Waits":    {func(c *model.Change) { c.Waits = true }, []string{run + "/steps", run, run + "/events"}},
		"Limits":   {func(c *model.Change) { c.Limits = true }, []string{run + "/limits", run + "/events"}},
		"Operator": {func(c *model.Change) { c.Operator = true }, []string{run + "/operator", run + "/operator/turns/3", run + "/operator/turns/t3", run + "/events"}},
		"States":   {func(c *model.Change) { c.States = []string{"", "w@3[0]"} }, []string{run + "/state", run + "/state/w@3[0]", run + "/events"}},
	}
	fields := reflect.TypeFor[model.Change]()
	for i := range fields.NumField() {
		name := fields.Field(i).Name
		row, ok := rows[name]
		if !ok {
			t.Errorf("model.Change has the field %s, which changeURIs has no row for", name)
			continue
		}
		var c model.Change
		row.set(&c)
		if got := changeURIs("r-1", c, tc); !slices.Equal(got, row.want) {
			t.Errorf("%s touches\n%q, want\n%q", name, got, row.want)
		}
	}
	if got := changeURIs("r-1", model.Change{}, touch{}); !slices.Equal(got, []string{run + "/events"}) {
		t.Errorf("an event that changed nothing touches %q", got)
	}
}

// An operator's status update touches the operator, never the steps.
func TestAnOperatorUpdateTouchesNoStep(t *testing.T) {
	m := model.New()
	m.Apply(&events.Run{State: events.RunRunning, Operator: true})
	m.Apply(&events.Step{Step: "a", Status: "running"})
	was := beforeOf(m)
	c := m.Apply(&events.Operator{Kind: "status", Headline: "all well"})
	for _, u := range changeURIs("r-1", c, touchOf(m, was, c)) {
		if strings.Contains(u, "/steps") {
			t.Errorf("an operator update touches %s", u)
		}
	}
}

// touchOf names the requests that opened or closed, the turns that changed
// by their folder's number and id, the items of a step that changed, and
// the prefixes of the runs whose inputs changed.
func TestTouchNamesWhatAFlagCovers(t *testing.T) {
	m := model.New()
	m.Apply(&events.Run{State: events.RunRunning, Operator: true})
	apply := func(ev any) touch {
		was := beforeOf(m)
		return touchOf(m, was, m.Apply(ev))
	}
	if tc := apply(&events.Question{ID: "q1", Step: "a", Ask: "?"}); !slices.Equal(tc.requests, []string{"q1"}) {
		t.Errorf("a question opened %q", tc.requests)
	}
	if tc := apply(&events.Closed{ID: "q1"}); !slices.Equal(tc.requests, []string{"q1"}) {
		t.Errorf("a question closed %q", tc.requests)
	}
	queued := time.Now()
	if tc := apply(&events.OperatorWork{Queue: []events.Turn{{ID: "t1", Kind: "note", Queued: queued}}}); !slices.Equal(tc.turns, []string{"t1"}) {
		t.Errorf("a turn queued %q", tc.turns)
	}
	if tc := apply(&events.OperatorWork{Running: []events.Turn{{ID: "t1", Kind: "note", Queued: queued, Started: &queued, Dir: "operator/turns/1"}}}); !slices.Equal(tc.turns, []string{"1", "t1"}) {
		t.Errorf("a turn started %q", tc.turns)
	}
	one := 1
	if tc := apply(&events.Step{Step: "each", Item: &one, Status: "running"}); !slices.Equal(tc.items["each"], []string{"each[1]"}) {
		t.Errorf("an item started %q", tc.items)
	}
	in := map[string]map[string]any{"": {"slug": "a"}, "w[0]/": {"task": "x"}}
	if tc := apply(&events.Run{State: events.RunRunning, Operator: true, Inputs: in}); !slices.Equal(tc.inputs, []string{"", "w[0]/"}) {
		t.Errorf("the inputs came %q", tc.inputs)
	}
	in = map[string]map[string]any{"": {"slug": "a"}, "w[0]/": {"task": "y"}}
	if tc := apply(&events.Run{State: events.RunRunning, Operator: true, Inputs: in}); !slices.Equal(tc.inputs, []string{"w[0]/"}) {
		t.Errorf("one run's inputs changed %q", tc.inputs)
	}
}

// fakeClock runs a coalescer's timers when a test says so.
type fakeClock struct {
	now    time.Time
	timers []fakeTimer
}

type fakeTimer struct {
	at time.Time
	f  func()
}

func (c *fakeClock) after(d time.Duration, f func()) {
	c.timers = append(c.timers, fakeTimer{at: c.now.Add(d), f: f})
}

// advance moves the clock by d, and runs each timer due by then at its
// time, earliest first.
func (c *fakeClock) advance(d time.Duration) {
	end := c.now.Add(d)
	for {
		i := slices.IndexFunc(c.timers, func(t fakeTimer) bool { return !t.at.After(end) })
		if i < 0 {
			c.now = end
			return
		}
		for j, t := range c.timers {
			if t.at.Before(c.timers[i].at) {
				i = j
			}
		}
		c.now = c.timers[i].at
		f := c.timers[i].f
		c.timers = slices.Delete(c.timers, i, i+1)
		f()
	}
}

// Ten changes of a resource within a second send one update, after the
// settle; a change right after it waits a second from it, and the last
// change always goes out. Each resource keeps its own pace.
func TestUpdatesOfAResourceComeAtMostOnceASecond(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	var sent []string
	c := newCoalescer(time.Second, 100*time.Millisecond, func(uri string) { sent = append(sent, fmt.Sprintf("%s@%s", uri, clock.now.Format("05.000"))) })
	c.now, c.after = func() time.Time { return clock.now }, clock.after
	for range 10 {
		c.touch("steps")
		clock.advance(9 * time.Millisecond)
	}
	clock.advance(100 * time.Millisecond)
	if want := []string{"steps@00.100"}; !slices.Equal(sent, want) {
		t.Fatalf("ten changes sent %q, want %q", sent, want)
	}
	c.touch("steps")
	c.touch("limits")
	clock.advance(200 * time.Millisecond)
	c.touch("steps")
	clock.advance(time.Second)
	if want := []string{"steps@00.100", "limits@00.290", "steps@01.100"}; !slices.Equal(sent, want) {
		t.Errorf("then sent %q, want %q", sent, want)
	}
}

// notes records the notifications a client gets.
type notes struct {
	mu      sync.Mutex
	updated []string
	listed  int
}

func (n *notes) count(uri string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := 0
	for _, u := range n.updated {
		if u == uri {
			c++
		}
	}
	return c
}

func (n *notes) total() (int, int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.updated), n.listed
}

// notesClient connects a client to s that records the notifications it
// gets, at the protocol version, the latest when empty.
func notesClient(t *testing.T, s *Server, version string) (*mcp.ClientSession, *notes) {
	t.Helper()
	n := &notes{}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(context.Background(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, &mcp.ClientOptions{
		ResourceUpdatedHandler: func(_ context.Context, req *mcp.ResourceUpdatedNotificationRequest) {
			n.mu.Lock()
			defer n.mu.Unlock()
			n.updated = append(n.updated, req.Params.URI)
		},
		ResourceListChangedHandler: func(context.Context, *mcp.ResourceListChangedRequest) {
			n.mu.Lock()
			defer n.mu.Unlock()
			n.listed++
		},
	}).Connect(context.Background(), ct, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cs.Close()
		ss.Wait()
	})
	return cs, n
}

// A client subscribed to a run's steps and requests is told when they
// change, from the run's events: once for a burst of step changes, after
// which it reads the last of them, and when a question opens and when it
// closes, whoever answered it, and when its process dies, which no event
// says. A client that subscribed to nothing gets
// no update, and both are told when a run joins the list, and not before.
func TestSubscribedClientsAreToldWhatChanged(t *testing.T) {
	for _, version := range []string{"2025-11-25", ""} {
		t.Run(cmp.Or(version, "latest"), func(t *testing.T) {
			dir, w, claim := liveFolder(t)
			runs := newFakeRuns(Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Gen: 1})
			s := New(Options{Version: "test", Dir: t.TempDir(), Home: t.TempDir(), Runs: runs, Log: &syncBuffer{}, DefaultWait: time.Millisecond, CLI: stubCLI})
			t.Cleanup(s.Close)
			cs, got := notesClient(t, s, version)
			_, idle := notesClient(t, s, version)
			ctx := context.Background()
			steps, requests := RunURI+"r-1/steps", RunURI+"r-1/requests"
			for _, u := range []string{steps, requests, requests + "/q1"} {
				if err := cs.Subscribe(ctx, &mcp.SubscribeParams{URI: u}); err != nil {
					t.Fatalf("subscribe %s: %v", u, err)
				}
				waitfor.WaitFor(t, "the subscription to "+u, func() bool { return s.h.subs.watched(u) })
			}
			lines := []string{`{"event":"run","state":"running"}`}
			for i := range 10 {
				lines = append(lines, fmt.Sprintf(`{"event":"step","step":"s%d","status":"passed"}`, i))
			}
			write(t, w, lines...)
			waitfor.WaitFor(t, "an update of the steps, after which they read as the last event left them", func() bool {
				if got.count(steps) == 0 {
					return false
				}
				out := readJSON(t, cs, steps)
				rows, _ := out["steps"].([]any)
				return len(rows) == 10
			})

			write(t, w, `{"event":"question","id":"q1","step":"s9","ask":"Ship it?"}`)
			waitfor.WaitFor(t, "an update of the requests once the question opened", func() bool {
				return got.count(requests+"/q1") >= 1 && strings.Contains(readText(t, cs, requests), "Ship it?")
			})
			opened := got.count(requests)
			write(t, w, `{"event":"closed","id":"q1"}`)
			waitfor.WaitFor(t, "an update of the requests once the question closed", func() bool {
				return got.count(requests) > opened && !strings.Contains(readText(t, cs, requests), "Ship it?")
			})

			// The run's process dying writes no event: the server's facts alone
			// say the run is interrupted.
			run := RunURI + "r-1"
			if err := cs.Subscribe(ctx, &mcp.SubscribeParams{URI: run}); err != nil {
				t.Fatalf("subscribe %s: %v", run, err)
			}
			waitfor.WaitFor(t, "the subscription to "+run, func() bool { return s.h.subs.watched(run) })
			w.Close()
			claim.Release()
			runs.set(Facts{ID: "r-1", Dir: dir, Events: dir, Gen: 1, Exit: ptr(1), Checkpoint: true})
			waitfor.WaitFor(t, "an update of the run once its process was gone", func() bool {
				if got.count(run) == 0 {
					return false
				}
				rows, _ := readJSON(t, cs, run)["runs"].([]any)
				row, _ := rows[0].(map[string]any)
				return row["state"] == "interrupted"
			})

			for _, n := range []*notes{got, idle} {
				if _, l := n.total(); l != 0 {
					t.Errorf("a client heard the list changed %d times before a run joined it", l)
				}
			}
			runs.set(Facts{ID: "r-2", Dir: t.TempDir()})
			waitfor.WaitFor(t, "both clients to hear the list changed", func() bool {
				_, a := got.total()
				_, b := idle.total()
				return a > 0 && b > 0
			})
			if n, _ := idle.total(); n != 0 {
				t.Errorf("a client that subscribed to nothing got %d updates", n)
			}
		})
	}
}
