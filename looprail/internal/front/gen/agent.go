package gen

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Agent is what a report says of one live agent step, which the page's
// agent card shows: which step (Ref), a name for it (As), what it is doing
// and what comes next in the operator's words, one line of its log the
// operator picks out (Pin), how long it may stay quiet before the page
// asks a person to look (QuietOK, as 5m), and the parts of its work, when
// the agent named them itself, with the one it is on (At, from 0).
type Agent struct {
	Ref     string   `json:"ref,omitempty"`
	As      string   `json:"as,omitempty"`
	Doing   string   `json:"doing,omitempty"`
	Next    string   `json:"next,omitempty"`
	Pin     *Pin     `json:"pin,omitempty"`
	QuietOK string   `json:"quiet_ok,omitempty"`
	Parts   []string `json:"plan,omitempty"`
	At      int      `json:"at,omitempty"`
}

// planKey is the key of Agent.Parts in a report, as its json tag names it:
// the parts an agent named of its own work.
const planKey = "plan"

// Pin is one thought or message of an agent step's log the operator picks
// out: the step, the seq of one of its records, and why.
type Pin struct {
	Ref     string `json:"ref"`
	Seq     uint64 `json:"seq"`
	Because string `json:"because,omitempty"`
}

// QuietFor is how long the step may stay quiet, zero when the report does
// not say.
func (a *Agent) QuietFor() time.Duration {
	if a == nil || a.QuietOK == "" {
		return 0
	}
	d, err := time.ParseDuration(a.QuietOK)
	if err != nil {
		return 0
	}
	return d
}

// agent checks what the report says of a live agent step.
func (c *checker) agent(raw json.RawMessage, last *Report) *Agent {
	if raw == nil || string(raw) == "null" {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		c.wrong(`agent: an object with ref, as, doing, next, pin, quiet_ok, %q and at`, planKey)
		return nil
	}
	a := &Agent{Ref: c.ref(m["ref"], "agent.ref")}
	if a.Ref != "" && !c.agentStep(a.Ref) {
		c.wrong("agent.ref: %s is no agent step of this run; copy a ref from run.outline", a.Ref)
		a.Ref = ""
	}
	a.As = c.say(m["as"], "agent.as", MaxAs)
	a.Doing = c.say(m["doing"], "agent.doing", MaxDoing)
	a.Next = c.say(m["next"], "agent.next", MaxNext)
	if q := c.ref(m["quiet_ok"], "agent.quiet_ok"); q != "" {
		d, err := time.ParseDuration(q)
		if err != nil || d < MinQuietOK || d > MaxQuietOK {
			c.wrong("agent.quiet_ok: %q is no time from 1m to 15m, as 5m", q)
		} else {
			a.QuietOK = q
		}
	}
	if raw := m[planKey]; raw != nil {
		var parts []string
		if json.Unmarshal(raw, &parts) != nil || len(parts) < 2 || len(parts) > MaxParts {
			c.wrong("agent.%s: a list of 2 to %d of the agent's own names for the parts of its work", planKey, MaxParts)
		} else {
			for i, p := range parts {
				p = strings.Join(strings.Fields(p), " ")
				if p == "" || utf8.RuneCountInString(p) > MaxPartName {
					c.wrong("agent.%s[%d]: a part's name, at most %d characters", planKey, i, MaxPartName)
					parts = nil
					break
				}
				parts[i] = p
			}
			a.Parts = parts
		}
	}
	if raw := m["at"]; raw != nil {
		if json.Unmarshal(raw, &a.At) != nil || a.At < 0 || a.At >= max(len(a.Parts), 1) {
			c.wrong("agent.at: the part the agent is on, of the parts it named, from 0")
			a.At = 0
		}
	}
	if raw := m["pin"]; raw != nil && string(raw) != "null" {
		a.Pin = c.pin(raw, cmp.Or(a.Ref, lastRef(last)))
	}
	if a.Ref == "" && a.As == "" && a.Doing == "" && a.Next == "" && a.QuietOK == "" && a.Parts == nil && a.Pin == nil {
		return nil
	}
	return a
}

