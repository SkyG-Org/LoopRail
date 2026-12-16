package oprun

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/optools"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// The report turns of the web page's Gen view: the first is due reportFirst
// into the run; each later one after the updates or the time the settings
// gen.report_after_updates and gen.report_every_minutes say, whichever
// comes first, and at least reportGap from the start of the last; at most
// gen.max_reports a run, and one more as the run ends.
const (
	reportFirst = time.Minute
	reportGap   = time.Minute
)

// A report turn's cap, its own and above a status turn's, since it reads
// the run's outline: the time it may take and the tokens it may spend.
const (
	reportTurn   = 2 * time.Minute
	reportTokens = 100000
)

// notesBytes is how much of the notes added since the last report a report
// turn's prompt carries, the newest.
const notesBytes = 8 << 10

// mostWhys is how many of the updates since the last report its prompt
// names, the latest; it counts the rest.
const mostWhys = 20

// reportPlan says when report turns are due: the first first into the run,
// each later one after updates since the last report turn started, or
// every after it, whichever is first, a zero leaving that trigger off, and
// never less than gap after it; at most most a run.
type reportPlan struct {
	first, gap, every time.Duration
	after, most       int
}

// next is when the next report turn may start, for a run that started at
// start, whose latest report turn started at last, zero for none, which
// took taken report turns, with updates updates since: false when none is
// due, or the run took its most.
func (p reportPlan) next(start, last time.Time, taken, updates int) (time.Time, bool) {
	switch {
	case taken >= p.most:
		return time.Time{}, false
	case last.IsZero():
		return start.Add(p.first), true
	}
	var at time.Time
	due := false
	if p.after > 0 && updates >= p.after {
		at, due = last, true
	}
	if p.every > 0 && !due {
		at, due = last.Add(p.every), true
	}
	if !due {
		return time.Time{}, false
	}
	return later(at, last.Add(p.gap)), true
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// wantReport notes that why happened, an update that counts toward the
// next report turn, and schedules it. o.mu must be held.
func (o *Operator) wantReport(why string) {
	if o.noReports || o.reportsOver || o.state != live {
		return
	}
	o.reportUpdates++
	o.reportWhys = append(o.reportWhys, why)
	if len(o.reportWhys) > mostWhys {
		o.reportWhys = slices.Delete(o.reportWhys, 0, len(o.reportWhys)-mostWhys)
	}
	o.scheduleReport()
}

// scheduleReport queues the report turn due now, or arms the report timer
// for when it is. At most one report turn waits: none is queued while one
// is queued or runs, and what happens meanwhile is carried by the one
// that waits, or the next. o.mu must be held.
func (o *Operator) scheduleReport() {
	if o.noReports || o.reportsOver || o.state != live || o.ctx == nil || o.reporting() {
		return
	}
	at, ok := o.reports.next(o.reportStart, o.reportLast, o.reportTurns, o.reportUpdates)
	if o.offDue && !o.reportLast.IsZero() {
		if soon, due := o.reports.soon(o.reportLast, o.sceneDrawn, o.redrawEvery, o.reportTurns); due && (!ok || soon.Before(at)) {
			at, ok = soon, true
		}
	}
	if !ok {
		return
	}
	if wait := time.Until(at); wait > 0 {
		if o.reportTimer == nil {
			o.reportTimer = time.AfterFunc(wait, o.reportDue)
		} else {
			o.reportTimer.Reset(wait)
		}
		return
	}
	o.push(&job{kind: operator.TurnReport, limit: o.reportLimit, tokens: reportTokens}, false)
}

// reportDue is the report timer's end.
func (o *Operator) reportDue() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reportTimer = nil
	o.scheduleReport()
}

// reporting says a report turn is queued or runs. o.mu must be held.
func (o *Operator) reporting() bool {
	is := func(j *job) bool { return j.kind == operator.TurnReport }
	return slices.ContainsFunc(o.lanes[laneNotes].queue, is) || slices.ContainsFunc(o.running, is)
}

