package events

import (
	"bufio"
	"io"
)

// MaxLineBytes is the longest line of the --std protocol every reader
// accepts.
const MaxLineBytes = 16 << 20

// NewScanner reads r one protocol line at a time, up to MaxLineBytes a line.
func NewScanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), MaxLineBytes)
	return sc
}
