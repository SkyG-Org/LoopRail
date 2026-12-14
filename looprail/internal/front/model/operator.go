package model

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The states of the run's operator.
const (
	OperatorRunning   = "running"
	OperatorFailed    = "failed"
	OperatorReflected = "reflected"
)

// The kinds of operator event the model reads beyond keeping them.
const (
	operatorStarted = "started"
	operatorNote    = "note"
	operatorTitle   = "title"
	operatorReflect = "reflect"
	operatorFailed  = "failed"
	operatorStatus  = "status"
	operatorReport  = "report"
)

// Operator is the run's operator, as its events tell it.
type Operator struct {
	// State is running, failed or reflected, and Error why it failed.
	State string
	Error string
	// Note is its latest note on the run itself, cut as the event cut it;
	// a step's latest is on the step.
	Note string
	// Events are its latest operator events, notes included, oldest
	// first, each with its text cut.
	Events []events.Operator
	// Running are the turns it takes now, oldest first, and Queue the
	// turns that wait for it. A turn's lines are in its Dir.
	Running []events.Turn
	Queue   []events.Turn
	// Turns are the turns that ended or left the queue, oldest first, one
	// per turn folder.
	Turns []events.Turn
	// Status is its latest status update, nil before the first, and
	// Statuses the earlier ones, oldest first, at most KeptStatuses. Each
	// is the status event as it came. Posted counts every status update
	// that came, Status included and those Statuses keeps no more, so the
	// n-th update of the run is the n-th on every front that follows it.
	Status   *events.Operator
	Statuses []events.Operator
	Posted   int
	// Report is its latest progress report, nil before the first: a later
	// report replaces an earlier one.
	Report *events.Operator
}

// operator is the run's operator, made on first use.
func (m *Run) operator() *Operator {
	if m.Operator == nil {
		m.Operator = &Operator{State: OperatorRunning}
	}
	return m.Operator
}

func (m *Run) operatorEvent(ev *events.Operator, c *Change) {
	op := m.operator()
	op.Events = append(op.Events, *ev)
	if len(op.Events) > KeptOperatorEvents {
		op.Events = slices.Delete(op.Events, 0, len(op.Events)-KeptOperatorEvents)
	}
	c.Operator = true
	switch ev.Kind {
	case operatorStarted:
		op.State, op.Error = OperatorRunning, ""
	case operatorFailed:
		op.State, op.Error = OperatorFailed, ev.Text
	case operatorReflect:
		op.State = OperatorReflected
	case operatorStatus:
		if op.Status != nil {
			op.Statuses = append(op.Statuses, *op.Status)
			if len(op.Statuses) > KeptStatuses {
				op.Statuses = slices.Delete(op.Statuses, 0, len(op.Statuses)-KeptStatuses)
			}
		}
		latest := *ev
		op.Status = &latest
		op.Posted++
	case operatorReport:
		if len(ev.Report) > 0 {
			latest := *ev
			op.Report = &latest
		}
	case operatorTitle:
		if ev.Step != "" {
			m.itemTitle(ev, c)
			return
		}
		// A run that sends run events sends the title on one first, and
		// a person's title stands over the operator's.
		if m.Title != ev.Text && m.TitleBy != events.TitleByPerson {
			m.Title, m.TitleBy = ev.Text, events.TitleByOperator
			c.Run = true
		}
	case operatorNote:
		if ev.Step == "" {
			op.Note = ev.Text
			return
		}
		s := m.named(ev.Step)
		s.Note = ev.Text
		s.NoteAfter = Settled(s.Status)
		s.NotePlain = ev.Plain
		c.step(s.Name)
	}
}

func (m *Run) operatorWork(ev *events.OperatorWork, c *Change) {
	op := m.operator()
	op.Running, op.Queue = ev.Running, ev.Queue
	// An older runner, or a replay, names one running turn as current.
	if len(op.Running) == 0 && ev.Current != nil {
		op.Running = []events.Turn{*ev.Current}
	}
	c.Operator = true
}

// operatorTurn keeps a turn that ended in place of an earlier one of its
// folder, as a continued run sends again the turns its folder holds.
func (m *Run) operatorTurn(ev *events.OperatorTurn, c *Change) {
	op := m.operator()
	t := ev.Turn
	if t.Dir != "" {
		op.Turns = slices.DeleteFunc(op.Turns, func(x events.Turn) bool { return x.Dir == t.Dir })
	}
	op.Turns = append(op.Turns, t)
	if len(op.Turns) > KeptTurns {
		op.Turns = slices.Delete(op.Turns, 0, len(op.Turns)-KeptTurns)
	}
	c.Operator = true
}

