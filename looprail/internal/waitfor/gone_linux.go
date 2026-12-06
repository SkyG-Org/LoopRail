package waitfor

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// Exited says the process pid has exited, reaped or not: a zombie counts as
// exited, unlike for Gone. It is for a process the caller cannot reap, such as
// a grandchild or a process another program started, which stays a zombie
// until its own parent or PID 1 reaps it. It reads /proc/<pid>/stat, and takes
// a positive pid only.
func Exited(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if err != nil {
		return false
	}
	s := string(stat)
	i := strings.LastIndexByte(s, ')')
	return i >= 0 && i+2 < len(s) && (s[i+2] == 'Z' || s[i+2] == 'X')
}
