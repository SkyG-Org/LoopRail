package web

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/live"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web/simple"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// timedLine is a live line and when it was written.
type timedLine struct {
	at time.Time
	liveLine
	// output says the line came from an output.log, which keeps no time:
	// at is when it was read, until its step's end says better. recorded
	// says it came from an output record, which the output.log holds too.
	output, recorded bool
}

// liveStep is what the logs say of one step: every line it wrote, of each
// of its runs, in the order they were written, and its items' own. Each
// run of the step shows the lines written from its start to the next
// run's, so a line reaches the run it was written in, whenever it is
// heard.
type liveStep struct {
	lines  []timedLine
	byItem map[int][]timedLine
	// decided is the last decision a line was written for, with the run it
	// was made in.
	decided string
}

// kept bounds the lines a step holds: as many as each run it keeps shows.
const (
	keptLines     = recentEntries * (model.KeptAttempts + 1)
	keptItemLines = itemEntries * (model.KeptAttempts + 1)
)

// add keeps l, written at at, in the order of when each line was written,
// joining a chunk to the line it goes on, and keeps the last most.
func add(lines []timedLine, l timedLine, chunk bool, most int) []timedLine {
	i := len(lines)
	for i > 0 && lines[i-1].at.After(l.at) {
		i--
	}
	if chunk && i == len(lines) && i > 0 && lines[i-1].Kind == l.Kind && sameItem(lines[i-1].Item, l.Item) {
		lines[i-1].Text = live.Tail(lines[i-1].Text + l.Text)
		return lines
	}
	l.Text = live.Tail(l.Text)
	lines = slices.Insert(lines, i, l)
	if len(lines) > most {
		lines = slices.Delete(lines, 0, len(lines)-most)
	}
	return lines
}

// window is the time a run of a step shows the lines of: from its start to
// the next run's. A run not started yet shows none.
type window struct{ from, to *time.Time }

func (win window) holds(at time.Time) bool {
	return win.from != nil && !at.Before(*win.from) && (win.to == nil || at.Before(*win.to))
}

// within are the last most of lines win holds, nil when it holds none.
func within(lines []timedLine, win window, most int) []liveLine {
	var out []liveLine
	for _, l := range withinTimed(lines, win, most) {
		out = append(out, l.liveLine)
	}
	return out
}

// withinTimed are the last most of lines win holds, with their times.
func withinTimed(lines []timedLine, win window, most int) []timedLine {
	var out []timedLine
	for _, l := range lines {
		if win.holds(l.at) {
			out = append(out, l)
		}
	}
	if len(out) > most {
		out = out[len(out)-most:]
	}
	return out
}

// runLines are what one run of a step shows of its lines: its last lines,
// each item's, and when each item's latest try wrote its first line and
// ended.
type runLines struct {
	recent       []liveLine
	lines        map[int][]liveLine
	begun, ended map[int]time.Time
}

// runTimes are what a run of a step shows its lines by: its window, and
// each of its items' latest try.
type runTimes struct {
	win   window
	items []itemTry
}

// itemTry is an item's latest try: from when it shows its lines, whether
// it settled, and when it ended.
type itemTry struct {
	index    int
	from     *time.Time
	settled  bool
	finished *time.Time
}

// stepTimes are the times of the runs of a step: each attempt it keeps,
// then the run it is on.
type stepTimes struct {
	attempts []runTimes
	now      runTimes
}

