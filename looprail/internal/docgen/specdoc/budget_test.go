package specdoc

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The limits every generated page keeps outside fenced code, so a page
// reads in short pieces, and the lines of a whole page, fenced code and
// all, so no page needs to be let past the docs check. The rows of the
// index's table of pages are the one thing maxLines leaves out: it has a
// row per page, so it grows with every proposal.
const (
	maxCell     = 300 // characters in one table cell
	maxLine     = 600 // characters in one line that is not a table row
	maxSentence = 50  // words in one sentence
	maxLines    = 300 // lines in one page
)

func TestPagesKeepTheLimits(t *testing.T) {
	pages, err := Pages()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		text := string(p.Text)
		if p.Name == IndexName {
			if !strings.Contains(text, pageListHead) {
				t.Errorf("%s (page %s): no table of pages, whose rows the length leaves out", p.Path, p.Name)
			}
			text = withoutPageRows(text)
		}
		if e := overLength(text); e != "" {
			t.Errorf("%s (page %s): %s; split it, as a rule group is split in rules.Groups", p.Path, p.Name, e)
		}
		for _, e := range overLimits(string(p.Text)) {
			t.Errorf("%s: %s", p.Path, e)
		}
	}
}

func TestTheRowsOfThePageTableDoNotCount(t *testing.T) {
	body := strings.Repeat("a\n", maxLines-4)
	rows := strings.Repeat("| [P](#p) | `p` | `r/p` | A page. |\n", maxLines)
	if e := overLength(withoutPageRows(body + pageListHead + rows + "\nb\n")); e != "" {
		t.Errorf("a full page with a long table of pages: want no error, got %q", e)
	}
	if e := overLength(withoutPageRows(body + "a\na\na\n" + pageListHead + rows)); e == "" {
		t.Error("a page too long without its rows: want an error")
	}
	other := "| A | B |\n|---|---|\n" + strings.Repeat("| a | b |\n", maxLines)
	if got := withoutPageRows(other); got != other {
		t.Error("another table lost rows")
	}
}

// withoutPageRows is a page without the rows of its table of pages, the
// table pageList writes, which keeps its two lines of head.
func withoutPageRows(text string) string {
	i := strings.Index(text, pageListHead)
	if i < 0 {
		return text
	}
	i += len(pageListHead)
	end := i
	for end < len(text) && text[end] == '|' {
		n := strings.IndexByte(text[end:], '\n')
		if n < 0 {
			end = len(text)
			break
		}
		end += n + 1
	}
	return text[:i] + text[end:]
}

func TestOverLength(t *testing.T) {
	if e := overLength(strings.Repeat("a\n", maxLines)); e != "" {
		t.Errorf("a page of %d lines: want no error, got %q", maxLines, e)
	}
	if e := overLength(strings.Repeat("a\n", maxLines+1)); e != "301 lines, over 300" {
		t.Errorf("a page of %d lines: got %q", maxLines+1, e)
	}
}

// overLength says how far a page runs past maxLines, counting its lines
// as the docs check does, or is empty when it does not.
func overLength(text string) string {
	n := strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		n++
	}
	if n <= maxLines {
		return ""
	}
	return fmt.Sprintf("%d lines, over %d", n, maxLines)
}

func TestOverLimits(t *testing.T) {
	long := strings.Repeat("word ", 51)
	for _, tt := range []struct {
		name, text, want string
	}{
		{"a long cell", "| a | " + strings.Repeat("x", 301) + " |\n", "line 1: a table cell of 301 characters"},
		{"a long line", strings.Repeat("ab. ", 151) + "\n", "line 1: a line of 604 characters"},
		{"a long sentence", "Short. " + long + "end.\n", "line 1: a sentence of 52 words"},
		{"a long sentence in a cell", "| a | " + long + " |\n", "line 1: a sentence of 51 words"},
		{"fenced code", "```\n" + strings.Repeat("x", 700) + "\n```\n", ""},
	} {
		got := strings.Join(overLimits(tt.text), "; ")
		if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
			t.Errorf("%s: want %q, got %q", tt.name, tt.want, got)
		}
	}
}

// overLimits names each line of a Markdown text that breaks a limit.
func overLimits(text string) []string {
	var out []string
	fence := ""
	for i, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			continue
		}
		parts := []string{line}
		if strings.HasPrefix(trimmed, "|") {
			parts = cells(trimmed)
			for _, c := range parts {
				if n := len([]rune(c)); n > maxCell {
					out = append(out, fmt.Sprintf("line %d: a table cell of %d characters, over %d: %.60s…", i+1, n, maxCell, c))
				}
			}
		} else if n := len([]rune(line)); n > maxLine {
			out = append(out, fmt.Sprintf("line %d: a line of %d characters, over %d: %.60s…", i+1, n, maxLine, trimmed))
		}
		for _, part := range parts {
			for _, s := range sentences(part) {
				if n := words(s); n > maxSentence {
					out = append(out, fmt.Sprintf("line %d: a sentence of %d words, over %d: %.60s…", i+1, n, maxSentence, s))
				}
			}
		}
	}
	return out
}

// cells splits a table row on the pipes that are not escaped and not in
// inline code.
func cells(row string) []string {
	var out []string
	var b strings.Builder
	code := false
	for i := 0; i < len(row); i++ {
		switch c := row[i]; {
		case c == '\\' && i+1 < len(row):
			b.WriteByte(c)
			b.WriteByte(row[i+1])
			i++
		case c == '`':
			code = !code
			b.WriteByte(c)
		case c == '|' && !code:
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteByte(c)
		}
	}
	return append(out, strings.TrimSpace(b.String()))
}

// words counts the words of a sentence: the pieces between spaces that
// hold a letter or a digit, so a list marker or a dash is no word.
func words(s string) int {
	n := 0
	for _, f := range strings.Fields(s) {
		if wordRe.MatchString(f) {
			n++
		}
	}
	return n
}

var (
	sentenceEnd = regexp.MustCompile(`[.!?]\s+`)
	wordRe      = regexp.MustCompile(`[\pL\pN]`)
)

// sentences splits a piece of text where a sentence ends: a full stop, a
// question mark or an exclamation mark before a space.
func sentences(s string) []string {
	return sentenceEnd.Split(s, -1)
}
