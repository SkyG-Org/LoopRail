package gen

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// keys checks the report's own keys, beside its body: title, why, lens,
// focus, names and marks.
func (c *checker) keys(r *Report, top map[string]json.RawMessage, run *model.Run) {
	if t, ok := c.oneLine(top["title"], "title", MaxTitle); ok {
		r.Title = c.unnamed(t, run)
		c.stale("the title", r.Title)
	}
	if r.Title == "" {
		c.warn("the report has no title: the page heads it with the run's own title. A title says the state of play as an outcome, at most %d characters", MaxTitle)
	}
	if w, ok := c.oneLine(top["why"], "why", MaxWhy); ok {
		r.Why = w
		c.stale("why", w)
	}
	if raw := top["lens"]; raw != nil {
		var lens string
		json.Unmarshal(raw, &lens)
		if slices.Contains(Lenses, lens) {
			r.Lens = lens
		} else {
			c.drop("lens: %q is none of %s; the page picks one by its rule", lens, strings.Join(Lenses, ", "))
		}
	}
	if focus := c.ref(top["focus"], "focus"); focus != "" {
		switch {
		case !c.shape.part(focus):
			c.drop("focus: %s is no step, item, round or request of this run; the page picks what to open on", focus)
		case r.Lens != "" && !c.shape.fits(r.Lens, focus):
			c.drop("focus: %s does not fit the lens %s (%s); the page picks what to open on", focus, r.Lens, lensFocus[r.Lens])
		default:
			r.Focus = focus
		}
	}
	r.Names = c.names(top["names"])
	r.Marks = c.marks(top["marks"])
}

// lensFocus says what each lens takes as its focus.
var lensFocus = map[string]string{
	LensFlow:      "a step or an item",
	LensItems:     "a step with for_each, or an item of one",
	LensTime:      "a step",
	LensAttention: "a request, a step or an item",
}

// oneLine is the text at on one line, dropped when it holds a web address.
func (c *checker) oneLine(raw json.RawMessage, at string, most int) (string, bool) {
	s, ok := c.text(raw, at, most)
	if !ok {
		return "", false
	}
	if address(s) {
		c.drop("%s: it holds a web address, which a report shows only as a fact's value from the run", at)
		return "", false
	}
	return strings.Join(strings.Fields(s), " "), true
}

// unnamed is the title t, refused while it opens with the looprail's name
// or the run's title, and else with that name taken off.
func (c *checker) unnamed(t string, run *model.Run) string {
	var names []string
	if run.Design != nil {
		names = append(names, run.Design.Looprail)
	}
	names = append(names, run.Title)
	for _, name := range names {
		name = strings.TrimSpace(name)
		after, ok := opensWith(t, name)
		if utf8.RuneCountInString(name) < 3 || !ok {
			continue
		}
		if c.refuse {
			c.refused("title: it opens with %q, the looprail's name or the run's title, which the page shows already: headline the state of play as an outcome", name)
			return t
		}
		rest := strings.TrimLeftFunc(after, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(":-–—,.;·|", r) })
		if rest == "" {
			return t
		}
		c.warn("title: it opened with %q, the looprail's name or the run's title, which was taken off", name)
		first, size := utf8.DecodeRuneInString(rest)
		return string(unicode.ToUpper(first)) + rest[size:]
	}
	return t
}

// opensWith says t opens with the whole of name, in any case, and gives
// what follows it. The name must end at a word's end: "release" opens
// "release: two wait" but not "Releases wait".
func opensWith(t, name string) (string, bool) {
	n := utf8.RuneCountInString(name)
	end := 0
	for i := range t {
		if n == 0 {
			break
		}
		n--
		_, size := utf8.DecodeRuneInString(t[i:])
		end = i + size
	}
	if n > 0 || !strings.EqualFold(t[:end], name) {
		return "", false
	}
	rest := t[end:]
	if next, _ := utf8.DecodeRuneInString(rest); rest != "" && word(next) {
		if last, _ := utf8.DecodeLastRuneInString(name); word(last) {
			return "", false
		}
	}
	return rest, true
}

