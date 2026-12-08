package render

import (
	"strings"
	"testing"
)

// A bounded value that cuts a secret's key past the words that name it a
// secret still masks its value, so the viewer never shows it.
func TestABoundedValueMasksASecretWhoseKeyItCuts(t *testing.T) {
	key := "GOOGLE_APPLICATION_CREDENTIALS_PRIVATE_KEY"
	got := cutValue(map[string]any{key: "hunter2-hunter2", "note": map[string]any{key: map[string]any{"pem": "hunter2"}}}, 3, 40, 3)
	if s := compactJSON(got); strings.Contains(s, "hunter2") {
		t.Errorf("the cut key's value shows: %s", s)
	}
}

// A value too long for the viewer whole is cut until it fits ValueMost,
// one level open; a long string is cut to ValueText; and a chip's line is
// at most ValueLine characters.
func TestTheViewerGetsABoundedValue(t *testing.T) {
	var big []any
	for i := range 3000 {
		big = append(big, map[string]any{"n": float64(i), "s": strings.Repeat("y", 30)})
	}
	h := string(Value(big, ValueOpts{Name: "big"}))
	if !strings.Contains(h, `data-open="1"`) || len(h) > 3*ValueMost {
		t.Errorf("a long value's chip is %d bytes, open %v", len(h), strings.Contains(h, `data-open="1"`))
	}
	if got := viewed(strings.Repeat("word ", 2000)); len([]rune(got)) > ValueText+2 {
		t.Errorf("a long string gives the viewer %d characters", len([]rune(got)))
	}
	if line := ValueLineOf(strings.Repeat("x", 300), "", nil); len([]rune(line)) > ValueLine {
		t.Errorf("a line is %d characters", len([]rune(line)))
	}
}
