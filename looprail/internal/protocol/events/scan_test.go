package events

import (
	"bufio"
	"errors"
	"strings"
	"testing"
)

func TestNewScannerReadsALongLine(t *testing.T) {
	line := strings.Repeat("x", 1<<20)
	sc := NewScanner(strings.NewReader(line + "\nnext\n"))
	if !sc.Scan() || sc.Text() != line {
		t.Fatalf("first line: scanned %v, err %v", len(sc.Text()), sc.Err())
	}
	if !sc.Scan() || sc.Text() != "next" {
		t.Fatalf("second line = %q, err %v", sc.Text(), sc.Err())
	}
}

func TestNewScannerStopsOverTheCap(t *testing.T) {
	sc := NewScanner(strings.NewReader(strings.Repeat("x", MaxLineBytes+1) + "\n"))
	if sc.Scan() {
		t.Fatalf("scanned a line of %d bytes, over the cap", len(sc.Text()))
	}
	if !errors.Is(sc.Err(), bufio.ErrTooLong) {
		t.Fatalf("err = %v, want %v", sc.Err(), bufio.ErrTooLong)
	}
}
