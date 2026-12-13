package kinds

import (
	"bufio"
	"io"
)

// maxPipeLine is the longest line a tool pipe or a step's output file may
// hold.
const maxPipeLine = 16 << 20

func newPipeScanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, maxPipeLine)
	return sc
}
