package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

func init() {
	register(&node{
		name: "ask", group: "Run", position: 50, usage: "<run folder | run id> <question>",
		summary: "Ask a run's operator a question", example: "looprail ask a-028aac4ddb2f 'Why did the review fail?'",
		details: []string{
			"Puts a question to the operator of a running or ended run, through the run folder, so it needs no MCP server.",
			"While a looprail process runs the run, such as one started with run --std, its operator answers in a session of its own, beside its notes and investigations.",
			"Once the run ended, ask opens the operator on the folder and starts a session of its own, one turn at a time across processes.",
			"Either way the turn keeps the operator's budget and its writes to its own folder.",
			"Prints the answer, which is also written to operator/answers/<n>.md, and exits 1 when the run's looprail has no enabled operator or the operator gave no answer.",
		},
		arguments: []argument{
			{name: "run", required: true, complete: completeRunID, about: "A run folder, or the id of a run under --project."},
			{name: "question", required: true, variadic: true, complete: completeNone, about: "The question to the operator. Words after the run are joined with spaces."},
		},
		values: projectValues,
		exits: []exitCode{
			{0, "The operator answered, and the answer was printed."},
			{1, "No answer: the run's looprail has no enabled operator, or the operator failed or gave no answer."},
			{2, "The invocation was wrong, or the run folder could not be found or read."},
		},
		flags: func(fs *flag.FlagSet) { projectFlag(fs) },
		run:   func(c *call) int { return askCmd(c.ctx, c.args, c.stdout, c.stderr) },
	})
}

// projectValues is how --project completes.
var projectValues = map[string]value{"project": {complete: completeFolder}}

// projectFlag registers --project, the project whose runs a run id names,
// on fs.
func projectFlag(fs *flag.FlagSet) *string {
	return fs.String("project", ".", "`path` the project, whose runs folder (.tmp/agents/looprail/runs, or LOOPRAIL_RUN_DIR) holds the runs")
}

func askCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("ask", stderr)
	project := projectFlag(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	question := strings.TrimSpace(strings.Join(pos[min(len(pos), 1):], " "))
	if len(pos) < 2 || question == "" {
		recordError(telemetry.ClassInvalidInvocation, "ask")
		return usageError(stderr, "ask")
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
