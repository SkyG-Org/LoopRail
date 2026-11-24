//go:build !linux

package rundir

func newWaker(string) *waker { return pollWaker() }