// timesOf are the times of the runs of the model's step s. They share only
// times, which the model replaces and never changes in place.
func timesOf(s *model.Step) stepTimes {
	tries := func(win window, items []*model.Item) runTimes {
		rt := runTimes{win: win}
		for _, it := range items {
			// An item's try starts after the one before it ended, and is
			// timed from its own first line.
			from := win.from
			if n := len(it.Attempts); n > 0 && it.Attempts[n-1].Finished != nil && (from == nil || it.Attempts[n-1].Finished.After(*from)) {
				from = it.Attempts[n-1].Finished
			}
			rt.items = append(rt.items, itemTry{index: it.Index, from: from, settled: model.Settled(it.Status), finished: it.Finished})
		}
		return rt
	}
	// A step's first run that names no start, as an older looprail's
	// record may, shows every line the step wrote before its next run.
	first := &time.Time{}
	var out stepTimes
	for i, a := range s.Attempts {
		win := window{from: a.Started, to: s.Started}
		if i == 0 && win.from == nil {
			win.from = first
		}
		if i+1 < len(s.Attempts) {
			win.to = s.Attempts[i+1].Started
		}
		out.attempts = append(out.attempts, tries(win, a.Items))
	}
	now := window{from: s.Started}
	if now.from == nil && len(s.Attempts) == 0 {
		now.from = first
	}
	out.now = tries(now, s.Items)
	return out
}

// runOf is what the run of rt shows of the step's lines.
func (ls *liveStep) runOf(rt runTimes) *runLines {
	r := &runLines{}
	if ls == nil {
		return r
	}
	r.recent = within(ls.lines, rt.win, recentEntries)
	for i, lines := range ls.byItem {
		if got := within(lines, rt.win, itemEntries); got != nil {
			if r.lines == nil {
				r.lines = map[int][]liveLine{}
			}
			r.lines[i] = got
		}
	}
	for _, it := range rt.items {
		try := window{from: it.from, to: rt.win.to}
		var begun *time.Time
		for _, l := range ls.byItem[it.index] {
			if l.Kind != live.Decision && try.holds(l.at) {
				begun = &l.at
				break
			}
		}
		if begun == nil {
			continue
		}
		if r.begun == nil {
			r.begun, r.ended = map[int]time.Time{}, map[int]time.Time{}
		}
		r.begun[it.index] = *begun
		if it.settled {
			end := *begun
			if it.finished != nil && it.finished.After(end) {
				end = *it.finished
			}
			r.ended[it.index] = end
		}
	}
	return r
}

// fill gives the view v of a step the lines each of its runs shows.
func (ls *liveStep) fill(v *stepView, times stepTimes) {
	cur := ls.runOf(times.now)
	v.Recent, v.Lines, v.Begun = cur.recent, cur.lines, cur.begun
	setEnded(v.Items, cur)
	for i := range v.Attempts {
		if i >= len(times.attempts) {
			break
		}
		past := ls.runOf(times.attempts[i])
		a := &v.Attempts[i]
		a.Recent, a.Lines, a.Begun = past.recent, past.lines, past.begun
		setEnded(a.Items, past)
	}
}

// setEnded sets when each of items whose first line the run heard ended.
func setEnded(items []*itemView, r *runLines) {
	for _, it := range items {
		it.Ended = nil
		if t, ok := r.ended[it.Index]; ok {
			it.Ended = &t
		}
	}
}

// settleOutput gives each line of the step named step, or of its item,
// that came from its output.log, was read from the run's start on and
// after its end, the time just before its end, so it shows before the
// decision the end brings in every page, whenever each read it. w.mu must
// be held.
func (w *Web) settleOutput(ls *liveStep, step string, item *int, from *time.Time, end time.Time) {
	before := end.Add(-time.Nanosecond)
	late := func(l *timedLine) bool {
		return l.output && sameItem(l.Item, item) && (from == nil || !l.at.Before(*from)) && !l.at.Before(end)
	}
	restamp := func(lines []timedLine) {
		moved := false
		for i := range lines {
			if late(&lines[i]) {
				lines[i].at, moved = before, true
			}
		}
		if moved {
			slices.SortStableFunc(lines, func(a, b timedLine) int { return a.at.Compare(b.at) })
		}
	}
	restamp(ls.lines)
	if item != nil {
		restamp(ls.byItem[*item])
	}
	moved := false
	for i := range w.trail {
		t := &w.trail[i]
		l := timedLine{at: t.at, liveLine: t.liveLine, output: t.output}
		if t.Step == step && late(&l) {
			t.at, moved = before, true
		}
	}
	if moved {
		slices.SortStableFunc(w.trail, func(a, b trailLine) int { return a.at.Compare(b.at) })
	}
}

