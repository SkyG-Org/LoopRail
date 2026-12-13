package model

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// Waiting is the status a step, or an item, shows while it is a wait step
// waiting on its condition: running, as its events have it, but neither
// at work nor asking (LRP-0041).
const Waiting = "waiting"

// Wait is a wait step, or its item, waiting on its condition (LRP-0041):
// a question event with waiting_on wait. Nobody answers it, and a front
// end shows it as waiting for: Description, never as a request.
type Wait struct {
	// ID is the event's id, which its closed event names.
	ID string
	// Step, Path and Item are those of the waiting step.
	Step string
	Path string
	Item *int
	// Description is the step's, Until the condition it waits on, as
	// file, and Since when it began to wait.
	Description string
	Until       string
	Since       *time.Time
	// Attempt, Attempts, Timeout, TimeoutAt, RetryAt, TakesSignal, Runs
	// and API are what the wait met so far, as the event says them.
	Attempt     int
	Attempts    int
	Timeout     string
	TimeoutAt   *time.Time
	RetryAt     *time.Time
	TakesSignal bool
	Runs        string
	API         *events.WaitAPI

	// at is the status the step, or item, had when it began to wait.
	at string
}

// wait opens the wait ev, or replaces the open one of its id, and replaces
// one of another id its step, or item, left open.
func (m *Run) wait(ev *events.Question, c *Change) {
	m.dropWaits(c, func(w *Wait) bool { return w.ID == ev.ID || w.Step == ev.Step && sameItem(w.Item, ev.Item) })
	m.Waits = append(m.Waits, &Wait{ID: ev.ID, Step: ev.Step, Path: PathOf(ev.Step), Item: ev.Item, Description: ev.Description,
		Until: ev.Until, Since: ev.Since, Attempt: ev.Attempt, Attempts: ev.Attempts, Timeout: ev.Timeout, TimeoutAt: ev.TimeoutAt,
		RetryAt: ev.RetryAt, TakesSignal: ev.TakesSignal, Runs: ev.Runs, API: ev.API, at: m.statusOf(ev.Step, ev.Item)})
	c.Waits = true
	if m.Step(ev.Step) != nil {
		c.step(ev.Step)
	}
}

// statusOf is the status of the step name, or its item, pending when the
// events named neither.
func (m *Run) statusOf(name string, item *int) string {
	s := m.Step(name)
	if s == nil {
		return Pending
	}
	if item == nil {
		return s.Status
	}
	if it := s.Item(*item); it != nil {
		return it.Status
	}
	return Pending
}

func (m *Run) dropWaits(c *Change, gone func(*Wait) bool) {
	n := len(m.Waits)
	var steps []string
	m.Waits = slices.DeleteFunc(m.Waits, func(w *Wait) bool {
		if gone(w) {
			steps = append(steps, w.Step)
			return true
		}
		return false
	})
	if len(m.Waits) == n {
		return
	}
	c.Waits = true
	for _, s := range steps {
		if m.Step(s) != nil {
			c.step(s)
		}
	}
}

// settleWaits closes the wait of ev's step, or item, once the step left
// the status it began to wait in.
func (m *Run) settleWaits(ev *events.Step, c *Change) {
	m.dropWaits(c, func(w *Wait) bool { return w.Step == ev.Step && sameItem(w.Item, ev.Item) && w.at != ev.Status })
}

// WaitOf is the open wait of the step name, or of its item when item is
// not nil, nil when it waits on nothing.
func (m *Run) WaitOf(name string, item *int) *Wait {
	for _, w := range m.Waits {
		if w.Step == name && sameItem(w.Item, item) {
			return w
		}
	}
	return nil
}

// Idle says the run waits only on wait steps: it is running, no request
// waits for a person, a step waits, and each step running is a wait step
// waiting, a for_each step whose running items all wait, or a looprail
// step. A front end shows it as waiting, not as running or asking.
func (m *Run) Idle() bool {
	if m.State != events.RunRunning || len(m.Waits) == 0 || len(m.Requests) > 0 {
		return false
	}
	return !slices.ContainsFunc(m.Steps, m.working)
}

// Holds says the step s runs but is not at work: it is a wait step
// waiting on its condition, or a for_each step whose running items all
// are. A looprail step holds no wait of its own.
func (m *Run) Holds(s *Step) bool {
	if s.Status != Running || m.looprail(s) {
		return false
	}
	if m.WaitOf(s.Name, nil) != nil {
		return true
	}
	held := false
	for _, it := range s.Items {
		if it.Status != Running {
			continue
		}
		if m.WaitOf(s.Name, &it.Index) == nil {
			return false
		}
		held = true
	}
	return held
}

// working says s is at work: it runs, is no looprail step, and holds no
// wait.
func (m *Run) working(s *Step) bool {
	return s.Status == Running && !m.looprail(s) && !m.Holds(s)
}

// Left is how much of the attempt's timeout is left at now, never under
// zero, and false when the attempt has no timeout or is in its
// retry_delay.
func (w *Wait) Left(now time.Time) (time.Duration, bool) {
	if w.TimeoutAt == nil || w.RetryAt != nil {
		return 0, false
	}
	return max(w.TimeoutAt.Sub(now), 0), true
}