// word says r is part of a word.
func word(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// part says ref names a step, an item, a round or an open request.
func (s *shape) part(ref string) bool {
	if id, ok := strings.CutPrefix(ref, RefRequest); ok {
		return s.requests[id]
	}
	if strings.Contains(ref, ":") {
		return false
	}
	_, ok := s.design(ref)
	return ok
}

// fits says ref is a focus the lens opens on, as lensFocus says.
func (s *shape) fits(lens, ref string) bool {
	request := strings.HasPrefix(ref, RefRequest)
	r, _ := parseStep(ref)
	switch lens {
	case LensAttention:
		return true
	case LensFlow:
		return !request
	case LensTime:
		return !request && r.segs[len(r.segs)-1].item < 0
	case LensItems:
		if request {
			return false
		}
		key := ""
		for _, sg := range r.segs {
			key = join(key, sg.name)
			if d, ok := s.designs[key]; ok && d.ForEach != "" {
				return true
			}
		}
	}
	return false
}

// names checks the labels of names.
func (c *checker) names(raw json.RawMessage) []Name {
	if raw == nil {
		return nil
	}
	var list []struct {
		Ref   json.RawMessage `json:"ref"`
		Label json.RawMessage `json:"label"`
	}
	if json.Unmarshal(raw, &list) != nil {
		c.drop("names: a list of {ref, label}")
		return nil
	}
	var out []Name
	for i, n := range list {
		at := fmt.Sprintf("names[%d]", i)
		if i >= MaxNames {
			c.drop("%s and what follows: a report has at most %d names", at, MaxNames)
			break
		}
		ref := c.ref(n.Ref, at+".ref")
		label, ok := c.oneLine(n.Label, at+".label", MaxNameLabel)
		switch {
		case !ok || ref == "":
			c.drop("%s: a name needs a ref and a label", at)
			continue
		case strings.Contains(ref, ":") || strings.Contains(ref, "@") || !c.shape.part(ref):
			c.drop("%s: %s is no step or item of this run", at, ref)
			continue
		case slices.ContainsFunc(out, func(x Name) bool { return x.Ref == ref }):
			c.drop("%s: %s is named already", at, ref)
			continue
		}
		c.stale(at+".label", label)
		out = append(out, Name{Ref: ref, Label: label})
	}
	return out
}

// marks checks the stickers of marks.
func (c *checker) marks(raw json.RawMessage) []Mark {
	if raw == nil {
		return nil
	}
	var list []struct {
		Ref json.RawMessage `json:"ref"`
		Tag json.RawMessage `json:"tag"`
		Why json.RawMessage `json:"why"`
	}
	if json.Unmarshal(raw, &list) != nil {
		c.drop("marks: a list of {ref, tag, why}")
		return nil
	}
	var out []Mark
	for i, m := range list {
		at := fmt.Sprintf("marks[%d]", i)
		if i >= MaxMarks {
			c.drop("%s and what follows: a report has at most %d marks", at, MaxMarks)
			break
		}
		ref := c.ref(m.Ref, at+".ref")
		if !c.shape.part(ref) {
			c.drop("%s: %q is no step, item, round or request of this run", at, ref)
			continue
		}
		var tag string
		json.Unmarshal(m.Tag, &tag)
		if !slices.Contains(Tags, tag) {
			c.drop("%s.tag: %q is none of %s; watch is used", at, tag, strings.Join(Tags, ", "))
			tag = TagWatch
		}
		why, _ := c.oneLine(m.Why, at+".why", MaxMarkWhy)
		c.stale(at+".why", why)
		out = append(out, Mark{Ref: ref, Tag: tag, Why: why})
	}
	return out
}

// The patterns lint warns of.
var (
	sentenceEnd = regexp.MustCompile(`[.!?]+(\s+|$)`)
	narration   = regexp.MustCompile(`(?i)\b(then|after that|afterwards|follows|followed by|once\b[^.!?]{0,60}?\b(has|have|is|are))\b`)
	idPattern   = regexp.MustCompile(`#\d+|\b[0-9a-fA-F]{7,40}\b`)
	wordChars   = regexp.MustCompile(`[\p{L}\p{N}]+`)
)

// lint warns of what reads as a narration or a list, never refusing: more
// than one sentence in why, a sequence of step names, words that tell what
// happened in order, a why or a mark that says the title or a step's
// description again, ids with no gloss, over 50 words in all, and a report
// that says what the last one said.
func (c *checker) lint(r Report, run *model.Run, last *Report) {
	if n := len(sentences(r.Why)); n > 1 {
		c.warn("why has %d sentences (%s): keep one, only what no picture shows", n, quoted(sentences(r.Why)))
	}
	if names := c.stepNames(r.Why); len(names) >= WhySteps {
		c.warn("why names the steps %s: the page draws the steps and their order, so say why rather than what runs", quoted(names))
	}
	texts := map[string]string{"the title": r.Title, "why": r.Why}
	for i, m := range r.Marks {
		texts[fmt.Sprintf("marks[%d].why", i)] = m.Why
	}
	for _, at := range slices.Sorted(maps.Keys(texts)) {
		if m := narration.FindString(texts[at]); m != "" {
			c.warn("%s narrates (%q): the page draws what ran and what comes next, so say why the run is where it is instead", at, m)
		}
	}
	descs := []string{}
	if run.Design != nil {
		descs = append(descs, run.Design.Description)
	}
	if d, ok := c.shape.design(r.Focus); ok {
		descs = append(descs, d.Description)
	}
	if r.Why != "" && (repeats(r.Why, r.Title) || slices.ContainsFunc(descs, func(d string) bool { return repeats(r.Why, d) })) {
		c.warn("why says the title or a description again (%q): say only what neither says", r.Why)
	}
	for i, m := range r.Marks {
		d, _ := c.shape.design(m.Ref)
		if m.Why != "" && (repeats(m.Why, r.Title) || repeats(m.Why, d.Description)) {
			c.warn("marks[%d].why says the title or the step's description again (%q): say what a person should see there", i, m.Why)
		}
	}
	all := []string{r.Title, r.Why}
	for _, m := range r.Marks {
		all = append(all, m.Why)
	}
	for _, n := range r.Names {
		all = append(all, n.Label)
	}
	if ids := bareIDs(all); len(ids) > 2 {
		c.warn("the report holds %d ids with no gloss (%s): say what each is in a word or two, as \"#123 (the parser fix)\", or leave them out", len(ids), quoted(ids))
	}
	if n := len(strings.Fields(strings.Join(all, " "))); n > 50 {
		c.warn("the report has %d words, over 50: a headline, one sentence and a few short stickers say enough", n)
	}
	if last != nil && r.Same(*last) {
		c.warn("it says what your last report said: when it is still true, post nothing and end the turn with the one word unchanged")
	}
}

// sentences are the sentences of s.
func sentences(s string) []string {
	var out []string
	rest := strings.TrimSpace(s)
	for rest != "" {
		loc := sentenceEnd.FindStringIndex(rest)
		if loc == nil {
			out = append(out, rest)
			break
		}
		out = append(out, strings.TrimSpace(rest[:loc[1]]))
		rest = strings.TrimSpace(rest[loc[1]:])
	}
	return out
}

// stepNames are the step names of the looprail s names most of, as whole
// words; one looprail's only.
func (c *checker) stepNames(s string) []string {
	if s == "" {
		return nil
	}
	var best []string
	for _, key := range slices.Sorted(maps.Keys(c.shape.kids)) {
		var found []string
		for _, name := range c.shape.kids[key] {
			if utf8.RuneCountInString(name) < 3 {
				continue
			}
			if regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}_-])` + regexp.QuoteMeta(name) + `($|[^\p{L}\p{N}_-])`).MatchString(s) {
				found = append(found, name)
			}
		}
		if len(found) > len(best) {
			best = found
		}
	}
	return best
}

// stop are the words repeats leaves out.
var stop = map[string]bool{"the": true, "and": true, "for": true, "with": true, "that": true, "this": true, "its": true, "are": true, "was": true, "from": true, "into": true, "each": true, "one": true, "has": true, "have": true}

// repeats says a says b again: one holds the other, or nearly every word of
// the shorter, three at least, is in the longer.
func repeats(a, b string) bool {
	wa, wb := contentWords(a), contentWords(b)
	if len(wa) == 0 || len(wb) == 0 {
		return false
	}
	na, nb := strings.Join(wa, " "), strings.Join(wb, " ")
	if strings.Contains(na, nb) || strings.Contains(nb, na) {
		return min(len(wa), len(wb)) >= 2
	}
	short, long := wa, wb
	if len(short) > len(long) {
		short, long = long, short
	}
	if len(short) < 3 {
		return false
	}
	in := 0
	for _, w := range short {
		if slices.Contains(long, w) {
			in++
		}
	}
	return in*5 >= len(short)*4
}

func contentWords(s string) []string {
	var out []string
	for _, w := range wordChars.FindAllString(strings.ToLower(s), -1) {
		if utf8.RuneCountInString(w) >= 3 && !stop[w] {
			out = append(out, w)
		}
	}
	return out
}

// bareIDs are the ids in texts, an issue's #123 or a long hex such as a
// commit's, that no gloss in brackets follows.
func bareIDs(texts []string) []string {
	var out []string
	for _, s := range texts {
		for _, loc := range idPattern.FindAllStringIndex(s, -1) {
			id := s[loc[0]:loc[1]]
			if !strings.HasPrefix(id, "#") && !hexID(id) {
				continue
			}
			if strings.HasPrefix(strings.TrimLeft(s[loc[1]:], " "), "(") {
				continue
			}
			out = append(out, id)
		}
	}
	return out
}

// hexID says a run of hex digits is an id rather than a word or a number:
// it holds a digit and a letter.
func hexID(s string) bool {
	return strings.ContainsAny(s, "0123456789") && strings.ContainsFunc(s, unicode.IsLetter)
}

func quoted(list []string) string {
	q := make([]string, len(list))
	for i, s := range list {
		q[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(q, ", ")
}