// dropRecorded drops the lines of the step, or of its item, that came from
// output records. w.mu must be held.
func (w *Web) dropRecorded(step string, item *int) {
	gone := func(l timedLine) bool { return l.recorded && sameItem(l.Item, item) }
	if ls := w.live[step]; ls != nil {
		ls.lines = slices.DeleteFunc(ls.lines, gone)
		// A step whose items wrote no line yet has no byItem.
		if item != nil && ls.byItem != nil {
			ls.byItem[*item] = slices.DeleteFunc(ls.byItem[*item], gone)
		}
	}
	w.trail = slices.DeleteFunc(w.trail, func(t trailLine) bool {
		return t.Step == step && t.recorded && sameItem(t.Item, item)
	})
}

// liveOf is what the logs said of the step name, made on first use. w.mu
// must be held.
func (w *Web) liveOf(name string) *liveStep {
	ls := w.live[name]
	if ls == nil {
		ls = &liveStep{}
		w.live[name] = ls
	}
	return ls
}

// line keeps a live line of the step named step, written at at, and sends
// it. w.mu must be held.
func (w *Web) line(ls *liveStep, step string, item *int, kind, text string, at time.Time) {
	w.keepLine(ls, step, timedLine{at: at, liveLine: liveLine{Item: item, Kind: kind, Text: text}})
}

// keepLine keeps the live line l of the step named step, and sends it.
// w.mu must be held.
func (w *Web) keepLine(ls *liveStep, step string, l timedLine) {
	item, kind, text := l.Item, l.Kind, l.Text
	chunk := kind == live.Thought || kind == live.Message
	ls.lines = add(ls.lines, l, chunk, keptLines)
	if item != nil {
		if ls.byItem == nil {
			ls.byItem = map[int][]timedLine{}
		}
		ls.byItem[*item] = add(ls.byItem[*item], l, chunk, keptItemLines)
	}
	w.keepTrail(step, l, chunk)
	close(w.active)
	w.active = make(chan struct{})
	w.broadcast(message{Type: "live", Name: step, Line: &liveLine{Item: item, Kind: kind, Text: text}})
}

// keepTrail adds a live line to the run's trail, in the order the lines
// were written, joining a chunk to the line it goes on. w.mu must be held.
func (w *Web) keepTrail(step string, l timedLine, chunk bool) {
	i := len(w.trail)
	for i > 0 && w.trail[i-1].at.After(l.at) {
		i--
	}
	if i == 0 && len(w.trail) >= trailLines {
		return
	}
	if chunk && i == len(w.trail) && i > 0 {
		last := &w.trail[i-1]
		if last.Step == step && last.Kind == l.Kind && sameItem(last.Item, l.Item) {
			last.Text = live.Tail(last.Text + l.Text)
			return
		}
	}
	l.Text = live.Tail(l.Text)
	w.trail = slices.Insert(w.trail, i, trailLine{Step: step, liveLine: l.liveLine, at: l.at, output: l.output, recorded: l.recorded})
	if len(w.trail) > trailLines {
		w.trail = slices.Delete(w.trail, 0, len(w.trail)-trailLines)
	}
}

