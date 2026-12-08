package oprun

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/optools"
)

// statusTick is the status timer's tick: it queues a status turn when one
// is due and something changed since the last update, and arms the timer
// for the next tick while the run goes.
func (o *Operator) statusTick() {
	defer o.rearmStatus()
	o.mu.Lock()
	due, changed := o.statusDue(), o.changes != o.posted
	o.mu.Unlock()
	if !due || (!changed && !o.estimateMoved(time.Now())) {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.statusDue() {
		o.push(o.statusJob(""), false)
	}
}

// statusJob is a status turn, queued because why, empty for a tick.
func (o *Operator) statusJob(why string) *job {
	return &job{kind: operator.TurnStatus, prompt: statusPrompt(why), limit: o.statusLimit, tokens: statusTokens}
}

// longStepEnded queues a status turn when ev is a step of the run, not an
// item nor a step of a looprail step's child run, that ended after running
// longStep or more, so the update's estimate is revised with what that step
// took. o.mu must be held.
func (o *Operator) longStepEnded(ev engine.Event) {
	if ev.Item != nil || ev.Started == nil || ev.Finished == nil || ev.Status == engine.Running || o.inChild(ev.Step) {
		return
	}
	took := ev.Finished.Sub(*ev.Started)
	if took < longStep || !o.statusDue() {
		return
	}
	o.push(o.statusJob(fmt.Sprintf("Step %s just ended, %s after it started.", ev.Step, took.Round(time.Second))), false)
}

// inChild says step is a step of a child run: flow's childOperator names it
// key/step, or key[N]/step, under the looprail step key, which runs while
// its child does. A step's own name may hold a slash, so a slash alone does
// not say it. o.mu must be held.
func (o *Operator) inChild(step string) bool {
	for i := range len(step) {
		if step[i] == '/' && o.status[step[:i]] == engine.Running {
			return true
		}
	}
	return false
}

// rearmStatus arms the status timer for the next tick, unless it was
// stopped.
func (o *Operator) rearmStatus() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.statusTimer != nil && o.state == live {
		o.statusTimer.Reset(o.statusEvery)
	}
}

// statusDue says a status turn may be queued: the run goes, it waits for
// more than a person, and no status turn is queued or running. o.mu must
// be held.
func (o *Operator) statusDue() bool {
	if o.state != live || o.statusTimer == nil || o.waitsOnlyForPerson() {
		return false
	}
	isStatus := func(j *job) bool { return j.kind == operator.TurnStatus }
	return !slices.ContainsFunc(o.lanes[laneNotes].queue, isStatus) && !slices.ContainsFunc(o.running, isStatus)
}

// waitsOnlyForPerson says a question waits for a person and every unit
// that runs waits for one, itself or a unit under it. o.mu must be held.
func (o *Operator) waitsOnlyForPerson() bool {
	if len(o.asking) == 0 {
		return false
	}
	for key, st := range o.status {
		if st == engine.Running && !o.askedUnder(key) {
			return false
		}
	}
	return true
}

// askedUnder says the unit key, or an item or a step of a looprail step under
// it, waits for a person. o.mu must be held. A for_each step runs while its
// items, key[N], do, and a looprail step while the child's steps, which
// flow's childOperator names key/step or key[N]/step, do.
func (o *Operator) askedUnder(key string) bool {
	for k := range o.asking {
		if k == key || strings.HasPrefix(k, key+"[") || strings.HasPrefix(k, key+"/") {
			return true
		}
	}
	return false
}

// postedBy notes that j, a status turn, posted an update: what changed
// before it started is in it.
func (o *Operator) postedBy(j *job) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.posted = j.seen
}

// estimateMoved says the run's estimate at now, as the run folder's reader
// gives it, moved by a tenth or more from the last update's, or there is
// no last update to compare with.
func (o *Operator) estimateMoved(now time.Time) bool {
	statuses, err := o.folder.Statuses()
	if err != nil || len(statuses) == 0 {
		return true
	}
	return moved(statuses[len(statuses)-1], o.estimate(now), now)
}

// estimate is the run's estimate at now, as the ends of the time left, nil
// when it is unknown or the run folder cannot be read.
func (o *Operator) estimate(now time.Time) *operator.Estimate {
	snap, err := optools.RunProgress(o.dir, now)
	if err != nil {
		return nil
	}
	e := snap.RunEstimate()
	if e.Kind == progress.Unknown {
		return nil
	}
	return &operator.Estimate{From: now.Add(e.Lo), To: now.Add(e.Hi)}
}

// pastMove is how far an estimate moves to count as moved when the last
// update gave no time left, and a tenth of it would be none.
const pastMove = time.Minute

// moved says cur moved from last's estimate by a tenth or more of the time
// left last gave, at either end, or by pastMove when last gave none. A
// change between unknown and known moved. The operator's own estimate is
// not looprail's to compare cur with: it moved once its latest end passed.
func moved(last operator.Status, cur *operator.Estimate, now time.Time) bool {
	old := last.ETA
	if old.Own() {
		return !now.Before(old.To)
	}
	if old == nil || cur == nil {
		return (old == nil) != (cur == nil)
	}
	at := last.Time
	if at.IsZero() {
		at = now
	}
	least := old.To.Sub(at) / 10
	if least <= 0 {
		least = pastMove
	}
	far := func(a, b time.Time) bool {
		return a.Sub(b).Abs() >= least
	}
	return far(cur.From, old.From) || far(cur.To, old.To)
}

// statusResult is what a status turn gave: the headline of the update it
// posted, else its last message.
func statusResult(res turnResult) string {
	for _, e := range slices.Backward(res.entries) {
		if e.Kind == operator.EntryStatus {
			return e.Status.Headline
		}
	}
	return res.text
}

// statusUpdate is s as the status update of an OperatorStatus event, its
// time posted, else now.
func statusUpdate(s operator.Status) *engine.StatusUpdate {
	u := &engine.StatusUpdate{Posted: s.Time, Headline: s.Headline, Detail: s.Detail, Worries: s.Worries, Confidence: s.Confidence}
	if u.Posted.IsZero() {
		u.Posted = time.Now().UTC()
	}
	if e := s.ETA; e != nil {
		u.ETA = &engine.ETA{From: e.From, To: e.To, Basis: e.Basis, Source: cmp.Or(e.Source, events.ETAComputed), Check: e.Check}
	}
	return u
}
