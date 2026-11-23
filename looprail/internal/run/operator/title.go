package operator

import (
	"errors"
	"os"
	"strings"
	"unicode"
)

// TitleLimit caps a run's title, in characters.
const TitleLimit = 80

// printable is s with its control characters, such as a terminal's escape
// codes, dropped, and each tab and line break made a space.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// CleanTitle is s as a title: its control characters dropped, folded onto
// one line, trimmed, and cut to TitleLimit characters. A title comes from
// the run's inputs, which may not be trusted, and the terminal fronts print
// it.
func CleanTitle(s string) string {
	s = oneLine(printable(s))
	if r := []rune(s); len(r) > TitleLimit {
		s = strings.TrimSpace(string(r[:TitleLimit]))
	}
	return s
}

// WriteTitle writes title.txt, replacing an earlier one, and returns the
// title as written: with no control characters, its secrets hidden, on
// one line and cut to TitleLimit characters. The control characters go
// first, so none can split a secret from being hidden, and the secrets are
// hidden before the cut, so it never leaves part of one.
func (f *Folder) WriteTitle(title string) (string, error) {
	title = CleanTitle(f.hidden(oneLine(printable(title))))
	if title == "" {
		return "", errors.New("a title needs text")
	}
	if err := os.MkdirAll(f.root, 0o755); err != nil {
		return "", err
	}
	if err := writeAtomic(f.TitlePath(), []byte(title+"\n")); err != nil {
		return "", err
	}
	return title, nil
}

// Title reads title.txt, "" when the operator set no title.
func (f *Folder) Title() (string, error) {
	b, err := os.ReadFile(f.TitlePath())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return CleanTitle(string(b)), nil
}