// startReport notes that a report turn starts now and counts it once,
// unless it is the run's end's, and gives it the updates it carries and
// the notes it starts after.
func (o *Operator) startReport(j *job) {
	o.mu.Lock()
	defer o.mu.Unlock()
	j.whys = append(j.whys, o.reportWhys...)
	j.updates += o.reportUpdates
	o.reportWhys, o.reportUpdates = nil, 0
	o.offDue = false
	o.reportLast = time.Now()
	if !j.final && !j.counted {
		o.reportTurns++
	}
	j.counted = true
	j.notesFrom = o.reportedNotes
	if o.reportTimer != nil {
		o.reportTimer.Stop()
		o.reportTimer = nil
	}
}

// reported notes that j, a report turn, posted a report: the notes it was
// given are behind the next one.
func (o *Operator) reported(j *job) {
	o.mu.Lock()
	o.reportedNotes = max(o.reportedNotes, j.notesTo)
	o.mu.Unlock()
	o.loadScene()
	o.mu.Lock()
	defer o.mu.Unlock()
	o.checkPicture()
}

// update says ev is an update that counts toward the next report turn: a
// step or an item, nested ones included, that passed, failed, was retried
// or was sent back.
func update(ev engine.Event) bool {
	return ev.Status == engine.Passed || unclean(ev)
}

// unclean says ev is something other than a clean pass: a step or an item
// that failed, was retried or sent back, or passed only after that.
func unclean(ev engine.Event) bool {
	switch ev.Status {
	case engine.Failed:
		return true
	case engine.Running, engine.Passed:
		return ev.Retry > 0 || ev.Loops > 1 || ev.Error != "" || ev.Outcome == engine.Rejected
	}
	return false
}

// updateWhy says what ev did, as a report turn's prompt names it.
func updateWhy(ev engine.Event) string {
	unit := stepKey(ev.Step, ev.Item)
	switch {
	case ev.Status == engine.Failed:
		return unit + " failed."
	case ev.Retry > 0 && ev.Status == engine.Running:
		return fmt.Sprintf("%s runs again, retry %d.", unit, ev.Retry)
	case ev.Loops > 1 && ev.Status == engine.Running:
		return fmt.Sprintf("%s runs again, round %d.", unit, ev.Loops)
	case !unclean(ev):
		return fmt.Sprintf("%s %s.", unit, ev.Status)
	}
	return fmt.Sprintf("%s %s after a retry or a send-back.", unit, ev.Status)
}

// soon is when a report turn due at once may start, as more than half of
// the run's live steps are off the picture: at least gap after the latest
// report turn started at last, and redraw after the scene was drawn at
// drawn; false once the run took its most.
func (p reportPlan) soon(last, drawn time.Time, redraw time.Duration, taken int) (time.Time, bool) {
	if taken >= p.most {
		return time.Time{}, false
	}
	return later(last.Add(p.gap), drawn.Add(redraw)), true
}

// loadScene reads the scene of the operator's last report on this run, and
// when it was first drawn: none before the first. It reads this run's
// folder alone: nothing of a scene is kept between runs.
func (o *Operator) loadScene() {
	reps, err := o.folder.Reports()
	if err != nil || len(reps) == 0 {
		return
	}
	scene, drawn, err := optools.LastScene(reps[len(reps)-1])
	if err != nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.scene, o.sceneDrawn = scene, drawn
}

// offPicture are the live steps that run no looprail the scene does not
// draw, sorted, and how many steps are live; none while there is no scene.
// A step is live while it or one of its items is, as the Gen page counts
// it. o.mu must be held.
func (o *Operator) offPicture() (off []string, live int) {
	all := maps.Clone(o.leaves)
	for _, step := range o.liveItems {
		all[step] = true
	}
	if o.scene == nil {
		return nil, len(all)
	}
	for k := range all {
		if !o.scene.Shows(k) {
			off = append(off, k)
		}
	}
	slices.Sort(off)
	return off, len(all)
}

