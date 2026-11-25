package web

import (
	"bytes"
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// The kinds of a live line, as the page draws them.
const (
	liveThought = "thought"
	liveMessage = "message"
	liveLog     = "log"
	liveCommand = "command"
	liveTool    = "tool"
	liveFile    = "file"
	// liveDecision is a line for what the run decided about a step: a
	// gate's verdict, a skip, a failure or a loop going round again.
	liveDecision = "decision"
)

// liveOf is the live line a log record stands for, as the page shows a
// unit's thinking, messages, commands, tool calls and output.
func liveOf(r logs.Record) (kind, text string, ok bool) {
	switch r.Kind {
	case logs.KindThought:
		return liveThought, r.Text, true
	case logs.KindMessage:
		return liveMessage, r.Text, true
	case logs.KindCall:
		if r.Source == logs.SourceAgent {
			return liveTool, "call: " + r.Text, true
		}
		return liveCommand, r.Text, true
	case logs.KindResult:
		if r.Source == logs.SourceAgent {
			return liveTool, r.Text, true
		}
	case logs.KindOutput, logs.KindStderr:
		return liveLog, r.Text, true
	case logs.KindFile:
		return liveFile, r.Text, true
	}
	return "", "", false
}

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
		lines[i-1].Text = tail(lines[i-1].Text + l.Text)
		return lines
	}
	l.Text = tail(l.Text)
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
	for _, l := range lines {
		if win.holds(l.at) {
			out = append(out, l.liveLine)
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
			if l.Kind != liveDecision && try.holds(l.at) {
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
	chunk := kind == liveThought || kind == liveMessage
	ls.lines = add(ls.lines, l, chunk, keptLines)
	if item != nil {
		if ls.byItem == nil {
			ls.byItem = map[int][]timedLine{}
		}
		ls.byItem[*item] = add(ls.byItem[*item], l, chunk, keptItemLines)
	}
	w.keepTrail(step, l, chunk)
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
			last.Text = tail(last.Text + l.Text)
			return
		}
	}
	l.Text = tail(l.Text)
	w.trail = slices.Insert(w.trail, i, trailLine{Step: step, liveLine: l.liveLine, at: l.at, output: l.output, recorded: l.recorded})
	if len(w.trail) > trailLines {
		w.trail = slices.Delete(w.trail, 0, len(w.trail)-trailLines)
	}
}