func lastRef(last *Report) string {
	if last == nil || last.Agent == nil {
		return ""
	}
	return last.Agent.Ref
}

// agentStep says ref names an agent step, or an agent gate, of the run.
func (c *checker) agentStep(ref string) bool {
	d, ok := c.shape.design(ref)
	return ok && (d.Kind == spec.KindAgent || d.Kind == spec.KindAgentGate)
}

// pin checks the line of a log the operator picks out: a thought or a
// message of the step.
func (c *checker) pin(raw json.RawMessage, ref string) *Pin {
	var in struct {
		Ref     json.RawMessage `json:"ref"`
		Seq     uint64          `json:"seq"`
		Because json.RawMessage `json:"because"`
	}
	if json.Unmarshal(raw, &in) != nil {
		c.wrong(`agent.pin: {"ref": "<step>", "seq": <a line's seq, as log.read gives it>, "because": "..."}`)
		return nil
	}
	p := &Pin{Ref: cmp.Or(c.ref(in.Ref, "agent.pin.ref"), ref), Seq: in.Seq}
	p.Because = c.say(in.Because, "agent.pin.because", MaxPinBecause)
	if p.Because == "" {
		c.wrong("agent.pin.because: say why this line is the news")
		return nil
	}
	if q := c.quoteOf(p); q == nil {
		c.wrong("agent.pin.seq: %d is no thought or message of %s: copy the seq of one of its lines from log.read", p.Seq, cmp.Or(p.Ref, "the agent step"))
		return nil
	}
	return p
}

// quoteOf is the thought or message of the pin's step that holds its
// record, nil for none.
func (c *checker) quoteOf(p *Pin) *Quote {
	if c.opts.Logs == nil || p.Ref == "" {
		return nil
	}
	ts, _ := c.find.Find(p.Ref)
	var keys []string
	for _, l := range c.find.snap.Tree.Leaves {
		if slices.ContainsFunc(ts, func(t Target) bool { return t.Round == 0 && t.Holds(l) }) {
			keys = append(keys, l.Node.Key)
		}
	}
	for _, k := range keys {
		if a := c.opts.Logs(k); a != nil {
			if q := a.Find(p.Seq); q != nil {
				return q
			}
		}
	}
	return nil
}

// within says the step named key in the events, as outer[1]/inner, is the
// step ref names or runs inside it: ref names its steps by name, and an
// item only where it gives one.
func within(key, ref string) bool {
	k, ok := parseStep(key)
	r, ok2 := parseStep(ref)
	if !ok || !ok2 || len(r.segs) > len(k.segs) {
		return false
	}
	for i, sg := range r.segs {
		if k.segs[i].name != sg.name || sg.item >= 0 && k.segs[i].item != sg.item {
			return false
		}
	}
	return true
}

// The kinds of a Sign.
const (
	SignThought = "thought"
	SignMessage = "message"
	SignCall    = "call"
	SignResult  = "result"
	SignFile    = "file"
)

// Sign is one record of an agent step's log as the view reads it: its
// seq, time, kind and block, its text, and for a call the tool's name and
// for a file its path, edited or read.
type Sign struct {
	Seq    uint64
	At     time.Time
	Kind   string
	Block  string
	Text   string
	Tool   string
	Path   string
	Edited bool
}

// Quote is one thought or message of an agent step, whole: its records'
// seqs, the first of which names it, when it began, and its text as the
// agent wrote it.
type Quote struct {
	Seqs []uint64
	At   time.Time
	Kind string
	Text string
	// block is the block of its records.
	block string
}

// Seq is the seq of the quote's first record.
func (q Quote) Seq() uint64 { return q.Seqs[0] }

// Call is one tool call of an agent step: its block, tool and start.
type Call struct {
	Block, Tool string
	At          time.Time
}

// The bounds of an Activity.
const (
	mostQuotes = 80
	mostSigns  = 400
	mostFiles  = 40
	// MinQuiet is the least silence that turns the pulse amber, and
	// quietTimes how many times the step's typical gap between records.
	MinQuiet   = 90 * time.Second
	quietTimes = 8
)

