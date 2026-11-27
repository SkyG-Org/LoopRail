package spec

import (
	"strings"
	"testing"
	"time"
)

const attemptsTop = "[metadata]\nspec_version = \"0.1.3\"\nname = \"x\"\n"

func TestAStepWithoutAttemptFieldsRunsOnceWithNoLimit(t *testing.T) {
	f, err := parse(t, attemptsTop+shellStep)
	if err != nil {
		t.Fatal(err)
	}
	s := f.Step("s")
	if s.TimeLimit() != 0 || s.Attempts() != 1 || s.RetryPause() != 0 {
		t.Errorf("timeout %v, attempts %d, pause %v; want none, 1, none", s.TimeLimit(), s.Attempts(), s.RetryPause())
	}
}

func TestAttemptFieldsReadTheSameFromTOMLAndJSON(t *testing.T) {
	text := attemptsTop + shellStep + "timeout = \"1m30s\"\nretries = 4\nretry_delay = \"250ms\"\n" +
		"\n[[step.call]]\nkind = \"api\"\ndescription = \"Calls.\"\nurl = \"https://example.com\"\ntimeout = \"20s\"\nretries = 100\n"
	fromTOML, err := parse(t, text)
	if err != nil {
		t.Fatal(err)
	}
	fromJSON, err := Parse(toJSON(t, text), Source{Dir: t.TempDir(), JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []*File{fromTOML, fromJSON} {
		s, call := f.Step("s"), f.Step("call")
		if s.TimeLimit() != 90*time.Second || s.Attempts() != 5 || s.RetryPause() != 250*time.Millisecond {
			t.Errorf("shell: timeout %v, attempts %d, pause %v", s.TimeLimit(), s.Attempts(), s.RetryPause())
		}
		if call.TimeLimit() != 20*time.Second || call.Attempts() != 101 || call.RetryPause() != 0 {
			t.Errorf("api: timeout %v, attempts %d, pause %v", call.TimeLimit(), call.Attempts(), call.RetryPause())
		}
	}
}

func TestAttemptFieldsOnlyLoadOnTheirKinds(t *testing.T) {
	human := "\n[[step.h]]\nkind = \"human\"\ndescription = \"Asks.\"\nask = \"Ok?\"\n"
	for _, tt := range []struct{ name, text, want string }{
		{"timeout on a human step", human + "timeout = \"1m\"\n", "step.h.timeout: a human step has no timeout"},
		{"retry_delay on a human step", human + "retry_delay = \"1s\"\n", "step.h.retry_delay: a human step has no retry_delay"},
		{"negative timeout", shellStep + "timeout = \"-1s\"\n", `step.s.timeout: "-1s" is not a duration above zero`},
		{"unlimited timeout", shellStep + "timeout = \"unlimited\"\n", `step.s.timeout: "unlimited" is not a duration above zero`},
		{"zero delay", shellStep + "retries = 1\nretry_delay = \"0ms\"\n", `step.s.retry_delay: "0ms" is not a duration above zero`},
	} {
		_, err := parse(t, attemptsTop+tt.text)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error %v, want %q", tt.name, err, tt.want)
		}
	}
}