func sameItem(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func tail(s string) string {
	if len(s) <= recentText {
		return s
	}
	return s[len(s)-recentText:]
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
	if rec.Step == "" || rec.Kind == logs.KindOperator {
		return
	}
	kind, text, ok := liveOf(rec)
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

	// outputs are the output.log followed, by the step, or item, they are
	// of. Its own lock, as hearRecord asks it under w.mu.
	omu     sync.Mutex
	outputs map[string]*output
}

// output is a shell step's output.log, as the server reads it: got is how
// much of it was read, held what of that the page has not heard, and done
// says it was read to its end once its step settled.
type output struct {
	rel    string
	step   string
	item   *int
	cancel context.CancelFunc
	got    int64
	held   []byte
	done   bool
}

func (o *output) stop() {
	if o.cancel != nil {
		o.cancel()
	}
}

func newTailer(w *Web, reader *content.Reader) *tailer {
	return &tailer{w: w, reader: reader, turns: map[string]map[int]string{}, outputs: map[string]*output{}}
}

func (t *tailer) run(stop <-chan struct{}, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	defer t.stopOutputs()
	for {
		t.poll()
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
}

// poll hands the page what the logs and the operator's running turns
// gained since the last poll. The reader moves to the run folder once the
// runner goes on there, and its logs are read from their start.
func (t *tailer) poll() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if dir := t.reader.Dir(); dir != t.dir || t.follower == nil {
		t.dir, t.follower = dir, logs.NewFollower(dir)
	}
	recs, _ := t.follower.Read()
	w := t.w
	w.mu.Lock()
	defer w.mu.Unlock()
	// The output.log of a step is read before its records are heard, so
	// the output a record holds is not heard twice, and what it gained is
	// heard after them, so a command's line comes before its output.
	t.watchOutputs()
	for _, r := range recs {
		w.hearRecord(r)
	}
	t.passOutputs()
	t.turnLines()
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
		text := tail(l.Text)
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

// watchOutputs reads the output.log each step and item names now, from its
// start: followed while the step, or item, runs, and once it settled, read
// to its end. w.mu must be held.
func (t *tailer) watchOutputs() {
	w := t.w
	t.omu.Lock()
	defer t.omu.Unlock()
	for _, name := range w.order {
		s := w.steps[name]
		if s == nil {
			continue
		}
		t.watch(name, nil, w.outputLogs[outputKey(name, nil)], settled(s.Status))
		for _, it := range s.Items {
			i := it.Index
			t.watch(name, &i, w.outputLogs[outputKey(name, &i)], settled(it.Status))
		}
	}
}

func settled(status string) bool {
	return status == "passed" || status == "failed" || status == "skipped"
}

// watch reads rel, the output.log of the step or item: it follows it while
// the step runs, and reads what is left once it settled. t.omu must be
// held.
func (t *tailer) watch(step string, item *int, rel string, done bool) {
	key := outputKey(step, item)
	o := t.outputs[key]
	if rel == "" {
		return
	}
	if o == nil || o.rel != rel {
		if o != nil {
			o.stop()
		} else {
			// The output records heard before the output.log was known hold
			// what it holds.
			t.w.dropRecorded(step, item)
		}
		o = &output{rel: rel, step: step, item: item}
		t.outputs[key] = o
	}
	switch {
	case o.done:
	case done:
		// The step wrote all it will: what the follow did not carry yet is
		// read here, so every page holds it in the same poll.
		o.stop()
		if b, err := t.reader.Output(rel); err == nil && int64(len(b)) > o.got {
			o.held = append(o.held, b[o.got:]...)
			o.got = int64(len(b))
		}
		o.done = true
	case o.cancel == nil:
		ctx, cancel := context.WithCancel(context.Background())
		more, err := t.reader.FollowOutput(ctx, rel, 0)
		if err != nil {
			cancel()
			return
		}
		o.cancel = cancel
		go t.gather(o, more)
	}
}

// gather keeps what more carries of o's output.log, for the next poll to
// hand on after the records it reads.
func (t *tailer) gather(o *output, more <-chan []byte) {
	for b := range more {
		t.omu.Lock()
		if !o.done {
			o.held = append(o.held, b...)
			o.got += int64(len(b))
		}
		t.omu.Unlock()
	}
}

// passOutputs hands the page each whole line the output.logs gained, as a
// log line of its step, or item, and the end of one that settled. w.mu must
// be held.
func (t *tailer) passOutputs() {
	w := t.w
	t.omu.Lock()
	defer t.omu.Unlock()
	for _, key := range slices.Sorted(maps.Keys(t.outputs)) {
		o := t.outputs[key]
		end := bytes.LastIndexByte(o.held, '\n')
		if o.done {
			end = len(o.held) - 1
		}
		if end < 0 {
			continue
		}
		whole := string(o.held[:end+1])
		o.held = append(o.held[:0], o.held[end+1:]...)
		ls, at := w.liveOf(o.step), w.outputTime(o.step, o.item)
		for line := range strings.Lines(whole) {
			w.keepLine(ls, o.step, timedLine{at: at, liveLine: liveLine{Item: o.item, Kind: liveLog, Text: strings.TrimRight(line, "\r\n")}, output: true})
		}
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

func (t *tailer) stopOutputs() {
	t.omu.Lock()
	defer t.omu.Unlock()
	for _, o := range t.outputs {
		o.stop()
	}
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
