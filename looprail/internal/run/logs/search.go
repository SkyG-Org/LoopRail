package logs

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// CountCap is the most matches Search counts.
const CountCap = 10000

// ErrCursor is what Search fails with when a query names a cursor that is
// no record's ID, or more than one cursor.
var ErrCursor = errors.New("logs: bad cursor")

// OneOf picks the values in Values, or with Not every value but those. No
// Values picks every value.
type OneOf struct {
	Values []string
	Not    bool
}

func (o OneOf) has(v string) bool {
	return len(o.Values) == 0 || slices.Contains(o.Values, v) != o.Not
}

// Filter picks records. An empty field matches every record.
type Filter struct {
	// Text is found in the record's text, whatever its case.
	Text string
	// Step is the record's step, or a step it lies within, as checks
	// within checks[1]/probe. A step with its loops, as checks@2[1]/probe,
	// picks by the record's LoopPath, so only that loop's records.
	Step   string
	Item   *int
	Loop   *int
	Source OneOf
	Kind   OneOf
}

// within says the step name lies within step, or is it.
func within(name, step string) bool {
	return name != "" && (name == step || strings.HasPrefix(name, step+"/") || strings.HasPrefix(name, step+"["))
}

// Match reports whether the filter picks r.
func (f Filter) Match(r Record) bool {
	if !f.Source.has(r.Source) || !f.Kind.has(r.Kind) {
		return false
	}
	if f.Loop != nil && r.Loop != *f.Loop || f.Item != nil && (r.Item == nil || *r.Item != *f.Item) {
		return false
	}
	if f.Step != "" && !within(r.Step, f.Step) && !within(r.LoopPath, f.Step) {
		return false
	}
	return f.Text == "" || strings.Contains(strings.ToLower(r.Text), strings.ToLower(f.Text))
}

// Query is what Search reads.
type Query struct {
	Filter Filter
	// At most one of Before, After and Around is the ID of a record: the
	// page is the matches older than it, the matches just newer than it, or
	// the matches around it, the record among them when it matches. With
	// none the page is the newest matches.
	Before, After, Around string
	// Limit is the most records a page holds, every match for 0.
	Limit int
	// Count asks for the count of every match in the run folder.
	Count bool
}

// Page is one page of Search. Its records are newest first. Before is the
// ID of its oldest record when a match is older, and After the ID of its
// newest when a match is newer, "" otherwise. With Query.Count, Count is
// how many records match in the run folder, at most CountCap, and Capped
// says more do.
type Page struct {
	Records []Record
	Before  string
	After   string
	Count   int
	Capped  bool
}

type seek int

const (
	seekNewest seek = iota
	seekBefore
	seekAfter
	seekAround
)

// Check is the error Search would give for q's cursors, nil when they are
// fine.
func (q Query) Check() error {
	_, _, err := q.seek()
	return err
}

func (q Query) seek() (seek, key, error) {
	mode, name, id := seekNewest, "", ""
	for _, c := range []struct {
		mode seek
		name string
		id   string
	}{{seekBefore, "before", q.Before}, {seekAfter, "after", q.After}, {seekAround, "around", q.Around}} {
		if c.id == "" {
			continue
		}
		if id != "" {
			return 0, key{}, fmt.Errorf("%w: give only one of before, after and around", ErrCursor)
		}
		mode, name, id = c.mode, c.name, c.id
	}
	if id == "" {
		return seekNewest, key{}, nil
	}
	k, err := decodeID(id)
	if err != nil {
		return 0, key{}, fmt.Errorf("%w: %s is not a record id", ErrCursor, name)
	}
	return mode, k, nil
}

// Search is a page of the records of the run folder dir that q's filter
// matches, as q asks for. Every way of asking reads the records in one
// order, so pages from Before and After walk the matches with no gap and
// no repeat. It reads as Tail does.
func Search(dir string, q Query, opts ...ReadOption) (Page, error) {
	mode, from, err := q.seek()
	if err != nil {
		return Page{}, err
	}
	o := readOptions(opts)
	m, err := newest(dir, o)
	if err != nil {
		return Page{}, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = math.MaxInt - 1
	}
	full := func(older int) bool {
		if mode == seekAfter {
			return older > 0
		}
		return older > limit
	}
	var page Page
	var newer, older []Record
	newerSeen, counting := 0, q.Count
	for {
		e, ok, err := m.next()
		if err != nil {
			return Page{}, err
		}
		if !ok {
			break
		}
		r := e.record()
		if !q.Filter.Match(r) {
			continue
		}
		if counting && page.Count == o.countCap {
			page.Capped, counting = true, false
		} else if counting {
			page.Count++
		}
		switch {
		case isNewer(mode, e.key(), from):
			newerSeen++
			if mode == seekAfter || mode == seekAround {
				newer = append(newer, r)
				if len(newer) > limit+1 {
					newer = newer[1:]
				}
			}
		case !full(len(older)):
			older = append(older, r)
		}
		if full(len(older)) && !counting {
			break
		}
	}
	var nNew, nOld int
	switch mode {
	case seekNewest, seekBefore:
		nOld = min(len(older), limit)
	case seekAfter:
		nNew = min(len(newer), limit)
	case seekAround:
		nNew = min(len(newer), max(limit/2, limit-len(older)))
		nOld = min(len(older), limit-nNew)
	}
	page.Records = slices.Concat(newer[len(newer)-nNew:], older[:nOld])
	if n := len(page.Records); n > 0 {
		if newerSeen > nNew {
			page.After = ID(page.Records[0])
		}
		if len(older) > nOld {
			page.Before = ID(page.Records[n-1])
		}
	}
	return page, nil
}

// isNewer reports whether k lies on the newer side of the cursor from.
// Before leaves its record on the newer side, after and around on the
// older.
func isNewer(mode seek, k, from key) bool {
	switch mode {
	case seekBefore:
		return k.compare(from) >= 0
	case seekAfter, seekAround:
		return k.compare(from) > 0
	}
	return false
}

// key is what orders the records of a run and what an ID holds: the time,
// the seq and the step, prefixed. A run folder's records rise in it, as
// its time never falls and its seq rises.
type key struct {
	At   time.Time `json:"at"`
	Seq  uint64    `json:"seq"`
	Step string    `json:"step"`
}

func keyOf(r Record) key {
	return key{At: r.At.UTC(), Seq: r.Seq, Step: r.Step}
}

func (k key) compare(o key) int {
	if c := k.At.Compare(o.At); c != 0 {
		return c
	}
	if c := cmp.Compare(k.Seq, o.Seq); c != 0 {
		return c
	}
	return strings.Compare(k.Step, o.Step)
}

// ID names r, a record as a reader gives it, with its step prefixed. A
// record has the same ID whichever reader or observer hands it over, and
// no two records of a run share one: the loops of a looprail step each
// have their own run folder, whose seq starts again, but at a later time.
func ID(r Record) string {
	b, _ := json.Marshal(keyOf(r))
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeID(s string) (key, error) {
	var k key
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &k)
	}
	return k, err
}
