// Package waitfor is the tests' wait for something that happens in the
// background. looprail imports nothing from nbot/internal, so this is its
// own copy of testutil.WaitFor.
package waitfor

import (
	"testing"
	"time"
)

// WaitFor waits until cond holds and fails the test when it does not
// within a minute.
func WaitFor(t testing.TB, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