func sameItem(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// hearRecord takes a record the run's logs hold: it keeps it among the last
// records, sends it to the pages, which follow a search by the records they
// hear, and gives the page the live line it stands for. A step's
// event, a question and an answer come as events, and a shell step's
// output from its output.log while the server follows one. w.mu must be
// held.
func (w *Web) hearRecord(rec logs.Record) {
	sent := withID(rec)
	rec.Step = w.recordStep(rec)
	sent.Step = rec.Step
	w.records.add(sent)
	w.broadcast(message{Type: "record", Record: &sent})
	w.hearAgent(rec)
	w.hearDecision(rec)
	if rec.Step == "" || rec.Kind == logs.KindOperator {
		return
	}
	kind, text, ok := live.Of(rec)
	if !ok {
		return
	}
	if rec.Kind == logs.KindOutput {
		if w.tail != nil && w.tail.follows(rec.Step, rec.Item) {
			return
		}
		ls := w.liveOf(rec.Step)
		// A record holds a piece of a command's output, and the page hears
		// it a line at a time.
		for line := range strings.Lines(text) {
			w.keepLine(ls, rec.Step, timedLine{at: rec.At, liveLine: liveLine{Item: rec.Item, Kind: kind, Text: strings.TrimRight(line, "\r\n")}, recorded: true})
		}
		return
	}
	w.line(w.liveOf(rec.Step), rec.Step, rec.Item, kind, text, rec.At)
}

// tailer reads, every poll, what the run folder holds that no event
// carries: the records its logs gained, the lines of each running
// turn of the operator, and what each shell step's output.log gained.
type tailer struct {
	w      *Web
	reader *content.Reader

	mu       sync.Mutex
	dir      string
	follower *logs.Follower
	// turns are what each line sent of a running turn of the operator
	// said, by the turn's folder and the line's number.
	turns map[string]map[int]string

	// outputs are the output.log read, by the step, or item, they are of,
	// and commands the shell commands each started, as its call records
	// say. Their own lock, as hearRecord asks it under w.mu.
	omu      sync.Mutex
	outputs  map[string]*output
	commands map[string][]command

	// early are the records held back, by the step, or item, they are of,
	// from a shell command's call heard before its output.log was known.
	early map[string][]logs.Record
}

// output is a shell step's output.log, as the server reads it: got is how
// much of it was read, held what of that the page has not heard, and sure
// how much of held was read before the records the poll hears. settled
// says its step, or item, settled before they were read, and whole that it
// was then read to its end. heads counts the commands of its loop whose
// "$ " line it held, anchor is when the last of them started, and last
// when the last line it handed on was written.
type output struct {
	rel     string
	step    string
	item    *int
	loop    int
	got     int64
	held    []byte
	sure    int
	settled bool
	whole   bool
	heads   int
	anchor  time.Time
	last    time.Time
}

// command is a shell command a step, or item, started: its text, which
// its output.log names on a "$ " line, the loop it ran in and when.
type command struct {
	loop int
	text string
	at   time.Time
}

func newTailer(w *Web, reader *content.Reader) *tailer {
	return &tailer{w: w, reader: reader, turns: map[string]map[int]string{}, outputs: map[string]*output{}, commands: map[string][]command{},
		early: map[string][]logs.Record{}}
}

func (t *tailer) run(stop <-chan struct{}, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		t.poll(false)
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
}

// poll hands the page what the logs and the operator's running turns
// gained since the last poll, and the open waits' times as they move.
// The reader moves to the run folder once the runner goes on there, and
// its logs are read from their start.
//
// An output.log keeps no times, so its lines are ordered by the commands
// it names: each comes after the command whose "$ " line is before it and
// before the next command, on every page, whenever each reads it. A
// command's call record is written before its "$ " line, so the
// output.logs are read after the records, and the output a command wrote
// is heard before the next command's call. final hears the records held
// back too, as the end does.
func (t *tailer) poll(final bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if dir := t.reader.Dir(); dir != t.dir || t.follower == nil {
		t.dir, t.follower = dir, logs.NewFollower(dir)
	}
	w := t.w
	// The output.logs are known before the records are heard, so the
	// output a record holds is not heard twice.
	w.mu.Lock()
	t.watchOutputs()
	w.mu.Unlock()
	recs, _ := t.follower.Read()
	t.readOutputs()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range t.due(recs, final) {
		t.called(r)
		w.hearRecord(r)
	}
	t.passOutputs()
	t.turnLines()
	if !w.over {
		w.retimeWaits(time.Now())
	}
}

// turnLines sends each line of each running turn of the operator that is
// new or changed since the last poll, and forgets the turns that no longer
// run. t.mu and w.mu must be held.
func (t *tailer) turnLines() {
	running := map[string]bool{}
	for _, cur := range t.w.work.Running {
		if cur.dir == "" {
			continue
		}
		running[cur.dir] = true
		if t.turns[cur.dir] == nil {
			t.turns[cur.dir] = map[int]string{}
		}
		t.turnLinesOf(cur, t.turns[cur.dir])
	}
	for dir := range t.turns {
		if !running[dir] {
			delete(t.turns, dir)
		}
	}
}

// turnLinesOf sends each line of the running turn cur that is new or
// changed since sent. t.mu and w.mu must be held.
func (t *tailer) turnLinesOf(cur *opTurnView, sent map[int]string) {
	w := t.w
	lines, err := t.reader.TurnLines(cur.dir)
	if err != nil {
		return
	}
	if len(lines) == 0 {
		// An older looprail wrote no lines.jsonl: its transcript holds the
		// turn's lines, a block once it ended.
		if text, err := t.reader.Transcript(cur.dir); err == nil {
			lines = transcriptLines(text)
		}
	}
	for _, l := range lines {
		text := live.Tail(l.Text)
		if had, ok := sent[l.N]; ok && had == l.Kind+"\x00"+text {
			continue
		}
		sent[l.N] = l.Kind + "\x00" + text
		ol := opLine{N: l.N, Kind: l.Kind, Text: text}
		if i := slices.IndexFunc(cur.Lines, func(x opLine) bool { return x.N == l.N }); i >= 0 {
			cur.Lines[i] = ol
		} else {
			cur.Lines = append(cur.Lines, ol)
			if len(cur.Lines) > opLines {
				cur.Lines = slices.Delete(cur.Lines, 0, len(cur.Lines)-opLines)
			}
		}
		w.broadcast(message{Type: "op_line", ID: cur.ID, OpLine: &ol})
	}
}

// transcriptKinds are the kinds of block a turn's transcript.md holds.
var transcriptKinds = []string{"thought", "message", "tool", "looprail"}

// transcriptLines are the blocks of a turn's transcript as its lines, N
// counting them from 0: each a "### <kind>" line, a blank line, the text
// and a blank line. A "### " line that names no kind stays in the text.
func transcriptLines(text string) []content.TurnLine {
	var out []content.TurnLine
	for line := range strings.Lines(text) {
		if kind, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "### "); ok && slices.Contains(transcriptKinds, kind) {
			out = append(out, content.TurnLine{N: len(out), Kind: kind})
			continue
		}
		if len(out) > 0 {
			out[len(out)-1].Text += line
		}
	}
	for i := range out {
		out[i].Text = strings.TrimSpace(out[i].Text)
	}
	return out
}