// EstimateEnded is what every front says in place of an estimate once the
// run ended: a run that ended does no more work, whatever its latest status
// update estimated.
const EstimateEnded = "finished"

// LiveETA is the estimate of a status update at now: nil when it has none,
// once the run ended, as ended says, and once its latest end passed, since
// it then no longer says when the work ends, and a status turn that runs
// out or fails posts no newer one. Every front treats an estimate that ran
// out as it treats none: it says unknown, or shows its own estimate where
// it has one. A run ended once it records its exit code.
func LiveETA(eta *events.ETA, ended bool, now time.Time) *events.ETA {
	if eta == nil || ended || !now.Before(eta.To) {
		return nil
	}
	return eta
}

// ETAWords says the estimate of a status update in words, relative to now,
// so every front says it the same way: "about 12 to 20 min more", "about
// 2 to 3.5 h more", "up to 20 min more" once its earliest time passed,
// EstimateEnded once the run ended, as ended says, and "unknown" with no
// estimate or once its latest time passed, as LiveETA says.
func ETAWords(status events.Operator, ended bool, now time.Time) string {
	if ended {
		return EstimateEnded
	}
	eta := LiveETA(status.ETA, false, now)
	if eta == nil {
		return "unknown"
	}
	from, to := eta.From.Sub(now), eta.To.Sub(now)
	if from < time.Minute {
		return "up to " + duration(to) + " more"
	}
	lo, hi := duration(from), duration(to)
	if lo == hi {
		return "about " + hi + " more"
	}
	// One unit is said once: 12 to 20 min, not 12 min to 20 min.
	if l, unit, ok := strings.Cut(lo, " "); ok && strings.HasSuffix(hi, " "+unit) {
		lo = l
	}
	return "about " + lo + " to " + hi + " more"
}

// ETASource says who made a status update's estimate, so every front says
// it the same way: "operator's own", "computed" for looprail's, or nothing
// for an update that does not say.
func ETASource(eta *events.ETA) string {
	if eta == nil {
		return ""
	}
	switch eta.Source {
	case events.ETAOperator:
		return "operator's own"
	case events.ETAComputed:
		return "computed"
	}
	return ""
}

// duration says d in whole minutes up to two hours, rounded up, and in
// hours to the half hour beyond.
func duration(d time.Duration) string {
	if d < 2*time.Hour {
		return strconv.Itoa(int(math.Ceil(d.Minutes()))) + " min"
	}
	halves := math.Round(d.Hours() * 2)
	return strconv.FormatFloat(halves/2, 'f', -1, 64) + " h"
}

// itemTitle takes the title the operator gave the run of a looprail step's
// for_each item, which ev names by its step and item. It names the item of
// the step's loop that runs now, and makes neither the step nor the item:
// a title that comes before them, as a resumed run's do, is dropped, and
// the item's step events bring it, read from its run's folder.
func (m *Run) itemTitle(ev *events.Operator, c *Change) {
	if ev.Item == nil {
		return
	}
	s := m.Step(ev.Step)
	if s == nil {
		return
	}
	if it := s.Item(*ev.Item); it != nil && it.Title != ev.Text {
		it.Title = ev.Text
		m.retitled(s, *ev.Item, c)
	}
}

// itemTitle is the title of the run of the step's item i, "" for none or
// for no item.
func (s *Step) itemTitle(i *int) string {
	if i == nil {
		return ""
	}
	if it := s.Item(*i); it != nil {
		return it.Title
	}
	return ""
}

// retitled marks the step s changed, whose item i's run has a new title,
// with every step of that run, whose shown name it changes.
func (m *Run) retitled(s *Step, i int, c *Change) {
	c.step(s.Name)
	prefix := events.ItemRunName(s.Name, i) + "/"
	for _, o := range m.Steps {
		if strings.HasPrefix(o.Name, prefix) {
			c.step(o.Name)
		}
	}
}

// ShownName is how the fronts name the step name of the events, as
// run-waves[0]/single-ticket[2]/code: each for_each item's run of a
// looprail step in it by its title once it has one, as
// run-waves[wave 3]/single-ticket[#1563]/code, and by its index until then.
func (m *Run) ShownName(name string) string {
	return events.ShownName(name, func(run string) string {
		step, item, ok := events.ItemRun(run)
		if !ok {
			return ""
		}
		if s := m.Step(step); s != nil {
			return s.itemTitle(&item)
		}
		return ""
	})
}
