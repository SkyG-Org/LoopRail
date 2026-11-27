package supervisor

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// TestWaitKillsWhatTheChildLeftInItsGroup covers both orders of proc.wait:
// Linux's, which kills the group before it reaps the child, and the other
// systems', which cannot wait without reaping and kill the group after.
func TestWaitKillsWhatTheChildLeftInItsGroup(t *testing.T) {
	for name, unreaped := range map[string]func(int) bool{
		"linux": nil,
		"other": func(int) bool { return false },
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command("sh", "-c", "sleep 300 >/dev/null 2>&1 & echo $!")
			cmd.SysProcAttr = childAttr()
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			line, err := bufio.NewReader(out).ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			left, err := strconv.Atoi(strings.TrimSpace(line))
			if err != nil {
				t.Fatal(err)
			}
			p := &proc{waitUnreaped: unreaped}
			if err := p.wait(cmd); err != nil {
				t.Fatal(err)
			}
			waitfor.WaitFor(t, "the process left in the group to die", func() bool { return exited(left) })
		})
	}
}

// exited says whether pid has exited, reaped or not.
func exited(pid int) bool {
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