// Activity is what the log of one run of an agent step says, as the agent
// card and the stall row read it: its thoughts and messages, its tool
// calls, how many and which are open, the files it edited and when it last
// wrote a record. Loop is the loop of the step it is of: a record of a
// later loop starts it again, and Before is how long the loop before it
// ran, zero for none.
type Activity struct {
	Loop   int
	Quotes []Quote
	Calls  int
	Open   []Call
	Files  []string
	Edits  []time.Time
	Signs  []time.Time
	Last   time.Time
	Before time.Duration
	// Notes counts every thought and message, Quotes keeps the newest.
	Notes int
	first time.Time
}

// Add takes one record of loop of the step.
func (a *Activity) Add(loop int, s Sign) {
	if loop > a.Loop && (a.Loop > 0 || len(a.Signs) > 0) {
		before := time.Duration(0)
		if !a.first.IsZero() {
			before = a.Last.Sub(a.first)
		}
		*a = Activity{Before: before}
	}
	a.Loop = max(a.Loop, loop)
	if a.first.IsZero() || s.At.Before(a.first) {
		a.first = s.At
	}
	if !s.At.Before(a.Last) {
		a.Last = s.At
	}
	a.Signs = append(a.Signs, s.At)
	if len(a.Signs) > mostSigns {
		a.Signs = slices.Delete(a.Signs, 0, len(a.Signs)-mostSigns)
	}
	switch s.Kind {
	case SignThought, SignMessage:
		if n := len(a.Quotes); n > 0 && s.Block != "" && a.Quotes[n-1].Kind == s.Kind && a.Quotes[n-1].block == s.Block {
			q := &a.Quotes[n-1]
			q.Seqs = append(q.Seqs, s.Seq)
			q.Text += s.Text
			return
		}
		a.Notes++
		a.Quotes = append(a.Quotes, Quote{Seqs: []uint64{s.Seq}, At: s.At, Kind: s.Kind, Text: s.Text, block: s.Block})
		if len(a.Quotes) > mostQuotes {
			a.Quotes = slices.Delete(a.Quotes, 0, len(a.Quotes)-mostQuotes)
		}
	case SignCall:
		a.Calls++
		a.Open = append(a.Open, Call{Block: s.Block, Tool: s.Tool, At: s.At})
	case SignResult:
		// A result ends the call of its block, or the oldest open call when
		// none has it, so a call is never left open by a block it lost.
		if i := slices.IndexFunc(a.Open, func(c Call) bool { return c.Block == s.Block }); i >= 0 {
			a.Open = slices.Delete(a.Open, i, i+1)
		} else if len(a.Open) > 0 {
			a.Open = a.Open[1:]
		}
	case SignFile:
		if s.Edited && s.Path != "" {
			a.Files = slices.DeleteFunc(a.Files, func(p string) bool { return p == s.Path })
			a.Files = append(a.Files, s.Path)
			if len(a.Files) > mostFiles {
				a.Files = slices.Delete(a.Files, 0, len(a.Files)-mostFiles)
			}
			a.Edits = append(a.Edits, s.At)
		}
	}
}

// Find is the thought or message that holds the record seq, nil for none.
func (a *Activity) Find(seq uint64) *Quote {
	if a == nil {
		return nil
	}
	for i := range a.Quotes {
		if slices.Contains(a.Quotes[i].Seqs, seq) {
			return &a.Quotes[i]
		}
	}
	return nil
}

// Quiet is how long the step wrote no record by now, from started when it
// wrote none.
func (a *Activity) Quiet(now, started time.Time) time.Duration {
	last := started
	if a != nil && a.Last.After(last) {
		last = a.Last
	}
	if last.IsZero() {
		return 0
	}
	return max(now.Sub(last), 0)
}

// Silent is how long the step is quiet by now, as the stall row, the amber
// pulse and the stall:<step> note read it: since its newest record while
// a call of it has no result, the newest or one before it run beside
// others, or from started while it wrote no record. It is zero otherwise,
// since an agent that thinks between its calls is not stuck.
func (a *Activity) Silent(now, started time.Time) time.Duration {
	if a != nil && !a.Last.IsZero() && len(a.Open) == 0 {
		return 0
	}
	return a.Quiet(now, started)
}

