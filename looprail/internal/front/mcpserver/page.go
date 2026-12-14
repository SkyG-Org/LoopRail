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
// steps, or of one step's parts.
const (
	stepsPage = 's'
	partsPage = 'p'
)

// pageCursor is the opaque next_page of a page of kind that starts at the
// record key names: a step's name, or a part of one step.
func pageCursor(kind byte, key string) string {
	return base64.RawURLEncoding.EncodeToString(append([]byte{kind, ' '}, key...))
}

// pageKey is the key of the cursor page, which a page of kind gave.
func pageKey(page string, kind byte) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(page)
	if err != nil || len(b) < 2 || b[0] != kind || b[1] != ' ' {
		what := "a list of steps"
		if kind == partsPage {
			what = "one step"
		}
		return "", errors.New("page is not a next_page that an answer of " + what + " gave: call again with the next_page of the last answer and the same other arguments")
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

// stepRow is one step of a StepsOutput, and whether it is of an earlier
// loop.
type stepRow struct {
	row     StepRowOutput
	earlier bool
}

// stepsOutput is the page q names of the steps of the run rv, at now: its
// steps in run order, then those of earlier loops. A step whose row alone
// is over maxPage comes in short, as shortRow makes it.
func stepsOutput(rv runView, q stepsQuery, now time.Time) (StepsOutput, error) {
	rows, err := stepRows(rv, q.under, now)
	if err != nil {
		return StepsOutput{}, err
	}
	if q.changed != nil {
		rows = slices.DeleteFunc(rows, func(r stepRow) bool { return !q.changed[r.row.Name] })
	}
	if q.page != "" {
		name, err := pageKey(q.page, stepsPage)
		if err != nil {
			return StepsOutput{}, err
		}
		i := slices.IndexFunc(rows, func(r stepRow) bool { return r.row.Name == name })
		if i < 0 {
			return StepsOutput{}, errors.New("page names step " + strconv.Quote(name) + ", which the run no longer lists so: call again without page")
		}
		rows = rows[i:]
	}
	page := func(k int) StepsOutput {
		out := StepsOutput{RunID: rv.facts.ID, Steps: []StepRowOutput{}, Cursor: q.cursor, Since: q.since, Expired: q.expired}
		for _, r := range rows[:k] {
			if r.earlier {
				out.Earlier = append(out.Earlier, r.row)
			} else {
				out.Steps = append(out.Steps, r.row)
			}
		}
		if k < len(rows) {
			out.NextPage = pageCursor(stepsPage, rows[k].row.Name)
		}
		return out
	}
	most := min(pageLimit(q.limit), len(rows))
	for i := range rows[:most] {
		shortRow(&rows[i].row, func(r StepRowOutput) bool {
			alone := page(0)
			alone.Steps = []StepRowOutput{r}
			return len(asJSON(alone))+room <= maxPage
		})
	}
	return page(fit(most, func(k int) int { return len(asJSON(page(k))) })), nil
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
	if len(r.Outputs) > 0 {
		if r.LeftOut, r.Outputs = append(r.LeftOut, "outputs"), nil; fits(*r) {
			return
		}
	}
	if len(r.Attempts) > 0 {
		if r.LeftOut, r.Attempts = append(r.LeftOut, "attempts"), nil; fits(*r) {
			return
		}
	}
	for _, f := range fieldsOf(&r.StepOutput, stepKeeps...) {
		f.v.SetZero()
		if r.LeftOut = append(r.LeftOut, f.name); fits(*r) {
			return
		}
	}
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

// stepRows are the rows of the steps of the run rv, at now, in run order:
// its steps, then those of earlier loops. With under, they are only the
// step or the item under names, and the steps below it; a for_each step's
// item gives the step with that item alone.
func stepRows(rv runView, under string, now time.Time) ([]stepRow, error) {
	var rows []stepRow
	var each *model.Step
	var item *model.Item
	if under != "" && rv.m.Step(under) == nil {
		each, item = stepAt(rv.m, under)
	}
	for _, s := range rv.m.Steps {
		row := StepRowOutput{StepOutput: runStepOutput(rv.m, s, now, false), Attempts: attemptOutputs(s.Attempts), Dropped: s.Dropped}
		switch {
		case s == each && item != nil:
			row.Items = []ItemOutput{itemOutput(item)}
		case !below(s.Name, under):
			continue
		}
		rows = append(rows, stepRow{row: row})
	}
	for _, s := range rv.m.Earlier {
		if below(s.Name, under) {
			rows = append(rows, stepRow{row: StepRowOutput{StepOutput: stepOutput(s, now, false), Attempts: attemptOutputs(s.Attempts), Dropped: s.Dropped}, earlier: true})
		}
	}
	if under != "" && len(rows) == 0 {
		return nil, missing("run %s has no step or item %q, nor a step below it", rv.facts.ID, under)
	}
	return rows, nil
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
	for _, f := range fields {
		parts = append(parts, stepPart{f.kind, f.name, f.v.Interface()})
		if f.v.SetZero(); len(asJSON(*h))+room <= maxPage {
			break
		}
	}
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
// in short, as a brief status of it while it is live gives it, and of the
// page's events as many as fit in maxPage. A run in short too large for a
// page with one event comes without its largest parts, as shortRun leaves
// them out, and an event that does not fit alone with its largest fields
// left out, which left_out names.
func eventsOutput(rv runView, p eventsPage) EventsOutput {
	base := EventsOutput{RunOutput: runOutput(rv, view{detail: DetailBrief, atWork: true}, time.Now()), Updated: rv.updated, Dropped: p.Dropped}
	base.Loop = base.Looprail
	base.Inputs = rv.facts.Given
	if in := rv.m.Inputs[""]; in != nil {
		base.Inputs = in
	}
	base.Next = "Call get_looprail_status " + call(map[string]any{"run_id": rv.facts.ID}) + " for the rest of the run: every step, its outputs, tokens and operator."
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
// to fit: for one event past an events answer's run in short, an event too
// large for it coming short, as shortEvent makes it; for the next_page past
// the one step of a page of steps, as shortRow cuts it; and for the
// next_page, left_out and piece past the head of a page of a step's parts,
// as headParts cuts it.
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
	next := o.Next
	for _, p := range parts {
		p.clear(o)
		o.LeftOut = append(o.LeftOut, p.name)
		o.Next = next + " This page leaves out the run's " + strings.Join(o.LeftOut, ", ") + ", too large for it: get_looprail_status gives them, get_looprail_requests the pending requests whole, get_looprail_inputs the inputs and get_looprail_steps the steps."
		if fits(*o) {
			return
		}
	}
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
	short, left := ev, []string{}
	for _, name := range names {
		delete(fields, name)
		left = append(left, name)
		fields["left_out"], _ = json.Marshal(left)
		short, _ = json.Marshal(fields)
		if fits(short) {
			break
		}
	}
	return short
}
