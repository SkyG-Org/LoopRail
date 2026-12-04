package optools

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// The caps on every result: a tool returns a page and says how to get the
// next, never a whole file.
const (
	// MaxLines is the most lines one call returns.
	MaxLines = 500
	// defaultLines is how many lines a call returns when it names no max.
	defaultLines = 200
	// maxLineBytes is the most of one line a page holds.
	maxLineBytes = 4000
	// maxPageBytes is the most JSON the items of one page hold, over all of
	// them: its lines, or the entries of a list. It leaves 4 KB under
	// maxResultBytes for the result's other fields.
	maxPageBytes = 60 << 10
	// maxItems is the most entries, such as steps, events or files, a list
	// returns, and defaultItems how many when the call names no limit.
	maxItems     = 200
	defaultItems = 50
	// maxValueBytes is the most of one JSON value, such as an input or an
	// output, a result holds.
	maxValueBytes = 16 << 10
	// maxTextBytes is the most of a free text, such as an error or a
	// summary, a result holds.
	maxTextBytes = 16 << 10
)

// Line is one numbered line of a page.
type Line struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

// Lines is a page of numbered lines. Next is the from of the page after it,
// 0 when this one reaches the end, and Total how many lines there are.
type Lines struct {
	Lines []Line `json:"lines"`
	Total int    `json:"total"`
	Next  int    `json:"next,omitempty"`
	// More says how to get the next page, empty on the last.
	More string `json:"more,omitempty"`
}

// window is the lines a call asks for: from, 1-based, and at most max of
// them, each kept within MaxLines.
func window(from, max int) (int, int, error) {
	if from < 0 || max < 0 {
		return 0, 0, fmt.Errorf("from and max are counted from 1")
	}
	if from == 0 {
		from = 1
	}
	if max == 0 {
		max = defaultLines
	}
	if max > MaxLines {
		return 0, 0, fmt.Errorf("max is at most %d lines a call", MaxLines)
	}
	return from, max, nil
}

// pageLines is the page of all, numbered from 1, that from and max ask
// for, cut short to keep within maxPageBytes.
func pageLines(all []string, from, max int, call string) (Lines, error) {
	from, max, err := window(from, max)
	if err != nil {
		return Lines{}, err
	}
	page := Lines{Lines: []Line{}, Total: len(all)}
	var size pageSize
	n := from
	for ; n <= len(all) && n < from+max; n++ {
		line := Line{N: n, Text: cut(all[n-1], maxLineBytes)}
		if !size.fits(line) {
			break
		}
		page.Lines = append(page.Lines, line)
	}
	if n <= len(all) {
		page.Next = n
		page.More = fmt.Sprintf("call %s again with from = %d for the next lines", call, n)
	}
	return page, nil
}

// jsonSize is the length of v as JSON, as the server sends it.
func jsonSize(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return len(b)
}

// pageSize counts the JSON of the items put on a page so far.
type pageSize struct {
	bytes, items int
}

// fits says v, as JSON, fits on the page beside the items already on it,
// within maxPageBytes, and counts it when it does. The first item always
// fits: the cap on the whole result cuts it when it alone is too large.
func (p *pageSize) fits(v any) bool {
	n := jsonSize(v) + 1
	if p.items > 0 && p.bytes+n > maxPageBytes {
		return false
	}
	p.bytes += n
	p.items++
	return true
}

// pageItems is the part of list that offset and limit ask for, each item as
// view gives it, cut short to keep within maxPageBytes. next is the offset
// of the part after it, 0 at the end, and more says how to get it, with
// call and what naming the tool and its items.
func pageItems[T, V any](list []T, offset, limit int, call, what string, view func(i int, t T) V) (page []V, next int, more string, err error) {
	start, end, _, err := items(len(list), offset, limit)
	if err != nil {
		return nil, 0, "", err
	}
	page = []V{}
	var size pageSize
	i := start
	for ; i < end; i++ {
		v := view(i, list[i])
		if !size.fits(v) {
			break
		}
		page = append(page, v)
	}
	if i < len(list) {
		next, more = i, fmt.Sprintf("call %s again with offset = %d for the next %s", call, i, what)
	}
	return page, next, more, nil
}

// cut keeps the first n bytes of s, on a rune boundary, and says how much
// it left out.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	keep := n
	for keep > 0 && !utf8.RuneStart(s[keep]) {
		keep--
	}
	return fmt.Sprintf("%s… (cut: %d more bytes)", s[:keep], len(s)-keep)
}

// capValue is v as JSON when it fits in maxValueBytes, and otherwise the
// start of its JSON text, marked as cut.
func capValue(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("(not JSON: %v)", err)
	}
	if len(b) <= maxValueBytes {
		return json.RawMessage(b)
	}
	return cut(string(b), maxValueBytes)
}

// items is the part of a list that offset and limit ask for, and the offset
// of the next part, 0 at the end.
func items(n, offset, limit int) (int, int, int, error) {
	if offset < 0 || limit < 0 {
		return 0, 0, 0, fmt.Errorf("offset and limit are not negative")
	}
	if limit == 0 {
		limit = defaultItems
	}
	if limit > maxItems {
		return 0, 0, 0, fmt.Errorf("limit is at most %d", maxItems)
	}
	start := min(offset, n)
	end := min(start+limit, n)
	next := 0
	if end < n {
		next = end
	}
	return start, end, next, nil
}

// splitLines splits a file's text into its lines, with no empty last one
// for the final newline.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}