// outputKey names the step, or its item, an output.log is of.
func outputKey(step string, item *int) string {
	if item == nil {
		return step
	}
	return step + "[" + strconv.Itoa(*item) + "]"
}

// follows says the server reads an output.log of the step, or item.
func (t *tailer) follows(step string, item *int) bool {
	t.omu.Lock()
	defer t.omu.Unlock()
	_, ok := t.outputs[outputKey(step, item)]
	return ok
}

// watchOutputs notes the output.log each step and item names now, and
// whether it settled. w.mu must be held.
func (t *tailer) watchOutputs() {
	w := t.w
	t.omu.Lock()
	defer t.omu.Unlock()
	for _, name := range w.order {
		s := w.steps[name]
		if s == nil {
			continue
		}
		t.watch(name, nil, w.outputLogs[outputKey(name, nil)], s.Loops, settled(s.Status))
		for _, it := range s.Items {
			i := it.Index
			t.watch(name, &i, w.outputLogs[outputKey(name, &i)], s.Loops, settled(it.Status))
		}
	}
}

func settled(status string) bool {
	return status == "passed" || status == "failed" || status == "skipped"
}

// watch notes rel, the output.log of the step or item in its loop, to be
// read from its start, and whether the step settled. t.omu must be held.
func (t *tailer) watch(step string, item *int, rel string, loop int, done bool) {
	if rel == "" {
		return
	}
	key := outputKey(step, item)
	o := t.outputs[key]
	if o == nil || o.rel != rel {
		if o == nil {
			// The output records heard before the output.log was known hold
			// what it holds.
			t.w.dropRecorded(step, item)
		}
		o = &output{rel: rel, step: step, item: item, loop: loop}
		t.outputs[key] = o
		t.commands[key] = slices.DeleteFunc(t.commands[key], func(c command) bool { return c.loop < loop })
	}
	o.settled = done
}

