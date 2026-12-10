package spec

import (
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
)

// AttemptFields are the fields of LRP-0026 that cap and repeat one run of a
// shell, shell-gate, api or wait step.
var AttemptFields = []string{"timeout", "retries", "retry_delay"}

// RetriesMax is the most retries a step may set.
const RetriesMax = 100

// parseDuration reads a duration above zero, as idle_limit takes one, but
// never unlimited.
func parseDuration(s string) (time.Duration, bool) {
	if s == "" || s == "unlimited" {
		return 0, false
	}
	d, err := parseIdleLimit(s)
	return d, err == nil && d > 0
}

func (v *validator) attempts(s *Step) {
	if !slices.Contains(KindOptional[s.Kind], "retries") {
		return
	}
	// A wait step takes the fields with the rules of a shell step, and
	// breaks wait-timeout with the same messages (LRP-0041).
	add := func(field string, r *rules.Rule, args ...any) {
		if s.Kind == KindWait {
			v.add(field, ruleWaitTimeout, r.Msg(args...))
			return
		}
		v.add(field, r, args...)
	}
	if s.Timeout != "" {
		if _, ok := parseDuration(s.Timeout); !ok {
			add(s.Field+".timeout", ruleTimeout, s.Timeout)
		}
	}
	if s.AutoRetries != nil && (*s.AutoRetries < 0 || *s.AutoRetries > RetriesMax) {
		add(s.Field+".retries", ruleRetriesRange, *s.AutoRetries, RetriesMax)
	}
	if s.RetryDelay == "" {
		return
	}
	if _, ok := parseDuration(s.RetryDelay); !ok {
		add(s.Field+".retry_delay", ruleRetryDelay, s.RetryDelay)
	} else if s.AutoRetries == nil || *s.AutoRetries == 0 {
		add(s.Field+".retry_delay", ruleRetryAlone)
	}
}

// TimeLimit is how long one attempt of the step may take, zero for no
// limit.
func (s *Step) TimeLimit() time.Duration {
	d, _ := parseDuration(s.Timeout)
	return d
}

// Attempts is how many times the step may run before it fails: its retries
// and the first attempt.
func (s *Step) Attempts() int {
	if s.AutoRetries == nil || *s.AutoRetries < 0 {
		return 1
	}
	return int(*s.AutoRetries) + 1
}

// RetryPause is the pause before each retry, zero for none.
func (s *Step) RetryPause() time.Duration {
	d, _ := parseDuration(s.RetryDelay)
	return d
}
