//go:build !linux

package waitfor

// Exited says the process pid has exited. Without /proc it cannot tell a
// zombie from a live process, so it is Gone: a zombie counts as exited only
// once it is reaped.
func Exited(pid int) bool {
	return Gone(pid)
}