// readOutputs reads what each output.log gained, and, once its step
// settled, what is left, so every page holds it in the same poll. A log
// that could not be read is not whole, so the next poll reads it again.
func (t *tailer) readOutputs() {
	t.omu.Lock()
	defer t.omu.Unlock()
	for _, o := range t.outputs {
		o.sure = len(o.held)
		if o.whole && o.settled {
			continue
		}
		b, err := t.reader.OutputFrom(o.rel, o.got)
		if err == nil {
			o.held = append(o.held, b...)
			o.got += int64(len(b))
		}
		if o.whole = o.settled && err == nil; o.whole {
			o.sure = len(o.held)
		}
	}
}

// due are the records to hear now, in order: those held back that may be
// heard now, then recs, less those of a step, or item, whose shell
// command's call waits for its output.log, so its output is heard before
// its next command's call. final holds none back. w.mu must be held.
func (t *tailer) due(recs []logs.Record, final bool) []logs.Record {
	t.omu.Lock()
	defer t.omu.Unlock()
	var out []logs.Record
	for _, key := range slices.Sorted(maps.Keys(t.early)) {
		held := t.early[key]
		n := 0
		for n < len(held) && (final || !t.waits(held[n])) {
			n++
		}
		out = append(out, held[:n]...)
		if n == len(held) {
			delete(t.early, key)
		} else {
			t.early[key] = held[n:]
		}
	}
	for _, r := range recs {
		key := outputKey(t.w.recordStep(r), r.Item)
		if held, ok := t.early[key]; ok || !final && t.waits(r) {
			t.early[key] = append(held, r)
			continue
		}
		out = append(out, r)
	}
	return out
}

// waits says rec is a shell command's call of a step, or item, whose
// output.log in its loop is not read yet: one named, or any while it runs.
// The runner's events name a step's output.log before its commands start,
// so the page hears them in the end. w.mu and t.omu must be held.
func (t *tailer) waits(rec logs.Record) bool {
	if rec.Kind != logs.KindCall || rec.Source != logs.SourceShell {
		return false
	}
	step := t.w.recordStep(rec)
	v := t.w.steps[step]
	if v == nil || v.Loops < rec.Loop {
		return true
	}
	if v.Loops > rec.Loop {
		return false
	}
	key := outputKey(step, rec.Item)
	if o := t.outputs[key]; o != nil && o.loop == rec.Loop {
		return false
	}
	if t.w.outputLogs[key] != "" {
		return true
	}
	status := v.Status
	if rec.Item != nil {
		i := slices.IndexFunc(v.Items, func(it *itemView) bool { return it.Index == *rec.Item })
		if i < 0 {
			return true
		}
		status = v.Items[i].Status
	}
	return !settled(status)
}

// called takes a record: a shell command's call is the next command of
// its step, or item, and the output written before it is heard first.
// w.mu must be held.
func (t *tailer) called(rec logs.Record) {
	if rec.Kind != logs.KindCall || rec.Source != logs.SourceShell {
		return
	}
	key := outputKey(t.w.recordStep(rec), rec.Item)
	t.omu.Lock()
	defer t.omu.Unlock()
	t.commands[key] = append(t.commands[key], command{loop: rec.Loop, text: rec.Text, at: rec.At})
	if o := t.outputs[key]; o != nil && o.loop == rec.Loop {
		t.pass(o, len(t.commandsOf(o))-1)
	}
}

// commandsOf are the commands heard of o's step, or item, in its loop.
// t.omu must be held.
func (t *tailer) commandsOf(o *output) []command {
	var out []command
	for _, c := range t.commands[outputKey(o.step, o.item)] {
		if c.loop == o.loop {
			out = append(out, c)
		}
	}
	return out
}

