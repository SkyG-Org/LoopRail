package text

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestClip(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"exactly10!", 10, "exactly10!"},
		{"the quick brown fox jumps over the lazy dog", 24, "the quick brown fox…"},
		{"abcdefghijklmnopqrstuvwxyz0123", 24, "abcdefghijklmnopqrstuvw…"},
		{"one two, three four", 11, "one two…"},
		{"a bcdefghijklmnop", 10, "a bcdefgh…"},
		{"ééééééééé", 5, "éééé…"},
		{"日本語 のテキストです", 8, "日本語 のテキ…"},
		{"日本語のテキストです", 4, "日本語…"},
		{"abc", 0, "…"},
	} {
		got := Clip(c.s, c.n)
		if got != c.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("Clip(%q, %d) = %q, not valid UTF-8", c.s, c.n, got)
		}
	}
}

func TestClipHard(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"exactly10!", 10, "exactly10!"},
		{"the quick brown fox", 10, "the quick…"},
		{"ab ", 2, "a…"},
		{"ééééé", 3, "éé…"},
		{"a日本語b", 3, "a日…"},
		{"🙂🙂🙂🙂", 2, "🙂…"},
		{"abc", 1, "…"},
	} {
		got := ClipHard(c.s, c.n)
		if got != c.want {
			t.Errorf("ClipHard(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
		if n := utf8.RuneCountInString(got); n > max(c.n, 1) {
			t.Errorf("ClipHard(%q, %d) has %d characters", c.s, c.n, n)
		}
	}
}

func TestClipBytes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		s    string
		n    int
		tail func(int) string
		want string
	}{
		{"short", 10, CutBytes, "short"},
		{"abcdef", 3, CutBytes, "abc… (cut: 3 more bytes)"},
		{"aé", 2, CutBytes, "a… (cut: 2 more bytes)"},
		{"aéb", 3, nil, "aé…"},
		{"日本", 4, nil, "日…"},
		{"日本", 2, CutBytes, "… (cut: 6 more bytes)"},
		{"abcdef", 3, func(m int) string { return CutBytes(m) + "\n" }, "abc… (cut: 3 more bytes)\n"},
	} {
		got := ClipBytes(c.s, c.n, c.tail)
		if got != c.want {
			t.Errorf("ClipBytes(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("ClipBytes(%q, %d) = %q, not valid UTF-8", c.s, c.n, got)
		}
	}
}

func TestFirstLine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ s, want string }{
		{"", ""},
		{"one", "one"},
		{"one\ntwo", "one"},
		{"\n\n  one  \ntwo", "one"},
		{"  \t\n\r\none\r\ntwo", "one"},
		{" \n \n", ""},
		{"é日本\nb", "é日本"},
	} {
		if got := FirstLine(c.s); got != c.want {
			t.Errorf("FirstLine(%q) = %q, want %q", c.s, got, c.want)
		}
	}
}

func TestOneLine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ s, want string }{
		{"", ""},
		{"one", "one"},
		{"\n  one\ttwo\n\nthree  ", "one two three"},
		{"é\n日本", "é 日本"},
	} {
		if got := OneLine(c.s); got != c.want {
			t.Errorf("OneLine(%q) = %q, want %q", c.s, got, c.want)
		}
	}
}

func TestElapsed(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	at := func(d time.Duration) *time.Time { e := start.Add(d); return &e }
	for _, c := range []struct {
		start, end *time.Time
		now        time.Time
		want       string
	}{
		{nil, nil, start, "-"},
		{&start, at(12 * time.Second), time.Time{}, "12s"},
		{&start, at(400 * time.Millisecond), time.Time{}, "0s"},
		{&start, at(3*time.Minute + 5*time.Second), time.Time{}, "3m05s"},
		{&start, at(time.Hour + 2*time.Minute + 30*time.Second), time.Time{}, "1h02m"},
		{&start, nil, start.Add(42 * time.Second), "42s"},
		{&start, at(-time.Minute), time.Time{}, "0s"},
	} {
		if got := Elapsed(c.start, c.end, c.now); got != c.want {
			t.Errorf("Elapsed(%v, %v, %v) = %q, want %q", c.start, c.end, c.now, got, c.want)
		}
	}
}

func TestImportsNoLooprailPackage(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasPrefix(path, "github.com/SkyG-Org/Looprail/") {
				t.Errorf("%s imports %s", f, path)
			}
		}
	}
}