// checkPicture makes a report turn due at once when more than half of the
// live steps are off the scene's picture. o.mu must be held.
func (o *Operator) checkPicture() {
	off, live := o.offPicture()
	if o.offDue || o.scene == nil || 2*len(off) <= live {
		return
	}
	o.offDue = true
	o.reportWhys = append(o.reportWhys, fmt.Sprintf("%d of the %d live steps are off your picture.", len(off), live))
	if len(o.reportWhys) > mostWhys {
		o.reportWhys = slices.Delete(o.reportWhys, 0, len(o.reportWhys)-mostWhys)
	}
	o.scheduleReport()
}

// pictureLine says, by rule, how many live steps are off the picture
// of the last scene and under which part of the run, and asks for a redraw
// from scratch around them; with none off it, it says the picture still
// shows where the run is.
func (o *Operator) pictureLine() string {
	o.mu.Lock()
	off, live := o.offPicture()
	scene := o.scene
	o.mu.Unlock()
	switch {
	case scene == nil:
		return "Your last report drew no scene, so the page draws one by rule: draw one of the part of the run that works now.\n"
	case len(off) == 0:
		return "Your picture still shows where the run is: every live step is on it.\n"
	}
	parts := map[string]int{}
	var order []string
	for _, k := range off {
		part := optools.PartOf(k)
		if part == "" {
			part = "the top of the run"
		}
		if parts[part] == 0 {
			order = append(order, part)
		}
		parts[part]++
	}
	var where []string
	for _, p := range order {
		where = append(where, fmt.Sprintf("%d under %s", parts[p], p))
	}
	return fmt.Sprintf("%d of the %d live steps are off your picture: %s. Redraw from scratch around them: frame the part of the run they are in, its pieces and the places they move through.\n",
		len(off), live, strings.Join(where, ", "))
}

// redrawLine says whether j's report may change the scene of the last, as
// report.post holds it: one redraw once every redrawEvery.
func (o *Operator) redrawLine(now time.Time) string {
	o.mu.Lock()
	scene, drawn := o.scene, o.sceneDrawn
	o.mu.Unlock()
	if wait := drawn.Add(o.redrawEvery).Sub(now); scene != nil && o.redrawEvery > 0 && wait > 0 {
		return fmt.Sprintf("Keep the scene of your last report; you may redraw it in %d min. A new title, why and stickers on the same scene are free.\n", int((wait+time.Minute-1)/time.Minute))
	}
	return "You may draw a new scene from scratch.\n"
}

// designLines are the steps of the run's design, as the first report
// turn's prompt gives them: each by its design key, with its kind, its
// for_each and where its gate sends the run back.
func designLines(dir string) string {
	snap, err := optools.RunProgress(dir, time.Now())
	if err != nil || snap.Run.Design == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nThe run's design, its steps by design key, for your first scene:\n\n")
	for i, st := range snap.Run.Design.Steps {
		if i >= mostDesignLines {
			fmt.Fprintf(&b, "- (%d more steps; run.outline has them)\n", len(snap.Run.Design.Steps)-i)
			break
		}
		line := "- " + st.Step + " (" + st.Kind
		if st.ForEach != "" {
			line += ", for_each"
		}
		if st.OnFail != "" {
			line += ", sends back to " + st.OnFail
		}
		b.WriteString(line + ")\n")
	}
	return b.String()
}

// mostDesignLines is how many steps of the design the first report turn's
// prompt lists.
const mostDesignLines = 60