// passOutputs hands the page what each output.log gained. w.mu must be
// held.
func (t *tailer) passOutputs() {
	t.omu.Lock()
	defer t.omu.Unlock()
	for _, key := range slices.Sorted(maps.Keys(t.outputs)) {
		o := t.outputs[key]
		t.pass(o, len(t.commandsOf(o)))
	}
}

// pass hands the page the whole lines o holds, as log lines of its step,
// or item, up to the "$ " line of its upto-th command: each after the
// command whose "$ " line is before it, and before the next command heard.
// A "$ " line of no command heard waits for the next poll's records,
// unless it was read before this poll's. t.omu and w.mu must be held.
func (t *tailer) pass(o *output, upto int) {
	if len(o.held) == 0 {
		return
	}
	w := t.w
	ls := w.liveOf(o.step)
	cmds := t.commandsOf(o)
	for len(o.held) > 0 {
		var next *command
		if o.heads < len(cmds) {
			next = &cmds[o.heads]
			if !o.last.Before(next.at) {
				w.settleOutput(ls, o.step, o.item, nil, next.at)
				o.last = next.at.Add(-time.Nanosecond)
			}
			if i, end, ok := commandLine(o.held, next.text); ok {
				t.emit(o, ls, i, next)
				if o.heads >= upto {
					return
				}
				o.heads, o.anchor = o.heads+1, next.at
				var after *command
				if o.heads < len(cmds) {
					after = &cmds[o.heads]
				}
				t.emit(o, ls, end-i, after)
				continue
			}
			if !o.whole && partOfCommandLine(o.held, next.text) {
				return
			}
		}
		n := bytes.IndexByte(o.held, '\n') + 1
		if n == 0 {
			// Output that did not end its line ends once the next command
			// started, or the step settled.
			if next == nil && !o.whole {
				return
			}
			n = len(o.held)
		} else if next == nil && !o.whole && o.sure == 0 && bytes.HasPrefix(o.held, []byte("$ ")) {
			return
		}
		t.emit(o, ls, n, next)
	}
}

// commandLine is where the "$ " line of the command text starts and ends
// in held: at its start, or after output that did not end its line.
func commandLine(held []byte, text string) (start, end int, ok bool) {
	line := "$ " + text + "\n"
	first := bytes.IndexByte(held, '\n')
	if first < 0 {
		return 0, 0, false
	}
	i := bytes.Index(held[:min(len(held), first+len(line))], []byte(line))
	return i, i + len(line), i >= 0
}

// partOfCommandLine says held is the start of the "$ " line of the command
// text, whose rest is not written yet.
func partOfCommandLine(held []byte, text string) bool {
	line := "$ " + text + "\n"
	return len(held) < len(line) && strings.HasPrefix(line, string(held))
}

// emit hands the page the first n bytes o holds, a line at a time, timed
// after the command o's last "$ " line named and before next. t.omu and
// w.mu must be held.
func (t *tailer) emit(o *output, ls *liveStep, n int, next *command) {
	if n == 0 {
		return
	}
	w := t.w
	at := w.outputTime(o.step, o.item)
	if at.Before(o.anchor) {
		at = o.anchor
	}
	if next != nil && !at.Before(next.at) {
		at = next.at.Add(-time.Nanosecond)
	}
	for line := range strings.Lines(string(o.held[:n])) {
		w.keepLine(ls, o.step, timedLine{at: at, liveLine: liveLine{Item: o.item, Kind: live.Log, Text: strings.TrimRight(line, "\r\n")}, output: true})
	}
	o.held = append(o.held[:0], o.held[n:]...)
	o.sure = max(0, o.sure-n)
	if at.After(o.last) {
		o.last = at
	}
}