// Waited is how long the attempt has waited at now, its retry_delay
// included, zero when the event said not since when.
func (w *Wait) Waited(now time.Time) time.Duration {
	if w.Since == nil {
		return 0
	}
	return max(now.Sub(*w.Since), 0)
}

// Facts is what a front end says of the wait at now, besides its
// description, its condition and how long it waited, each a short phrase,
// in this order: the attempt of how many; the retry_delay, or the time
// left of the timeout; and what its condition met. Every front end says
// the same, so a person reads a wait alike on each.
func (w *Wait) Facts(now time.Time) []string {
	var out []string
	if w.Attempts > 1 {
		out = append(out, fmt.Sprintf("attempt %d of %d", w.Attempt, w.Attempts))
	}
	if w.RetryAt != nil {
		out = append(out, "in its retry_delay, the next attempt in "+WaitTime(max(w.RetryAt.Sub(now), 0)))
	} else if left, ok := w.Left(now); ok {
		out = append(out, WaitTime(left)+" left of its timeout of "+w.Timeout)
	}
	switch {
	case w.API != nil:
		a := w.API
		out = append(out, plural(a.Requests, "request", "requests")+" sent")
		if a.Status != 0 {
			out = append(out, "last status "+strconv.Itoa(a.Status))
		} else {
			out = append(out, "no answer yet")
		}
		if a.Unanswered > 0 {
			out = append(out, fmt.Sprintf("%d of %d unanswered in a row", a.Unanswered, a.MaxUnanswered))
		}
		if a.NextAt != nil && w.RetryAt == nil {
			out = append(out, "next request in "+WaitTime(max(a.NextAt.Sub(now), 0)))
		}
	case w.Runs != "":
		out = append(out, "runs "+w.Runs)
	case w.TakesSignal:
		out = append(out, "takes a signal: release or fail")
	}
	return out
}

// WaitEnd says how a wait step, or its item, that settled with status,
// outcome and err ended: its condition held, it timed out, or its
// condition failed, with the first line of why. It is "" for one that
// has not settled, or settled otherwise, as limited. Every front end says
// it so: the Go ones through it, and the Expert page through waitEnd in
// ts/expert/core/live.ts, which says the same words.
func WaitEnd(status, outcome, err string) string {
	switch {
	case status == Passed:
		return "its condition held"
	case status != Failed:
		return ""
	case outcome == OutcomeTimedOut:
		return "it timed out"
	case outcome != "":
		return ""
	}
	if first, _, _ := strings.Cut(strings.TrimSpace(err), "\n"); first != "" {
		return "its condition failed: " + first
	}
	return "its condition failed"
}

// WaitSettings are a wait step's condition and settings, as the design
// writes them, a template as its text, each a name as the file gives it
// and its value, in this order, with none that has no value: until,
// timeout, retries, retry_delay, path, delete_file, command, one command
// a line, and api's url, method, poll, wait_status, fail_status and
// max_unanswered. A nil w has none. Every front end shows them so: the
// Go ones through it, and the Expert page through waitSettings in
// ts/expert/detail/live-detail.ts, which shows the same rows.
func WaitSettings(w *events.DesignWait) [][2]string {
	if w == nil {
		return nil
	}
	var out [][2]string
	add := func(name, value string) {
		if value != "" {
			out = append(out, [2]string{name, value})
		}
	}
	ints := func(ns []int) string {
		s := make([]string, len(ns))
		for i, n := range ns {
			s[i] = strconv.Itoa(n)
		}
		return strings.Join(s, ", ")
	}
	add("until", w.Until)
	add("timeout", w.Timeout)
	if w.Retries > 0 {
		add("retries", strconv.Itoa(w.Retries))
	}
	add("retry_delay", w.RetryDelay)
	add("path", w.Path)
	add("delete_file", strings.Join(w.DeleteFile, ", "))
	add("command", strings.Join(w.Command, "\n"))
	if a := w.API; a != nil {
		add("api.url", a.URL)
		add("api.method", a.Method)
		add("api.poll", a.Poll)
		add("api.wait_status", ints(a.WaitStatus))
		add("api.fail_status", ints(a.FailStatus))
		add("api.max_unanswered", strconv.Itoa(a.MaxUnanswered))
	}
	return out
}

// WaitTime says d as a person reads a wait's times: 45s, 12m, 1h05m.
func WaitTime(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// Signalled says the wait is one a person may release or fail: a wait
// on until.signal that takes a signal now. No other wait can be ended by
// hand (LRP-0044).
func (w *Wait) Signalled() bool {
	return w.Until == "signal" && w.TakesSignal
}

// KeptSignalsText says which steps of the stopped run keep a signal sent
// now, as m.Signals has them, and what each keeps, empty when none does.
func (m *Run) KeptSignalsText() string {
	if len(m.Signals) == 0 {
		return ""
	}
	parts := make([]string, len(m.Signals))
	for i, k := range m.Signals {
		p := k.Step
		if k.Item != nil {
			p += "[" + strconv.Itoa(*k.Item) + "]"
		}
		switch {
		case k.Kept == nil:
		case k.Kept.Fail && k.Kept.Message != "":
			p += " (a failure kept: " + k.Kept.Message + ")"
		case k.Kept.Fail:
			p += " (a failure kept)"
		default:
			p += " (a release kept)"
		}
		parts[i] = p
	}
	return "A signal sent now is kept for " + strings.Join(parts, ", ") + ", and applied once the run resumes."
}