// OpenCall is the newest call with no result yet, nil for none.
func (a *Activity) OpenCall() *Call {
	if a == nil || len(a.Open) == 0 {
		return nil
	}
	return &a.Open[len(a.Open)-1]
}

// Amber is the silence past which the pulse turns amber: MinQuiet, or
// quietTimes the step's median gap between records, whichever is longer.
func (a *Activity) Amber(started time.Time) time.Duration {
	if a == nil || len(a.Signs) == 0 {
		return MinQuiet
	}
	ts := slices.Clone(a.Signs)
	if !started.IsZero() {
		ts = append(ts, started)
	}
	slices.SortFunc(ts, time.Time.Compare)
	var gaps []time.Duration
	for i := 1; i < len(ts); i++ {
		gaps = append(gaps, ts[i].Sub(ts[i-1]))
	}
	if len(gaps) == 0 {
		return MinQuiet
	}
	slices.Sort(gaps)
	return max(MinQuiet, quietTimes*gaps[len(gaps)/2])
}

// Newest is the newest quotable thought or message, nil for none.
func (a *Activity) Newest() *Quote {
	if a == nil {
		return nil
	}
	for i := len(a.Quotes) - 1; i >= 0; i-- {
		if Quotable(a.Quotes[i].Text) {
			return &a.Quotes[i]
		}
	}
	return nil
}

// Since counts the thoughts and messages that began after t.
func (a *Activity) Since(t time.Time) int {
	if a == nil {
		return 0
	}
	n := 0
	for _, q := range a.Quotes {
		if q.At.After(t) {
			n++
		}
	}
	return n
}

// Quotable says a line of an agent's may stand as a quote: it starts a
// sentence and is not a JSON blob.
func Quotable(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "{\"") || strings.HasPrefix(s, "[") {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r) || strings.ContainsRune("`*\"'“", r)
}

// LiveAgents are the live agent steps of the run, the longest running
// first.
func LiveAgents(snap *progress.Snapshot) []progress.Leaf {
	var out []progress.Leaf
	for _, l := range snap.Tree.Leaves {
		k := l.Node.D.Kind
		if (k == spec.KindAgent || k == spec.KindAgentGate) && (l.Node.St == progress.Running || l.Node.St == progress.Asking) {
			out = append(out, l)
		}
	}
	slices.SortStableFunc(out, func(a, b progress.Leaf) int {
		return progress.Started(a.Node).Compare(progress.Started(b.Node))
	})
	return out
}

// AgentOf is the live agent step the page's agent card shows: the one the
// report names, else the longest running; false when none is live.
func AgentOf(snap *progress.Snapshot, ref string) (progress.Leaf, bool) {
	live := LiveAgents(snap)
	if len(live) == 0 {
		return progress.Leaf{}, false
	}
	if ref != "" {
		for _, l := range live {
			if within(l.Node.Key, ref) {
				return l, true
			}
		}
	}
	return live[0], true
}

// Within says the step named key in the events is the step ref names or
// runs inside it.
func Within(key, ref string) bool { return within(key, ref) }

// SignOf is a record of a run's log, by its fields, as the agent card
// reads it, false for one it does not read: an agent's thought, message,
// tool call and its result, and a file it edited or read. The kinds and
// the data are those of run/logs, which this package does not import: a
// call's data names its tool, and a file's says whether it was edited.
func SignOf(seq uint64, at time.Time, source, kind, block, text string, data json.RawMessage) (Sign, bool) {
	if source != "agent" {
		return Sign{}, false
	}
	s := Sign{Seq: seq, At: at, Kind: kind, Block: block, Text: text}
	switch kind {
	case SignThought, SignMessage, SignResult:
	case SignCall:
		var d struct {
			Name string `json:"name"`
		}
		json.Unmarshal(data, &d)
		s.Tool = d.Name
		if s.Tool == "" {
			s.Tool, _, _ = strings.Cut(text, " ")
		}
	case SignFile:
		var d struct {
			Edited bool `json:"edited"`
		}
		json.Unmarshal(data, &d)
		s.Edited, s.Path = d.Edited, strings.TrimSpace(text)
	default:
		return Sign{}, false
	}
	return s, true
}
