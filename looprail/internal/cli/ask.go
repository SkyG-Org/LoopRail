package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

const askUsage = "looprail: usage: looprail ask [--project path] <run folder | run id> <question>"

func askCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("ask", stderr)
	project := fs.String("project", ".", "`path` the project, whose runs folder (.tmp/agents/looprail/runs, or LOOPRAIL_RUN_DIR) holds the runs")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	question := strings.TrimSpace(strings.Join(pos[min(len(pos), 1):], " "))
	if len(pos) < 2 || question == "" {
		recordError(telemetry.ClassInvalidInvocation, "ask")
		fmt.Fprintln(stderr, askUsage)
		return 2
	}
	dir, ok := findRun(*project, pos[0], "ask", stderr)
	if !ok {
		return 2
	}
	answer, path, err := oprun.AskRun(ctx, dir, question, nil)
	if err != nil {
		recordError(telemetry.ClassOther, "ask")
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 1
	}
	fmt.Fprint(stdout, withNewline(answer))
	fmt.Fprintf(stderr, "looprail: the answer is in %s\n", path)
	return 0
}

// findRun is the run folder arg names, a folder or the id of a run under
// project. Why it is none is printed, and recorded for the command where.
func findRun(project, arg, where string, stderr io.Writer) (string, bool) {
	dir, err := rundir.Find(project, arg)
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, where)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return "", false
	}
	return dir, true
}

func withNewline(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}
