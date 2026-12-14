package mcpserver

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// The pages of get_looprail_steps and get_looprail_events. A page holds at
// most its limit of records, pageRecords by default and maxRecords at
// most, and stops before the record that would take its answer past
// maxPage bytes, which a client such as Claude Code reads whole. A page
// always holds one record at least, so paging always moves on.
const (
	pageRecords = 50
	maxPage     = 16 << 10
)

// pageLimit is the most records a page of limit holds: pageRecords for 0
// or less, and at most maxRecords.
func pageLimit(limit int) int {
	if limit <= 0 {
		return pageRecords
	}
	return min(limit, maxRecords)
}

// fit is how many records, from the first, a page holds of most it may:
// the most k whose answer size(k) is at most maxPage bytes, and 1 when even
// one record is over. size grows with k, so fit doubles k to find a page
// over maxPage, then halves the gap, and never sizes a page much past it.
func fit(most int, size func(k int) int) int {
	if most <= 1 {
		return most
	}
	// lo is the most records known to fit, or 1, and hi the fewest known
	// not to.
	lo, hi := 1, 2
	for ; size(hi) <= maxPage; hi = min(hi*2, most) {
		if lo = hi; hi == most {
			return most
		}
	}
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if size(mid) <= maxPage {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// The kinds of page a get_looprail_steps cursor names: a page of the run's
// steps, a page of the steps that changed since a cursor, or a page of one
// step's parts.
const (
	stepsPage   = 's'
	changedPage = 'c'
	partsPage   = 'p'
)

// pageCursor is the opaque next_page of a page of kind that starts at the
// record key names: a step's name, or a part of one step.
func pageCursor(kind byte, key string) string {
	return base64.RawURLEncoding.EncodeToString(append([]byte{kind, ' '}, key...))
}

// pageKinds name the answer each kind of page is of, as an error says it.
var pageKinds = map[byte]string{
	stepsPage:   "the steps, without since",
	changedPage: "the steps that changed, with since",
	partsPage:   "one step, with step",
}

// pageKey is the key of the cursor page, which a page of kind gave. A
// cursor of another kind is an error that names the answer it is of, so
// that the client calls again with that answer's arguments.
func pageKey(page string, kind byte) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(page)
	if err != nil || len(b) < 2 || pageKinds[b[0]] == "" || b[1] != ' ' {
		return "", errors.New("page is not a next_page that an answer of get_looprail_steps gave: call again with the next_page of the last answer and the same other arguments")
	}
	if b[0] != kind {
		return "", errors.New("page is the next_page of an answer of " + pageKinds[b[0]] + ", and this call asks for " + pageKinds[kind] + ": call again with the same other arguments as the answer that gave it")
	}
	return string(b[2:]), nil
}

// stepsQuery is what an answer of get_looprail_steps with no step gives:
// the steps from the one page names, of the steps under names, and with
// changed only those it holds; at most limit of them, as pageLimit reads
// it. Cursor, since and expired are its answer's, as since gives them.
type stepsQuery struct {
	under, page string
	limit       int
	// changed, when not nil, keeps only the steps it names.
	changed                map[string]bool
	cursor, since, expired *uint64
}

// stepRef is one step a page of steps may give: the step, the item of it
// that under names, which it gives alone, and whether it is of an earlier
// loop.
type stepRef struct {
	s       *model.Step
	item    *model.Item
	earlier bool
}

// row is the row of the step at now.
func (r stepRef) row(m *model.Run, now time.Time) StepRowOutput {
	if r.earlier {
		return StepRowOutput{StepOutput: stepOutput(r.s, now, false), Attempts: attemptOutputs(r.s.Attempts), Dropped: r.s.Dropped}
	}
	row := StepRowOutput{StepOutput: runStepOutput(m, r.s, now, false), Attempts: attemptOutputs(r.s.Attempts), Dropped: r.s.Dropped}
	if r.item != nil {
		row.Items = []ItemOutput{itemOutput(r.item)}
	}
	return row
}

// stepsOutput is the page q names of the steps of the run rv, at now: its
// steps in run order, then those of earlier loops. It builds the rows of
// that page only. A step whose page alone is over maxPage comes in short,
// as shortRow makes it.
//
// A page of a since answer names its kind in its cursor, so that a page
// that follows it once the since cursor expired, as expired says, lists
// every step from the first rather than every step from the cursor's,
// which would leave out the steps before it that did not change.
func stepsOutput(rv runView, q stepsQuery, now time.Time) (StepsOutput, error) {
	refs, err := stepRefs(rv, q.under, q.changed)
	if err != nil {
		return StepsOutput{}, err
	}
	kind := byte(stepsPage)
	if q.changed != nil {
		kind = changedPage
	}
	if q.page != "" {
		name, err := pageKey(q.page, kind)
		if err != nil {
			// A page of a since answer whose cursor expired since starts
			// at the first step.
			if _, e := pageKey(q.page, changedPage); e != nil || q.expired == nil {
				return StepsOutput{}, err
			}
		} else {
			i := slices.IndexFunc(refs, func(r stepRef) bool { return r.s.Name == name })
			if i < 0 {
				return StepsOutput{}, errors.New("page names step " + strconv.Quote(name) + ", which the run no longer lists so: call again without page")
			}
			refs = refs[i:]
		}
	}
	most := min(pageLimit(q.limit), len(refs))
	rows := make([]StepRowOutput, most)
	for i, r := range refs[:most] {
		rows[i] = r.row(rv.m, now)
	}
	// page is the page of the rows from the ref first, then next_page
	// names the ref next.
	page := func(first int, rows []StepRowOutput, next int) StepsOutput {
		out := StepsOutput{RunID: rv.facts.ID, Steps: []StepRowOutput{}, Cursor: q.cursor, Since: q.since, Expired: q.expired}
		for i, r := range rows {
			if refs[first+i].earlier {
				out.Earlier = append(out.Earlier, r)
			} else {
				out.Steps = append(out.Steps, r)
			}
		}
		if next < len(refs) {
			out.NextPage = pageCursor(kind, refs[next].s.Name)
		}
		return out
	}
	for i := range rows {
		shortRow(&rows[i], func(r StepRowOutput) bool {
			return len(asJSON(page(i, []StepRowOutput{r}, i+1))) <= maxPage
		})
	}
	k := fit(most, func(k int) int { return len(asJSON(page(0, rows[:k], k))) })
	return page(0, rows[:k], k), nil
}

// shortRow leaves out of the row r, while a page of it alone does not fit,
// its items, which items_left_out counts, then its outputs, its attempts
// and its largest other fields but its name and status, which left_out
// names: get_looprail_steps with its step gives them.
func shortRow(r *StepRowOutput, fits func(StepRowOutput) bool) {
	if fits(*r) {
		return
	}
	if len(r.Items) > 0 {
		if r.ItemsLeftOut, r.Items = len(r.Items), nil; fits(*r) {
			return
		}
	}
	var parts []leavable
	if len(r.Outputs) > 0 {
		parts = append(parts, leavable{"outputs", func() { r.Outputs = nil }})
	}
	if len(r.Attempts) > 0 {
		parts = append(parts, leavable{"attempts", func() { r.Attempts = nil }})
	}
	// The outputs come first, so they are not among the largest fields.
	for _, f := range fieldsOf(&r.StepOutput, append(slices.Clone(stepKeeps), "outputs")...) {
		parts = append(parts, leavable{f.name, f.v.SetZero})
	}
	leaveOut(parts, func(left []string) bool {
		r.LeftOut = left
		return fits(*r)
	})
}

// leavable is a part of an answer that a page may leave out: its name, and
// what clears it.
type leavable struct {
	name  string
	clear func()
}

// leaveOut clears the parts in order while the answer does not fit, as
// fits says once it set in the answer the names of the parts left out,
// left: the answer holds them when leaveOut returns. Each caller orders its
// parts: the largest first, after those a page leaves out first.
func leaveOut(parts []leavable, fits func(left []string) bool) {
	var left []string
	for _, p := range parts {
		if fits(left) {
			return
		}
		p.clear()
		left = append(left, p.name)
	}
	fits(left)
}

// stepKeeps and itemKeeps are the fields of a step and of an item, by their
// JSON names, that a page never leaves out: those that name it and its
// status.
var (
	stepKeeps = []string{"name", "loop_path", "status"}
	itemKeeps = []string{"index", "status"}
)

// field is one field of a step or an item that a page may leave out: its
// JSON name, its value, settable, and the length of its JSON text.
type field struct {
	name string
	v    reflect.Value
	size int
}

// fieldsOf are the fields of the struct p points to that are set, but
// those keep names, largest first.
func fieldsOf(p any, keep ...string) []field {
	e := reflect.ValueOf(p).Elem()
	var out []field
	for i := range e.NumField() {
		name, _, _ := strings.Cut(e.Type().Field(i).Tag.Get("json"), ",")
		if name == "" || name == "-" || slices.Contains(keep, name) || e.Field(i).IsZero() {
			continue
		}
		b, _ := json.Marshal(e.Field(i).Interface())
		out = append(out, field{name, e.Field(i), len(b)})
	}
	slices.SortStableFunc(out, func(a, b field) int { return b.size - a.size })
	return out
}

// setField sets to v the field of the struct p points to whose JSON name
// is name.
func setField(p any, name string, v any) {
	e := reflect.ValueOf(p).Elem()
	for i := range e.NumField() {
		if n, _, _ := strings.Cut(e.Type().Field(i).Tag.Get("json"), ","); n == name {
			e.Field(i).Set(reflect.ValueOf(v))
			return
		}
	}
}

// stepRefs are the steps of the run rv in run order: its steps, then those
// of earlier loops. With under, they are only the step or the item under
// names, and the steps below it; a for_each step's item gives the step with
// that item alone. Then with changed, they are only those it names.
func stepRefs(rv runView, under string, changed map[string]bool) ([]stepRef, error) {
	var refs []stepRef
	var each *model.Step
	var item *model.Item
	if under != "" && rv.m.Step(under) == nil {
		each, item = stepAt(rv.m, under)
	}
	for _, s := range rv.m.Steps {
		switch {
		case s == each && item != nil:
			refs = append(refs, stepRef{s: s, item: item})
		case below(s.Name, under):
			refs = append(refs, stepRef{s: s})
		}
	}
	for _, s := range rv.m.Earlier {
		if below(s.Name, under) {
			refs = append(refs, stepRef{s: s, earlier: true})
		}
	}
	if under != "" && len(refs) == 0 {
		return nil, missing("run %s has no step or item %q, nor a step below it", rv.facts.ID, under)
	}
	if changed != nil {
		refs = slices.DeleteFunc(refs, func(r stepRef) bool { return !changed[r.s.Name] })
	}
	return refs, nil
}

// below says whether the step name is the step or item path names, or a
// step below it: of its run, as checks[1]/probe is below checks and
// checks[1], or of one of its earlier loops, as w@1[0]/probe is below w.
// Every step is below an empty path.
func below(name, path string) bool {
	if path == "" || name == path {
		return true
	}
	rest, ok := strings.CutPrefix(name, path)
	return ok && (rest[0] == '/' || rest[0] == '[' || rest[0] == '@')
}

// partQuery is the page of one step's parts an answer of
// get_looprail_steps with step gives: from the part page names, at most
// limit, as pageLimit reads it.
type partQuery struct {
	page  string
	limit int
}

// stepPart is one record of a step answer that pages: a field of the step
// or of the item too large to come with it, by its JSON name; an output of
// the step, or of the item, by its name; an item of a for_each step, by its
// index; or a run the step or the item made before, by its place in
// attempts.
type stepPart struct {
	kind, key string
	value     any
}

// of names the part as its piece does: step.retries, item.label,
// outputs.plan, items[3] or attempts[0].
func (p stepPart) of() string {
	switch p.kind {
	case "step", "item", "outputs":
		return p.kind + "." + p.key
	}
	return p.kind + "[" + p.key + "]"
}

// partCursor is the next_page of a page of a step's parts that starts at
// the byte from of the JSON text of the part p.
func partCursor(p stepPart, from int) string {
	return pageCursor(partsPage, p.kind+"\x00"+p.key+"\x00"+strconv.Itoa(from))
}

// partAt is where in parts the cursor key starts: the part, and the byte
// of its JSON text.
func partAt(parts []stepPart, key string) (int, int, error) {
	if f := strings.Split(key, "\x00"); len(f) == 3 {
		from, err := strconv.Atoi(f[2])
		i := slices.IndexFunc(parts, func(p stepPart) bool { return p.kind == f[0] && p.key == f[1] })
		if err == nil && i >= 0 && from >= 0 {
			return i, from, nil
		}
	}
	return 0, 0, errors.New("page names a part the step no longer has: call again without page")
}

// pageStep cuts out, the step or the item an answer of get_looprail_steps
// with step gives, to the page q names. Its parts are its records: the
// fields of its head, the step or the item without its parts, too large for
// a page with it, as headParts leaves them out, then its outputs, or the
// item's, by name, then its items by index, then its attempts. A page holds
// as many as fit, from the one q's page names. A part too large for a page
// alone comes as a piece, the most of its JSON text that fits, and the next
// pages give the rest of it.
func pageStep(out *StepPartOutput, q partQuery) error {
	head := *out
	head.Step.Items, head.Step.Outputs, head.Attempts = nil, nil, nil
	outputs := out.Step.Outputs
	if out.Item != nil {
		item := *out.Item
		outputs, item.Outputs, head.Item = item.Outputs, nil, &item
	}
	parts := headParts(&head)
	for _, name := range slices.Sorted(maps.Keys(outputs)) {
		parts = append(parts, stepPart{"outputs", name, outputs[name]})
	}
	for _, it := range out.Step.Items {
		parts = append(parts, stepPart{"items", strconv.Itoa(it.Index), it})
	}
	for i, a := range out.Attempts {
		parts = append(parts, stepPart{"attempts", strconv.Itoa(i), a})
	}
	from := 0
	if q.page != "" {
		key, err := pageKey(q.page, partsPage)
		if err != nil {
			return err
		}
		var i int
		if i, from, err = partAt(parts, key); err != nil {
			return err
		}
		parts = parts[i:]
	}
	page := func(k int) StepPartOutput {
		p := head
		outputs := &p.Step.Outputs
		if head.Item != nil {
			item := *head.Item
			p.Item, outputs = &item, &item.Outputs
		}
		for _, part := range parts[:k] {
			switch part.kind {
			case "step":
				setField(&p.Step, part.key, part.value)
			case "item":
				setField(p.Item, part.key, part.value)
			case "items":
				p.Step.Items = append(p.Step.Items, part.value.(ItemOutput))
			case "attempts":
				p.Attempts = append(p.Attempts, part.value.(AttemptOutput))
			default:
				if *outputs == nil {
					*outputs = map[string]any{}
				}
				(*outputs)[part.key] = part.value
			}
		}
		for _, part := range parts[k:] {
			if part.kind == "step" || part.kind == "item" {
				p.LeftOut = append(p.LeftOut, part.of())
			}
		}
		if k < len(parts) {
			p.NextPage = partCursor(parts[k], 0)
		}
		return p
	}
	size := func(p StepPartOutput) int { return len(asJSON(p)) }
	if len(parts) == 0 || from == 0 && size(page(1)) <= maxPage {
		*out = page(fit(min(pageLimit(q.limit), len(parts)), func(k int) int { return size(page(k)) }))
		return nil
	}
	b, _ := json.Marshal(parts[0].value)
	text := string(b)
	if from >= len(text) {
		return errors.New("page names a part of the step past its end: call again without page")
	}
	piece := func(n int) StepPartOutput {
		p := page(0)
		end := runeEnd(text, from, from+n)
		p.Piece = &PieceOutput{Of: parts[0].of(), From: from, Size: len(text), Text: text[from:end]}
		switch {
		case end < len(text):
			p.NextPage = partCursor(parts[0], end)
		case len(parts) > 1:
			p.NextPage = partCursor(parts[1], 0)
		default:
			p.NextPage = ""
		}
		return p
	}
	*out = piece(fit(len(text)-from, func(n int) int { return size(piece(n)) }))
	return nil
}

// headParts leaves out of the head h of a step answer, while it is too
// large for a page with room to spare, its largest fields, of the step and
// of the item, but those that name them and their status, and gives them as
// the parts that the pages give in their place.
func headParts(h *StepPartOutput) []stepPart {
	if len(asJSON(*h))+room <= maxPage {
		return nil
	}
	type headField struct {
		kind string
		field
	}
	var fields []headField
	for _, f := range fieldsOf(&h.Step, stepKeeps...) {
		fields = append(fields, headField{"step", f})
	}
	if h.Item != nil {
		for _, f := range fieldsOf(h.Item, itemKeeps...) {
			fields = append(fields, headField{"item", f})
		}
	}
	slices.SortStableFunc(fields, func(a, b headField) int { return b.size - a.size })
	var parts []stepPart
	var leave []leavable
	for _, f := range fields {
		leave = append(leave, leavable{f.name, func() {
			parts = append(parts, stepPart{f.kind, f.name, f.v.Interface()})
			f.v.SetZero()
		}})
	}
	leaveOut(leave, func([]string) bool { return len(asJSON(*h))+room <= maxPage })
	return parts
}

// runeEnd is where a piece of s from the byte from ends that stops at end:
// there, or before it at the start of the rune end falls in, so that it
// never cuts a rune in two, and past from by one rune at least.
func runeEnd(s string, from, end int) int {
	for e := min(end, len(s)); e > from; e-- {
		if e == len(s) || utf8.RuneStart(s[e]) {
			return e
		}
	}
	_, n := utf8.DecodeRuneInString(s[from:])
	return from + n
}

// eventsOutput is the events answer of the run rv with the page p: the run
// as a brief status of it gives it, and of the page's events as many as fit
// in maxPage. A run too large for a page with one event comes without its
// largest parts, as shortRun leaves them out, and an event that does not
// fit alone with its largest fields left out, which left_out names.
func eventsOutput(rv runView, p eventsPage) EventsOutput {
	base := EventsOutput{RunOutput: runOutput(rv, view{detail: DetailBrief}, time.Now()), Updated: rv.updated, Dropped: p.Dropped}
	base.Loop = base.Looprail
	base.Inputs = rv.facts.Given
	if in := rv.m.Inputs[""]; in != nil {
		base.Inputs = in
	}
	base.Next = "Call get_looprail_status " + call(map[string]any{"run_id": rv.facts.ID}) + " for the rest of the run, such as its operator, and while it is live every step with its outputs and tokens."
	base.Events = []json.RawMessage{}
	shortRun(&base, func(o EventsOutput) bool { return len(asJSON(o))+room <= maxPage })
	evs := slices.Clone(p.Events)
	page := func(k int) EventsOutput {
		out, cut := base, len(evs)-k
		earlier, cursor, later := p.Earlier, p.Cursor, p.Later
		if p.Forward {
			out.Events = evs[:k]
			cursor, later = cursor-cut, later+cut
		} else {
			out.Events = evs[cut:]
			earlier += cut
		}
		out.Cursor = cursor
		if later > 0 && len(out.Events) > 0 {
			out.After = &cursor
		}
		if earlier > 0 && len(out.Events) > 0 {
			n := min(p.Limit, earlier)
			first := cursor - len(out.Events) + 1
			out.More = "Call get_looprail_events " + call(map[string]any{"run_id": rv.facts.ID, "after": first - 1 - n, "limit": n}) + " for the events before these."
		}
		return out
	}
	for i, ev := range evs {
		evs[i] = shortEvent(ev, func(short json.RawMessage) bool {
			alone := page(len(evs))
			alone.Events = []json.RawMessage{short}
			return len(asJSON(alone)) <= maxPage
		})
	}
	return page(fit(len(evs), func(k int) int { return len(asJSON(page(k))) }))
}

// room is what a page keeps to spare once the part it always gives is cut
// to fit: for one event past an events answer's run, an event too large for
// it coming short, as shortEvent makes it; and for the next_page, left_out
// and piece past the head of a page of a step's parts, as headParts cuts
// it.
const room = 1 << 10

// runParts are the parts of the run in short of an events answer that
// shortRun may leave out, by their JSON names, each with what clears it.
var runParts = []struct {
	name  string
	clear func(*EventsOutput)
}{
	{"inputs", func(o *EventsOutput) { o.Inputs, o.RunOutput.Inputs = nil, nil }},
	{"last_output", func(o *EventsOutput) { o.LastOutput = nil }},
	{"outputs", func(o *EventsOutput) { o.Outputs = nil }},
	{"pending", func(o *EventsOutput) { o.Pending = []RequestOutput{} }},
	{"steps", func(o *EventsOutput) { o.Steps = []StepOutput{} }},
	{"earlier", func(o *EventsOutput) { o.Earlier = nil }},
	{"waiting", func(o *EventsOutput) { o.Waiting = nil }},
	{"signals", func(o *EventsOutput) { o.Signals = nil }},
	{"errors", func(o *EventsOutput) { o.Errors = nil }},
	{"limited", func(o *EventsOutput) { o.Limited = nil }},
	{"limits", func(o *EventsOutput) { o.Limits = nil }},
	{"sessions", func(o *EventsOutput) { o.Sessions = nil }},
	{"states", func(o *EventsOutput) { o.States = nil }},
	{"operator", func(o *EventsOutput) { o.Operator = nil }},
	{"offered", func(o *EventsOutput) { o.Offered = nil }},
	{"migrated", func(o *EventsOutput) { o.Migrated = nil }},
}

// shortRun leaves out of the events answer o, while it does not fit, the
// largest of its run's runParts, which its left_out names, and its next
// says which calls give them.
func shortRun(o *EventsOutput, fits func(EventsOutput) bool) {
	if fits(*o) {
		return
	}
	size := len(asJSON(*o))
	type part struct {
		name  string
		clear func(*EventsOutput)
		saves int
	}
	var parts []part
	for _, p := range runParts {
		c := *o
		p.clear(&c)
		if saves := size - len(asJSON(c)); saves > 0 {
			parts = append(parts, part{p.name, p.clear, saves})
		}
	}
	slices.SortStableFunc(parts, func(a, b part) int { return b.saves - a.saves })
	var leave []leavable
	for _, p := range parts {
		leave = append(leave, leavable{p.name, func() { p.clear(o) }})
	}
	next := o.Next
	leaveOut(leave, func(left []string) bool {
		if o.LeftOut = left; len(left) > 0 {
			o.Next = next + " This page leaves out the run's " + strings.Join(left, ", ") + ", too large for it: get_looprail_status gives them, get_looprail_requests the pending requests whole, get_looprail_inputs the inputs and get_looprail_steps the steps."
		}
		return fits(*o)
	})
}

// shortEvent is the event ev, or when a page of it alone does not fit, the
// event with its largest fields left out, but its name, until it fits, and
// left_out naming them in the order they were left out.
func shortEvent(ev json.RawMessage, fits func(json.RawMessage) bool) json.RawMessage {
	if fits(ev) {
		return ev
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(ev, &fields) != nil {
		return ev
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		if name != "event" {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		if d := len(fields[b]) - len(fields[a]); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	var leave []leavable
	for _, name := range names {
		leave = append(leave, leavable{name, func() { delete(fields, name) }})
	}
	short := ev
	leaveOut(leave, func(left []string) bool {
		if len(left) > 0 {
			fields["left_out"], _ = json.Marshal(left)
			short, _ = json.Marshal(fields)
		}
		return fits(short)
	})
	return short
}
