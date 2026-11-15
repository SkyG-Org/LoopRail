package tmpl

import (
	"fmt"
	"regexp"
	"strings"
)

// Quote makes s one single-quoted shell word.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var flagWord = regexp.MustCompile(`^--?[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// place is where a reference sits in a command, worked out from the
// command's own text and never from the values put in it.
type place struct {
	err error
	// alone is set when a shell word starts at the reference.
	alone bool
	// flag is the plain flag word before the reference, with only blanks
	// between them, and flagAt is where it starts in the text before.
	flag   string
	flagAt int
}

type lexer struct {
	quote   byte
	heredoc bool
	// nested is set once the command opens a context the lexer does not
	// follow: $(, ${, $((, $', $", $[, a backtick or ((. Inside one the
	// shell quotes afresh, so no later reference can be checked.
	nested bool
	// comment is set once a # starts a word outside quotes. The shell
	// ignores quotes inside a comment, so no later reference can be checked.
	comment bool
	// continued is set by a backslash-newline outside single quotes. The
	// shell deletes it before reading the command, so the bytes on either
	// side join into tokens the lexer never saw.
	continued bool
	escape    bool
	dollar    bool
	inWord    bool
	// wordAt is where the current word starts in the segment, or -1 when it
	// started in an earlier one.
	wordAt int
	// last is the last whole word of the segment, and blankAfter is set
	// while only blanks follow it.
	last       [2]int
	blankAfter bool
}

func isBlank(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }

func isBoundary(c byte) bool { return isBlank(c) || strings.IndexByte(";|&<>()", c) >= 0 }

func (l *lexer) segment(s string) {
	l.wordAt, l.last, l.blankAfter = -1, [2]int{-1, -1}, false
	for i := 0; i < len(s); i++ {
		l.byte(s, i)
	}
}

func (l *lexer) byte(s string, i int) {
	c := s[i]
	if l.opensNested(s, i) {
		l.nested = true
	}
	l.dollar = false
	switch {
	case l.escape:
		l.escape = false
		if c == '\n' {
			l.continued = true
		}
		l.word(i)
	case l.quote == '\'':
		if c == '\'' {
			l.quote = 0
		}
	case l.quote != 0:
		switch c {
		case '\\':
			l.escape = true
		case l.quote:
			l.quote = 0
		}
	case isBoundary(c):
		if l.inWord {
			l.inWord, l.last, l.blankAfter = false, [2]int{l.wordAt, i}, true
		}
		if !isBlank(c) {
			l.blankAfter = false
		}
		if strings.HasPrefix(s[i:], "<<") && !strings.HasPrefix(s[i:], "<<<") && (i == 0 || s[i-1] != '<') {
			l.heredoc = true
		}
	default:
		if c == '#' && !l.inWord {
			l.comment = true
		}
		l.word(i)
		switch c {
		case '\\':
			l.escape = true
		case '\'', '"', '`':
			l.quote = c
		case '$':
			l.dollar = true
		}
	}
}

func (l *lexer) opensNested(s string, i int) bool {
	if l.escape || l.quote == '\'' {
		return false
	}
	next := byte(0)
	if i+1 < len(s) {
		next = s[i+1]
	}
	switch s[i] {
	case '`':
		return true
	case '$':
		return strings.IndexByte("({['\"", next) >= 0
	case '(':
		return l.quote == 0 && (next == '(' || i > 0 && s[i-1] == '(')
	}
	return false
}

func (l *lexer) word(i int) {
	if !l.inWord {
		l.inWord, l.wordAt = true, i
	}
}

func (l *lexer) at(before string) place {
	switch {
	case l.nested:
		return place{err: ruleShellNested.Err()}
	case l.continued:
		return place{err: ruleShellContinued.Err()}
	case l.comment:
		return place{err: ruleShellComment.Err()}
	case l.quote != 0:
		return place{err: ruleShellQuotes.Err()}
	case l.heredoc:
		return place{err: ruleShellHeredoc.Err()}
	case l.escape:
		return place{err: ruleShellBackslash.Err()}
	case l.dollar:
		return place{err: ruleShellDollar.Err()}
	}
	p := place{alone: !l.inWord}
	if p.alone && l.blankAfter && l.last[0] >= 0 {
		if w := before[l.last[0]:l.last[1]]; flagWord.MatchString(w) {
			p.flag, p.flagAt = w, l.last[0]
		}
	}
	return p
}

func (t Template) places() []place {
	var l lexer
	l.wordAt = -1
	out := make([]place, len(t))
	before := ""
	for i, s := range t {
		if s.Ref == nil {
			l.segment(s.Text)
			before = s.Text
			continue
		}
		out[i] = l.at(before)
		l.inWord, l.blankAfter, before = true, false, ""
	}
	return out
}

// CheckShell reports a reference that does not sit in the command as its
// own shell word: one inside the command's own quotes or a here-document,
// right after a backslash or a $, or anywhere after the command opens a
// command substitution, a ${...}, arithmetic, a backtick or a # comment. A reference may be glued to plain
// text, as in --title={{ x }} or {{ x }}/sub, because the quoted value
// stays part of that one word.
func (t Template) CheckShell() error {
	for i, p := range t.places() {
		if p.err != nil {
			return fmt.Errorf("{{ %s }} %w", t[i].Ref, p.err)
		}
	}
	return nil
}

// Shell renders the template as a shell command. Each reference becomes one
// quoted word. A list repeats the flag before it once per element, when the
// command's own text has a flag word there, and otherwise becomes one
// quoted word per element.
func (t Template) Shell(r Resolver) (string, error) {
	places := t.places()
	var b strings.Builder
	for i, s := range t {
		if s.Ref == nil {
			b.WriteString(s.Text)
			continue
		}
		p := places[i]
		if p.err != nil {
			return "", fmt.Errorf("{{ %s }} %w", s.Ref, p.err)
		}
		v, err := lookup(r, *s.Ref)
		if err != nil {
			return "", err
		}
		list, isList := v.([]any)
		if !isList {
			text, err := Text(v)
			if err != nil {
				return "", fmt.Errorf("%s: %w", s.Ref, err)
			}
			b.WriteString(Quote(text))
			continue
		}
		if !p.alone || i+1 < len(t) && (t[i+1].Ref != nil || !isBoundary(t[i+1].Text[0])) {
			return "", fmt.Errorf("%s is a list, so it must stand alone as a word", s.Ref)
		}
		words, err := listWords(s.Ref, list)
		if err != nil {
			return "", err
		}
		if p.flag == "" {
			b.WriteString(strings.Join(words, " "))
			continue
		}
		out := b.String()
		out = out[:len(out)-len(t[i-1].Text)+p.flagAt]
		for j, w := range words {
			if j > 0 {
				out += " "
			}
			out += p.flag + " " + w
		}
		b.Reset()
		b.WriteString(out)
	}
	return b.String(), nil
}

func listWords(ref *Ref, list []any) ([]string, error) {
	words := make([]string, len(list))
	for i, e := range list {
		text, err := Text(e)
		if err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", ref, i, err)
		}
		words[i] = Quote(text)
	}
	return words, nil
}
