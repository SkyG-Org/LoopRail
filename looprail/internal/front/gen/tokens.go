package gen

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// The kinds of token: what the page fills a token with as it draws.
const (
	TokenClock   = "clock"
	TokenCount   = "count"
	TokenRound   = "round"
	TokenLeft    = "left"
	TokenTools   = "tools"
	TokenFiles   = "files"
	TokenWaited  = "waited"
	TokenSilence = "silence"
)

// Tokens are the kinds of token, each written {kind:REF}; count takes
// {count:REF:running} too, and waited a request's id for its REF.
var Tokens = []string{TokenClock, TokenCount, TokenRound, TokenLeft, TokenTools, TokenFiles, TokenWaited, TokenSilence}

// Token is one live token of the operator's text.
type Token struct {
	Raw, Kind, Ref, Filter string
}

var tokenText = regexp.MustCompile(`\{([a-z]+):([^}]*)\}`)

// tokensIn are the tokens of s, in order.
func tokensIn(s string) []Token {
	var out []Token
	for _, m := range tokenText.FindAllStringSubmatch(s, -1) {
		t := Token{Raw: m[0], Kind: m[1], Ref: strings.TrimSpace(m[2])}
		if i := strings.LastIndex(t.Ref, ":"); i >= 0 && !strings.HasPrefix(t.Ref, RefRequest) {
			t.Ref, t.Filter = t.Ref[:i], t.Ref[i+1:]
		}
		out = append(out, t)
	}
	return out
}

// OneToken says s is one token and nothing else.
func OneToken(s string) bool {
	ts := tokensIn(s)
	return len(ts) == 1 && ts[0].Raw == strings.TrimSpace(s)
}

// tokenWrong says what is wrong with t, empty when nothing is.
func (c *checker) tokenWrong(t Token) string {
	if !slices.Contains(Tokens, t.Kind) {
		return "is none of the tokens: {clock:REF}, {count:REF}, {count:REF:running}, {round:REF}, {left:REF}, {tools:REF}, {files:REF}, {waited:REQUEST}, {silence:REF}"
	}
	if t.Filter != "" && (t.Kind != TokenCount || t.Filter != "running") {
		return fmt.Sprintf("takes no :%s", t.Filter)
	}
	if t.Kind == TokenWaited {
		if c.run.Request(strings.TrimPrefix(t.Ref, RefRequest)) == nil {
			return "names no open request of this run: write its id, as run.outline lists it"
		}
		return ""
	}
	d, ok := c.shape.design(t.Ref)
	switch {
	case !ok:
		return "names no step of this run: copy a ref from run.outline"
	case t.Kind == TokenLeft && d.OnFail == "":
		return "names no step that sends the run back"
	case (t.Kind == TokenTools || t.Kind == TokenFiles || t.Kind == TokenSilence) && !c.agentStep(t.Ref):
		return "names no agent step"
	}
	return ""
}

// Part is one part of a text of the report as the page draws it: the
// operator's own words, or a token's value, which Since, when set, says is
// a clock that counts on from then.
type Part struct {
	Text  string
	Token bool
	Since time.Time
}

// Plain is the text of parts as one string.
func Plain(parts []Part) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// Values fill the tokens of a report: the run read at a time, its logs,
// and when its requests opened.
type Values struct {
	Find  *Finder
	Run   *model.Run
	Now   time.Time
	Logs  func(key string) *Activity
	Waits *progress.Waits
}

// Fill is s with each token filled.
func (v *Values) Fill(s string) []Part {
	var out []Part
	from := 0
	for _, loc := range tokenText.FindAllStringIndex(s, -1) {
		if loc[0] > from {
			out = append(out, Part{Text: s[from:loc[0]]})
		}
		out = append(out, v.Value(tokensIn(s[loc[0]:loc[1]])[0]))
		from = loc[1]
	}
	if from < len(s) {
		out = append(out, Part{Text: s[from:]})
	}
	return out
}

