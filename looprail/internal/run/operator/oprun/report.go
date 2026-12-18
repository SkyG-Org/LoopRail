package oprun

import (
	"cmp"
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
// gen.report_after_updates and gen.report_every_minutes say, after a live
// agent step wrote a thought or a message, at most once
// gen.agent_report_minutes, or at once when a live agent step's silence
// passes its quiet_ok or ends, whichever comes first, and at least
// reportGap from the start of the last; at most gen.max_reports a run, and
// one more as the run ends.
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
// turn's prompt carries, the newest, and agentBytes how much of each live
// agent step's thoughts and messages.
const (
	notesBytes = 8 << 10
	agentBytes = 8 << 10
)

// mostWhys is how many of the updates since the last report its prompt
// names, the latest; it counts the rest.
const mostWhys = 20

// reportPlan says when report turns are due: the first first into the run,
// each later one after updates since the last report turn started, every
// after it, or agent after it when an agent step said something since,
// whichever is first, a zero leaving that trigger off, and never less than
// gap after it; at most most a run.
type reportPlan struct {
	first, gap, every, agent time.Duration
	after, most              int
}

// next is when the next report turn may start, for a run that started at
// start, whose latest report turn started at last, zero for none, which
// took taken report turns, with updates updates since, and whose live
// agent steps last wrote a thought or a message at said: false when none
// is due, or the run took its most.
func (p reportPlan) next(start, last time.Time, taken, updates int, said time.Time) (time.Time, bool) {
	switch {
	case taken >= p.most:
		return time.Time{}, false
	case last.IsZero():
		return start.Add(p.first), true
	}
	var at time.Time
	due := false
	take := func(t time.Time) {
		if !due || t.Before(at) {
			at, due = t, true
		}
	}
	if p.after > 0 && updates >= p.after {
		take(last)
	}
	if p.agent > 0 && said.After(last) {
		take(last.Add(p.agent))
	}
	if p.every > 0 {
		take(last.Add(p.every))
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
	o.addWhy(why)
	o.scheduleReport()
}

// addWhy adds why to what the next report turn is due for. o.mu must be
// held.
func (o *Operator) addWhy(why string) {
	o.reportWhys = append(o.reportWhys, why)
	if len(o.reportWhys) > mostWhys {
		o.reportWhys = slices.Delete(o.reportWhys, 0, len(o.reportWhys)-mostWhys)
	}
}

// scheduleReport queues the report turn due now, or arms the report timer
// for when it is. At most one report turn waits: none is queued while one
// is queued or runs, and what happens meanwhile is carried by the one
// that waits, or the next. o.mu must be held.
func (o *Operator) scheduleReport() {
	if o.noReports || o.reportsOver || o.state != live || o.ctx == nil || o.reporting() {
		return
	}
	at, ok := o.reports.next(o.reportStart, o.reportLast, o.reportTurns, o.reportUpdates, o.said)
	soon := func(t time.Time, due bool) {
		if due && (!ok || t.Before(at)) {
			at, ok = t, true
		}
	}
	if !o.reportLast.IsZero() {
		if o.offDue {
			soon(o.reports.soon(o.reportLast, o.drawn(), o.redrawEvery, o.reportTurns))
		}
		if o.quietDue {
			soon(o.reports.soon(o.reportLast, time.Time{}, 0, o.reportTurns))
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

// drawn is when the page last redrew the picture, a clear included, zero
// while it drew none. o.mu must be held.
func (o *Operator) drawn() time.Time {
	if o.report == nil {
		return time.Time{}
	}
	return o.report.Drawn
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
// unless it is the run's end's, and gives it the updates it carries, the
// notes it starts after, and when the last report turn started, from
// which its prompt gives the agents' lines.
func (o *Operator) startReport(j *job) {
	o.mu.Lock()
	defer o.mu.Unlock()
	j.whys = append(j.whys, o.reportWhys...)
	j.updates += o.reportUpdates
	o.reportWhys, o.reportUpdates = nil, 0
	o.offDue, o.quietDue = false, false
	j.since = o.reportLast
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
	o.loadReport()
	o.mu.Lock()
	defer o.mu.Unlock()
	o.checkPicture()
	for key := range o.agents {
		o.armQuiet(key)
	}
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

// soon is when a report turn due at once may start: at least gap after
// the latest report turn started at last, and redraw after the picture
// was drawn at drawn; false once the run took its most.
func (p reportPlan) soon(last, drawn time.Time, redraw time.Duration, taken int) (time.Time, bool) {
	if taken >= p.most {
		return time.Time{}, false
	}
	at := last.Add(p.gap)
	if !drawn.IsZero() {
		at = later(at, drawn.Add(redraw))
	}
	return at, true
}

// loadReport reads the operator's last report on this run: none before
// the first. It reads this run's folder alone: nothing of a report is kept
// between runs.
func (o *Operator) loadReport() {
	reps, err := o.folder.Reports()
	if err != nil || len(reps) == 0 {
		return
	}
	r, err := optools.LastReport(reps[len(reps)-1])
	if err != nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.report = &r
}

// offPicture are the live steps that run no looprail the page draws
// nowhere under the last report, sorted, and how many steps are live;
// none while there is no report. As gen.NotDrawn counts them for the
// page, a step is off when it is neither in the picture nor the agent
// step the agent card shows (agentShown), nor asks a person or failed,
// which what asks a person draws. A step is live while it or one of its
// items is. o.mu must be held.
func (o *Operator) offPicture() (off []string, live int) {
	all := maps.Clone(o.leaves)
	for _, step := range o.liveItems {
		all[step] = true
	}
	if o.report == nil {
		return nil, len(all)
	}
	asks := map[string]bool{}
	for k, n := range o.asking {
		if n > 0 {
			asks[o.stepOf(k)] = true
		}
	}
	for k, st := range o.status {
		if st == engine.Failed {
			asks[o.stepOf(k)] = true
		}
	}
	agent := o.agentShown()
	for k := range all {
		if !asks[k] && !o.report.Draws(k, agent) {
			off = append(off, k)
		}
	}
	slices.Sort(off)
	return off, len(all)
}

// stepOf is the step the unit key is of, as the live steps count it: an
// item's step, else key itself. o.mu must be held.
func (o *Operator) stepOf(key string) string {
	if step, ok := o.liveItems[key]; ok {
		return step
	}
	return key
}

// agentShown is the live agent step the page's agent card shows, as
// gen.AgentOf picks it: the one the last report names, else the one that
// has run longest; by its step (stepOf), empty for none. o.mu must be
// held.
func (o *Operator) agentShown() string {
	keys := slices.Sorted(maps.Keys(o.agentFrom))
	pick := ""
	if ref := o.report.AgentRef(); ref != "" {
		for _, k := range keys {
			if optools.Within(k, ref) {
				pick = k
				break
			}
		}
	}
	if pick == "" {
		for _, k := range keys {
			if pick == "" || o.agentFrom[k].Before(o.agentFrom[pick]) {
				pick = k
			}
		}
	}
	if pick == "" {
		return ""
	}
	return o.stepOf(pick)
}

// checkPicture makes a report turn due at once when more than half of the
// live steps are off the last report's page, its picture and its agent
// step; a report with no picture asks for none. o.mu must be held.
func (o *Operator) checkPicture() {
	off, live := o.offPicture()
	if o.offDue || o.report == nil || o.report.Focus == nil || 2*len(off) <= live {
		return
	}
	o.offDue = true
	o.addWhy(fmt.Sprintf("%d of the %d live steps are neither in your picture nor your agent step.", len(off), live))
	o.scheduleReport()
}

// agentChanged follows the agent step of ev, key its stepKey: a step that
// runs is watched for its silence from its start, and one that stops is
// not. o.mu must be held.
func (o *Operator) agentChanged(key string, ev engine.Event) {
	if ev.Status != engine.Running {
		delete(o.agents, key)
		delete(o.agentFrom, key)
		delete(o.calls, key)
		delete(o.mayStall, key)
		delete(o.stalled, key)
		if t := o.quiet[key]; t != nil {
			t.Stop()
			delete(o.quiet, key)
		}
		return
	}
	if _, ok := o.agents[key]; ok {
		return
	}
	from := time.Now()
	if ev.Started != nil {
		from = *ev.Started
	}
	o.agents[key], o.agentFrom[key] = from, from
	o.mayStall[key] = true
	o.armQuiet(key)
}

// heard notes that the unit key wrote a record of kind with text: for a
// live agent step it ends its silence, which makes a report due when it
// had passed its quiet_ok, and a thought or a message counts toward the
// next report turn. A call starts a silence again, which goes on past any
// other record until every call has its result. o.mu must be held.
func (o *Operator) heard(key string, kind engine.LiveKind, text string) {
	if _, ok := o.agents[key]; !ok {
		return
	}
	now := time.Now()
	quiet := now.Sub(o.agents[key])
	o.agents[key] = now
	if kind == engine.LiveTool {
		if strings.HasPrefix(text, "call: ") {
			o.calls[key]++
		} else {
			o.calls[key] = max(o.calls[key]-1, 0)
		}
	}
	o.mayStall[key] = o.calls[key] > 0
	o.armQuiet(key)
	if o.stalled[key] {
		delete(o.stalled, key)
		o.quietDue = true
		o.addWhy(fmt.Sprintf("%s wrote again after %s of silence.", key, optools.Words(quiet)))
		o.scheduleReport()
	}
	if kind == engine.LiveThought || kind == engine.LiveMessage {
		first := !o.said.After(o.reportLast)
		o.said = now
		if first && o.reports.agent > 0 {
			o.scheduleReport()
		}
	}
}

// quietFor is how long the agent step key may stay quiet: the last
// report's quiet_ok when its agent is that step, else the setting. o.mu
// must be held.
func (o *Operator) quietFor(key string) time.Duration {
	if r := o.report; r != nil && r.Agent != nil && r.Agent.Ref != "" && optools.Within(key, r.Agent.Ref) {
		if d := r.Agent.QuietFor(); d > 0 {
			return d
		}
	}
	return o.quietOK
}

// armQuiet starts or resets the timer of the agent step key's silence: it
// ends its quiet_ok after the step last wrote a record, while a call of it
// has no result or the step wrote none. A step with no call open is not
// quiet, and its timer stops. o.mu must be held.
func (o *Operator) armQuiet(key string) {
	if o.noReports || o.quietOK <= 0 {
		return
	}
	if !o.mayStall[key] {
		if t := o.quiet[key]; t != nil {
			t.Stop()
		}
		return
	}
	wait := time.Until(o.agents[key].Add(o.quietFor(key)))
	if t := o.quiet[key]; t != nil {
		t.Reset(max(wait, 0))
		return
	}
	o.quiet[key] = time.AfterFunc(max(wait, 0), func() { o.quietPassed(key) })
}

// quietPassed is the end of the agent step key's quiet_ok: unless it wrote
// since, is past its call, asks a person or no longer runs, it stalls,
// which makes a report turn due.
func (o *Operator) quietPassed(key string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	last, ok := o.agents[key]
	ok = ok && o.mayStall[key] && o.state == live && o.status[key] == engine.Running && o.asking[key] == 0 && !o.stalled[key]
	if !ok || time.Since(last) < o.quietFor(key) {
		return
	}
	o.stalled[key] = true
	o.quietDue = true
	o.addWhy(fmt.Sprintf("%s has been inside one tool call, or with no record, for %s, past its quiet_ok of %s.", key, optools.Words(time.Since(last)), optools.Words(o.quietFor(key))))
	o.scheduleReport()
}

// pictureLine says, by rule, how many live steps the last report does not
// draw and under which part of the run; with none, it says the page draws
// every live step.
func (o *Operator) pictureLine() string {
	o.mu.Lock()
	off, live := o.offPicture()
	o.mu.Unlock()
	if len(off) == 0 {
		return "Your report draws every live step: in its picture or as its agent step.\n"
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
	return fmt.Sprintf("%d of the %d live steps are neither in your picture nor your agent step: %s. The page counts them in its chip row; draw them only when a person needs to see them.\n",
		len(off), live, strings.Join(where, ", "))
}

// redrawLine says whether the report may change the picture of the last,
// as report.post holds it: one redraw once every redrawEvery.
func (o *Operator) redrawLine(now time.Time) string {
	o.mu.Lock()
	drawn := o.drawn()
	none := o.report != nil && o.report.Focus == nil
	o.mu.Unlock()
	if wait := drawn.Add(o.redrawEvery).Sub(now); !drawn.IsZero() && o.redrawEvery > 0 && wait > 0 {
		kept := "Keep the picture of your last report"
		if none {
			kept = "Your last report cleared the picture: draw none"
		}
		return fmt.Sprintf("%s; you may change it in %d min. The rest of the report is free.\n", kept, int((wait+time.Minute-1)/time.Minute))
	}
	return "You may choose a new picture, or clear the last with a focus of the shape none; leaving focus out keeps the last.\n"
}

// agentLines are what each live agent step wrote since the last report
// turn started at since, as the turn's prompt gives them: its thoughts and
// messages, each with its seq, the newest agentBytes of them, and how long
// it has been quiet.
func (o *Operator) agentLines(since time.Time) string {
	o.mu.Lock()
	keys := slices.Sorted(maps.Keys(o.agents))
	lasts, open := maps.Clone(o.agents), maps.Clone(o.mayStall)
	o.mu.Unlock()
	if len(keys) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nWhat each live agent step wrote since your last report, its thoughts and messages with the seq a pin names, newest last:\n")
	now := time.Now()
	for _, k := range keys {
		if open[k] {
			fmt.Fprintf(&b, "\n%s, quiet for %s, inside a tool call or with no record yet:\n", k, optools.Words(now.Sub(lasts[k])))
		} else {
			fmt.Fprintf(&b, "\n%s, last wrote %s ago:\n", k, optools.Words(now.Sub(lasts[k])))
		}
		lines, left, err := optools.AgentLines(o.dir, k, since, agentBytes)
		switch {
		case err != nil:
			b.WriteString("(its log could not be read)\n")
		case len(lines) == 0:
			b.WriteString("(nothing new)\n")
		default:
			if left > 0 {
				fmt.Fprintf(&b, "(%d older lines left out)\n", left)
			}
			b.WriteString(strings.Join(lines, "\n") + "\n")
		}
	}
	return b.String()
}

// requestLines are the run's open requests with the ids of their options,
// which a note's lean names.
func requestLines(dir string) string {
	snap, err := optools.RunProgress(dir, time.Now())
	if err != nil || len(snap.Run.Requests) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nThe open requests, with the ids of their options:\n\n")
	for _, r := range snap.Run.Requests {
		var ids []string
		for _, op := range r.Options {
			ids = append(ids, op.ID)
		}
		ids = append(ids, r.Choices...)
		fmt.Fprintf(&b, "- request:%s, on %s: %s", r.ID, cmp.Or(r.Step, "the run"), text.Clip(text.OneLine(r.Ask), 200))
		if len(ids) > 0 {
			fmt.Fprintf(&b, " Options: %s.", strings.Join(ids, ", "))
		}
		b.WriteString("\n")
	}
	return b.String()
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
	b.WriteString("\nThe run's design, its steps by design key, for your first report:\n\n")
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
// notes added since the last report, at most notesBytes of the newest,
// what each live agent step wrote since, the open requests' options, the
// last report it may keep or replace, or the run's design before the
// first, what of the run the page does not draw, and whether it may
// change the picture.
func (o *Operator) reportPrompt(j *job) string {
	var b strings.Builder
	b.WriteString(headReport + "\n\n")
	switch {
	case j.final:
		b.WriteString("The run ended. Write its last report: the outcome as now, and because only for what a person should check or do next, if anything.\n")
	case len(j.whys) == 0:
		b.WriteString("This is a routine report: the run's first, or the one after a quiet spell or a live agent step's new lines. When your last report is still true and nothing new needs a person, post nothing and end the turn with the one word `unchanged`.\n")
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
	if !j.final {
		b.WriteString(o.agentLines(j.since))
		b.WriteString(requestLines(o.dir))
	}
	if reps, err := o.folder.Reports(); err == nil && len(reps) > 0 {
		last := reps[len(reps)-1]
		fmt.Fprintf(&b, "\nYour last report, as the page draws it now. What you leave out of matters, focus and the agent's ref, as and quiet_ok stays; the rest you write again or it goes.\n\n```json\n%s\n```\n\n", last)
		if !j.final {
			b.WriteString(o.pictureLine())
			b.WriteString(o.redrawLine(time.Now()))
		}
	} else {
		b.WriteString("\nYou have posted no report on this run yet: say what matters.\n")
		b.WriteString(designLines(o.dir))
	}
	fmt.Fprintf(&b, `
Write your report from these and run.outline, as the section "Progress
reports" of your brief says: do not read the run again beyond the outline
and, for a line to pin, log.read. Post it with report.post; it refuses a
report that breaks a rule and says what to fix, so fix it and post once
more. Post nothing when your last report is still true and nothing new
needs a person: end the turn with the one word unchanged. This turn has a
budget of its own, %d seconds and %d tokens: read the outline, post and
end the turn. Never answer, cancel or resume anything.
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

// reportResult is what a report turn gave: the now of the report it
// posted last, else its last message.
func reportResult(res turnResult) string {
	for _, e := range slices.Backward(res.entries) {
		if e.Kind == operator.EntryReport {
			return reportTitle(e.Report)
		}
	}
	return res.text
}

// reportTitle is the sentence of the report raw, as the page says it: its
// now with its tokens filled, of an older version its title; empty when
// it holds none.
func reportTitle(raw []byte) string {
	var r struct {
		Said, Now, Title string
	}
	json.Unmarshal(raw, &r)
	return cmp.Or(r.Said, r.Now, r.Title)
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