// outputTime is when to show output read now of the step, or item, as
// written: an output.log keeps no time, so now, but within the run it is
// of, before the decision its end brings. w.mu must be held.
func (w *Web) outputTime(step string, item *int) time.Time {
	at := time.Now().UTC()
	v := w.steps[step]
	if v == nil {
		return at
	}
	started, finished := v.Started, v.Finished
	if item != nil {
		started, finished = nil, nil
		if i := slices.IndexFunc(v.Items, func(it *itemView) bool { return it.Index == *item }); i >= 0 {
			started, finished = v.Items[i].Started, v.Items[i].Finished
		}
	}
	if finished != nil && !at.Before(*finished) {
		at = finished.Add(-time.Nanosecond)
	}
	if started != nil && at.Before(*started) {
		at = *started
	}
	return at
}

// ring is the last keptRecords records, in a fixed array that never grows.
type ring struct {
	recs [keptRecords]record
	next int
	n    int
}

func (r *ring) add(rec record) {
	r.recs[r.next] = rec
	r.next = (r.next + 1) % len(r.recs)
	r.n = min(r.n+1, len(r.recs))
}

// list is the records, oldest first, nil when there are none.
func (r *ring) list() []record {
	if r.n == 0 {
		return nil
	}
	out := make([]record, 0, r.n)
	start := (r.next - r.n + len(r.recs)) % len(r.recs)
	for i := range r.n {
		out = append(out, r.recs[(start+i)%len(r.recs)])
	}
	return out
}

// hearAgent keeps what the record rec of an agent step says, as the Gen
// view's agent card reads it. w.mu must be held.
func (w *Web) hearAgent(rec logs.Record) {
	sg, ok := gen.SignOf(rec.Seq, rec.At, rec.Source, rec.Kind, rec.Block, rec.Text, rec.Data)
	if !ok || rec.Step == "" {
		return
	}
	a := w.agents[rec.Step]
	if a == nil {
		a = &gen.Activity{}
		w.agents[rec.Step] = a
	}
	a.Add(rec.Loop, sg)
}

// mostDecisions is how many of the run's questions the server keeps for
// the Gen view's decisions, the latest.
const mostDecisions = 40

// hearDecision keeps a question the run asked, from its record rec, and
// its answer once it came. w.mu must be held.
func (w *Web) hearDecision(rec logs.Record) {
	switch rec.Kind {
	case logs.KindQuestion:
		var d logs.QuestionData
		if json.Unmarshal(rec.Data, &d) != nil || d.ID == "" || d.About != "" {
			return
		}
		if q := w.decisions[d.ID]; q != nil {
			q.Ask = cmp.Or(d.Prompt, rec.Text)
			return
		}
		w.decisions[d.ID] = &simple.Decision{ID: d.ID, Step: rec.Step, Ask: cmp.Or(d.Prompt, rec.Text), Asked: rec.At}
		w.asked = append(w.asked, d.ID)
		if len(w.asked) > mostDecisions {
			delete(w.decisions, w.asked[0])
			w.asked = w.asked[1:]
		}
	case logs.KindAnswer:
		var d logs.AnswerData
		if json.Unmarshal(rec.Data, &d) != nil {
			return
		}
		if q := w.decisions[d.ID]; q != nil {
			q.Answer, q.At = cmp.Or(d.Choice, rec.Text), rec.At
			if d.Declined {
				q.Answer = "declined"
			}
		}
	}
}

// genAgents and genDecisions are copies of what the server keeps for the
// Gen view, which the page reads outside w.mu. w.mu must be held.
func (w *Web) genAgents() map[string]*gen.Activity {
	out := make(map[string]*gen.Activity, len(w.agents))
	for k, a := range w.agents {
		c := *a
		c.Quotes = slices.Clone(a.Quotes)
		c.Open = slices.Clone(a.Open)
		c.Files = slices.Clone(a.Files)
		c.Edits = slices.Clone(a.Edits)
		c.Signs = slices.Clone(a.Signs)
		out[k] = &c
	}
	return out
}

func (w *Web) genDecisions() []simple.Decision {
	var out []simple.Decision
	for _, id := range w.asked {
		if q := w.decisions[id]; q != nil && !q.At.IsZero() {
			out = append(out, *q)
		}
	}
	return out
}