// Value is what the token t stands for now.
func (v *Values) Value(t Token) Part {
	p := Part{Token: true}
	if t.Kind == TokenWaited {
		id := strings.TrimPrefix(t.Ref, RefRequest)
		r := v.Run.Request(id)
		if r == nil {
			p.Text = "answered"
			return p
		}
		if v.Waits == nil {
			p.Text = "open"
			return p
		}
		if from := v.Waits.OpenSince(id, r.Step); !from.IsZero() {
			p.Text, p.Since = Words(v.Now.Sub(from)), from
			return p
		}
		p.Text = "open"
		return p
	}
	ts, _ := v.Find.Find(t.Ref)
	switch t.Kind {
	case TokenClock:
		var from, to time.Time
		live := false
		for _, x := range ts {
			start, end := x.Span()
			if start != nil && (from.IsZero() || start.Before(from)) {
				from = *start
			}
			if Live(x.State()) {
				live = true
			} else if end != nil && end.After(to) {
				to = *end
			}
		}
		switch {
		case from.IsZero():
			p.Text = "not started"
		case live:
			p.Text, p.Since = Words(v.Now.Sub(from)), from
		default:
			p.Text = Words(to.Sub(from))
		}
	case TokenCount:
		if t.Filter == "running" {
			n := 0
			for _, x := range ts {
				if len(x.Node.Items) > 1 && x.Index < 0 {
					for _, it := range x.Node.Items {
						if progress.Live(it.St) {
							n++
						}
					}
					continue
				}
				for _, l := range v.Find.snap.Tree.Leaves {
					if progress.Live(l.Node.St) && x.Holds(l) {
						n++
					}
				}
			}
			p.Text = strconv.Itoa(n)
			break
		}
		done, of := 0, 0
		for _, x := range ts {
			d, o := x.Count()
			done, of = done+d, of+o
		}
		p.Text = strconv.Itoa(done) + " of " + strconv.Itoa(of)
	case TokenRound:
		n := 1
		for _, x := range ts {
			n = max(n, x.Rounds())
		}
		p.Text = strconv.Itoa(n)
	case TokenLeft:
		left, known := 0, false
		for _, x := range ts {
			if x.Node.Max > 0 {
				left, known = max(left, x.Node.Max-max(x.Rounds(), 1)), true
			}
		}
		p.Text = "some"
		if known {
			p.Text = strconv.Itoa(max(left, 0))
		}
	case TokenTools, TokenFiles, TokenSilence:
		l := v.Find.Live(ts)
		var a *Activity
		if l != nil && v.Logs != nil {
			a = v.Logs(l.Node.Key)
		}
		switch t.Kind {
		case TokenTools:
			n := 0
			if l != nil && l.Node.S != nil {
				n = l.Node.S.Tools
			}
			if a != nil {
				n = max(n, a.Calls)
			}
			p.Text = strconv.Itoa(n)
		case TokenFiles:
			n := 0
			if a != nil {
				n = len(a.Files)
			}
			p.Text = strconv.Itoa(n)
		default:
			if l == nil {
				p.Text = "none"
				break
			}
			started := progress.Started(l.Node)
			p.Text = Words(a.Quiet(v.Now, started))
			if a != nil && !a.Last.IsZero() {
				p.Since = a.Last
			} else {
				p.Since = started
			}
		}
	}
	return p
}

// Words is a duration in words: 45 s, 7 min 05 s, 12 min, 1 h 05 min.
func Words(d time.Duration) string {
	s := max(int64((d+time.Second/2)/time.Second), 0)
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s < 600:
		if s%60 == 0 {
			return fmt.Sprintf("%d min", s/60)
		}
		return fmt.Sprintf("%d min %02d s", s/60, s%60)
	case s < 3600:
		return fmt.Sprintf("%d min", (s+30)/60)
	}
	return fmt.Sprintf("%d h %02d min", s/3600, s/60%60)
}
