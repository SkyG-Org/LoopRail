// Package text cuts, folds and times the text looprail shows, the one way
// for every caller. Every function counts runes, never splits one, and
// marks a cut with the one ellipsis, "…": Clip for prose, ClipHard for a
// fixed width, ClipBytes for a byte bound, FirstLine, OneLine and Elapsed.
// Every caller cuts through it. It imports nothing of looprail.
package text

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Ellipsis ends a cut text.
const Ellipsis = "…"

// Clip cuts s to n characters, the ellipsis included, at a word when one
// ends past half of n, as looprail.json.clip does. It suits prose.
func Clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)[:max(n-1, 0)]
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] == ' ' {
			if float64(i) > float64(n)/2 {
				r = r[:i]
			}
			break
		}
	}
	return strings.TrimRight(string(r), " ,;:.") + Ellipsis
}

// ClipHard cuts s to exactly n characters, the ellipsis included, wherever
// the cut falls. It suits a fixed-width layout.
func ClipHard(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:max(n-1, 0)]) + Ellipsis
}

// ClipBytes keeps at most n bytes of s, cut before a rune that would
// straddle n, followed by tail(m), where m is how many bytes it left out.
// A nil tail adds the ellipsis alone.
func ClipBytes(s string, n int, tail func(m int) string) string {
	if len(s) <= n {
		return s
	}
	keep := max(n, 0)
	for keep > 0 && !utf8.RuneStart(s[keep]) {
		keep--
	}
	if tail == nil {
		return s[:keep] + Ellipsis
	}
	return s[:keep] + tail(len(s)-keep)
}

// CutBytes is the tail of ClipBytes that says how many bytes were cut.
func CutBytes(m int) string { return fmt.Sprintf("… (cut: %d more bytes)", m) }

// FirstLine is the first line of s that is not blank, without the spaces
// around it.
func FirstLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// OneLine is s on one line: its words joined by single spaces.
func OneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Elapsed says how long something ran as 1h02m, 3m07s or 12s, so every
// front says it the same way: from start until end, or until now while it
// has not ended. It is "-" when it has not started.
func Elapsed(start, end *time.Time, now time.Time) string {
	if start == nil {
		return "-"
	}
	to := now
	if end != nil {
		to = *end
	}
	d := max(to.Sub(*start), 0).Round(time.Second)
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}
