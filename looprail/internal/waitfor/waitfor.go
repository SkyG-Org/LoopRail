// Package waitfor is the tests' wait for something that happens in the
// background. Waits that tests share go here.
package waitfor

import (
	"testing"
	"time"
)

// timeout is how long a wait lasts before it gives up.
const timeout = 60 * time.Second

// WaitFor waits until cond holds and fails the test when it does not
// within a minute.
func WaitFor(t testing.TB, what string, cond func() bool) {
	t.Helper()
	if !Until(cond) {
		t.Fatalf("timed out waiting for %s", what)
	}
}

// Until waits until cond holds, for at most a minute, and reports whether
// it did. A goroutine other than the test's uses it, and sends the result
// to the test's goroutine to check.
func Until(cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}
