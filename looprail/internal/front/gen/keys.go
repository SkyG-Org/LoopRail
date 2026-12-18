package gen

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// The patterns of the operator's text that say what the page says itself.
var (
	// glossed are the parts of a text a digit may stand in: a token, an
	// id as #123 and text in backticks. A digit in a word, as v2, is typed
	// all the same: the operator puts the word in backticks.
	glossed = regexp.MustCompile("\\{[a-z]+:[^}]*\\}|#\\d+\\b|`[^`]*`")
	digit   = regexp.MustCompile(`\S*\d\S*`)
	// spelled are the words that count or order in letters, which the page
	// counts.
	spelled = regexp.MustCompile(`(?i)\b(two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|twice|thrice|first|second|third|fourth|fifth|last round)\b`)
)

// say is the operator's text at, on one line, checked by the rules every
// text of a report follows: at most most characters, no web address, no
// digit outside a token, an id or backticks, and each token one of Tokens
// on a part of the run. It warns of a count spelled out. Empty when absent
// or dropped.
func (c *checker) say(raw json.RawMessage, at string, most int) string {
	s, ok := c.text(raw, at, most)
	if !ok {
		return ""
	}
	s = strings.Join(strings.Fields(s), " ")
	if address(s) {
		c.drop("%s: it holds a web address, which a report never shows", at)
		return ""
	}
	bare := glossed.ReplaceAllString(s, " ")
	if m := digit.FindString(bare); m != "" {
		c.wrong("%s: %q types a number (%q): the page computes every state, count, clock and round, so write a token such as {clock:REF} or {count:REF}, or leave it out", at, s, m)
		if c.refuse {
			return s
		}
		return ""
	}
	if m := spelled.FindString(bare); m != "" {
		c.warn("%s spells out a count or an order (%q): the page counts, so write a token or leave it out", at, m)
	}
	for _, t := range tokensIn(s) {
		if why := c.tokenWrong(t); why != "" {
			c.wrong("%s: the token %s %s", at, t.Raw, why)
			if !c.refuse {
				return ""
			}
		}
	}
	return s
}

// attention checks the notes on the rows of what asks a person.
func (c *checker) attention(raw json.RawMessage, ag *Agent, last *Report) []Note {
	if raw == nil || string(raw) == "null" {
		return nil
	}
	var list []map[string]json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		c.wrong(`attention: a list of {"ref": "request:<id>", "crux": "...", "lean": "<option id>", "sure": "low|some|high", "why": "..."}`)
		return nil
	}
	var out []Note
	for i, m := range list {
		at := fmt.Sprintf("attention[%d]", i)
		n := Note{Ref: c.ref(m["ref"], at+".ref")}
		if why := c.open(n.Ref, ag, last); why != "" {
			c.wrong("%s: %s", at, why)
			continue
		}
		n.Crux = c.say(m["crux"], at+".crux", MaxCrux)
		n.Why = c.say(m["why"], at+".why", MaxCrux)
		var lean, sure string
		json.Unmarshal(m["lean"], &lean)
		json.Unmarshal(m["sure"], &sure)
		if lean != "" {
			id, _ := strings.CutPrefix(n.Ref, RefRequest)
			opts := c.options(id)
			switch {
			case !strings.HasPrefix(n.Ref, RefRequest):
				c.wrong("%s.lean: only a request has options to lean to", at)
			case !slices.Contains(opts, lean):
				c.wrong("%s.lean: %q is no option of %s, whose options are %s", at, lean, n.Ref, strings.Join(opts, ", "))
			case !slices.Contains(Sures, sure) || n.Why == "":
				c.wrong("%s: a lean needs sure, one of %s, and why", at, strings.Join(Sures, ", "))
			default:
				n.Lean, n.Sure = lean, sure
			}
		}
		if n.Crux == "" && n.Lean == "" {
			c.drop("%s: a note needs a crux, or a lean", at)
			continue
		}
		out = append(out, n)
	}
	return out
}

// open says why ref is no row of what asks a person now, empty when it is
// one: an open request, a live agent step quiet past its quiet_ok, or a
// step that failed.
func (c *checker) open(ref string, ag *Agent, last *Report) string {
	switch {
	case strings.HasPrefix(ref, RefRequest):
		if c.run.Request(strings.TrimPrefix(ref, RefRequest)) == nil {
			return ref + " is no open request of this run: run.outline lists the open ones"
		}
	case strings.HasPrefix(ref, RefStall):
		step := strings.TrimPrefix(ref, RefStall)
		ok := cmp.Or(c.opts.QuietOK, DefaultQuietOK)
		if q := quietOf(ag, last, step); q > 0 {
			ok = q
		}
		ts, _ := c.find.Find(step)
		l := c.find.Live(ts)
		if l == nil || l.Node.St != progress.Running || c.opts.Logs == nil {
			return ref + " is no live agent step"
		}
		a := c.opts.Logs(l.Node.Key)
		if a == nil || a.Silent(c.now, progress.Started(l.Node)) < ok {
			return fmt.Sprintf("%s is not quiet past its quiet_ok of %s now", ref, Words(ok))
		}
	case strings.HasPrefix(ref, RefFault):
		ts, _ := c.find.Find(strings.TrimPrefix(ref, RefFault))
		if !slices.ContainsFunc(ts, func(t Target) bool { st := t.State(); return st == progress.Failed || st == progress.Stopped }) {
			return ref + " is no step that failed"
		}
	default:
		return fmt.Sprintf("%q is none of request:<id>, stall:<step> or fault:<step>", ref)
	}
	return ""
}

// options are the ids of the options of the open request id.
func (c *checker) options(id string) []string {
	r := c.run.Request(id)
	if r == nil {
		return nil
	}
	var out []string
	for _, o := range r.Options {
		out = append(out, o.ID)
	}
	return append(out, r.Choices...)
}

// quietOf is the quiet_ok the report's agent, else the last report's,
// gives the step, zero for none.
func quietOf(ag *Agent, last *Report, step string) time.Duration {
	for _, a := range []*Agent{ag} {
		if a != nil && a.QuietOK != "" && (a.Ref == "" || within(step, a.Ref) || within(a.Ref, step)) {
			return a.QuietFor()
		}
	}
	if last != nil && last.Agent != nil && last.Agent.QuietOK != "" && (within(step, last.Agent.Ref) || within(last.Agent.Ref, step)) {
		return last.Agent.QuietFor()
	}
	return 0
}

// more checks the earlier pictures to keep one click away: each as
// shape:ref, the picture of an earlier report of this run, kept in the
// report's shelf.
func (c *checker) more(raw json.RawMessage, r *Report, pictures []Focus) []string {
	if raw == nil || string(raw) == "null" {
		return nil
	}
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		c.wrong(`more: a list of "shape:ref", as "items:<step>"`)
		return nil
	}
	if len(list) > MaxMore {
		c.wrong("more: %d pictures, over the limit of %d", len(list), MaxMore)
		list = list[:MaxMore]
	}
	var out []string
	for i, m := range list {
		m = strings.TrimSpace(m)
		found := -1
		for j := len(pictures) - 1; j >= 0; j-- {
			if pictures[j].Name() == m {
				found = j
				break
			}
		}
		if found < 0 {
			var names []string
			for _, p := range pictures {
				if !slices.Contains(names, p.Name()) {
					names = append(names, p.Name())
				}
			}
			c.wrong("more[%d]: %q is no picture of an earlier report of this run; those are %s", i, m, cmp.Or(strings.Join(names, ", "), "none"))
			continue
		}
		out = append(out, m)
		r.Shelf = append(r.Shelf, pictures[found])
	}
	return out
}