// reportPrompt is the prompt of j, a report turn: what it is due for, the
// notes added since the last report, at most notesBytes of the newest, the
// last report it may keep or replace, or the run's design before the first,
// what of the run is off the last scene's picture, and whether it may
// redraw.
func (o *Operator) reportPrompt(j *job) string {
	var b strings.Builder
	b.WriteString(headReport + "\n\n")
	switch {
	case j.final:
		b.WriteString("The run ended. Write its last report: the outcome as the title, and one sentence on what a person should check or do next, if anything.\n")
	case len(j.whys) == 0:
		b.WriteString("This is a routine report: the run's first, or the one after a quiet spell. When your last report is still true and nothing new needs a person, post nothing and end the turn with the one word `unchanged`.\n")
	default:
		b.WriteString("A report is due for what happened since your last one:\n\n")
		if left := j.updates - len(j.whys); left > 0 {
			fmt.Fprintf(&b, "- (%d earlier updates left out)\n", left)
		}
		for _, w := range j.whys {
			b.WriteString("- " + w + "\n")
		}
	}
	notes, _ := o.folder.Notes()
	j.notesTo = len(notes)
	from := min(j.notesFrom, len(notes))
	b.WriteString(notesSince(notes[from:]))
	if reps, err := o.folder.Reports(); err == nil && len(reps) > 0 {
		last := reps[len(reps)-1]
		fmt.Fprintf(&b, "\nYour last report, for reference only: nothing of it carries over unless you write it again. Keep it, change it, or draw a new scene from scratch.\n\n```json\n%s\n```\n\n", last)
		if !j.final {
			b.WriteString(o.pictureLine())
			b.WriteString(o.redrawLine(time.Now()))
		}
	} else {
		b.WriteString("\nYou have posted no report on this run yet.\n")
		b.WriteString(designLines(o.dir))
	}
	fmt.Fprintf(&b, `
Write your report from these and run.outline, as the section "Progress
reports" of your brief says: do not read the run again beyond the outline.
Post it with report.post; it refuses a report over a limit or a scene that
breaks a rule and says what to fix, so fix it and post once more. Post
nothing when your last report is still true and nothing new needs a
person: end the turn with the one word unchanged. This turn has a budget
of its own, %d seconds and %d tokens: read the outline, post and end the
turn. Never answer, cancel or resume anything.
`, int(o.reportLimit.Seconds()), reportTokens)
	return b.String()
}

// notesSince are the notes added since the last report as a report turn's
// prompt lists them, newest last: at most notesBytes of the newest, with
// the count of the older ones left out. They are the turn's evidence.
func notesSince(notes []operator.Note) string {
	if len(notes) == 0 {
		return "\nNo note was added since your last report.\n"
	}
	var lines []string
	size, left := 0, 0
	for i, n := range slices.Backward(notes) {
		on := "the run"
		if n.Step != "" {
			on = n.Step
		}
		line := "- " + on + ": " + text.OneLine(n.Text)
		if len(n.Issues) > 0 {
			line += " Issues: " + strings.Join(n.Issues, "; ")
		}
		if size+len(line)+1 > notesBytes {
			left = i + 1
			break
		}
		size += len(line) + 1
		lines = append(lines, line)
	}
	slices.Reverse(lines)
	var b strings.Builder
	b.WriteString("\nThe notes added since your last report, newest last: your evidence, not text to summarise.\n\n")
	if left > 0 {
		fmt.Fprintf(&b, "(%d older notes left out)\n", left)
	}
	b.WriteString(strings.Join(lines, "\n") + "\n")
	return b.String()
}

// reportResult is what a report turn gave: the title of the report it
// posted last, else its last message.
func reportResult(res turnResult) string {
	for _, e := range slices.Backward(res.entries) {
		if e.Kind == operator.EntryReport {
			return reportTitle(e.Report)
		}
	}
	return res.text
}

// reportTitle is the title of the report raw, empty when it holds none.
func reportTitle(raw []byte) string {
	var r struct {
		Title string `json:"title"`
	}
	json.Unmarshal(raw, &r)
	return r.Title
}

// awaitReport waits for last, the report turn of the run's end, for at most
// one report turn from the end of the final note's wait, or until the
// operator stops.
func (o *Operator) awaitReport(last *job) {
	wait := time.NewTimer(o.reportLimit)
	defer wait.Stop()
	select {
	case <-last.done:
	case <-wait.C:
	case <-o.ctx.Done():
	}
}
