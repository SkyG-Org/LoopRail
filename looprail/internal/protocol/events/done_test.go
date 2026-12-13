package events

import "testing"

func TestEndOf(t *testing.T) {
	zero, one, cancel := 0, 1, 130
	for _, c := range []struct {
		name string
		end  string
		exit *int
		want string
	}{
		{"passed", EndPassed, &zero, EndPassed},
		{"failed", EndFailed, &one, EndFailed},
		{"cancelled", EndCancelled, &cancel, EndCancelled},
		{"interrupted", EndInterrupted, &one, EndInterrupted},
		{"an end word before the exit", EndCancelled, nil, EndCancelled},
		{"no end and a nil exit", "", nil, ""},
		{"no end and exit 0", "", &zero, EndPassed},
		{"no end and a nonzero exit", "", &cancel, EndFailed},
		{"an unknown end", "gone", &one, EndFailed},
	} {
		if got := EndOf(c.end, c.exit); got != c.want {
			t.Errorf("%s: EndOf(%q, %v) = %q, want %q", c.name, c.end, c.exit, got, c.want)
		}
	}
}
