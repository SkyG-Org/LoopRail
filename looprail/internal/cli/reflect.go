package cli

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

func init() {
	register(&node{
		name: "reflect", group: "Run", position: 60, usage: "<run folder | run id>",
		summary: "Have a run's operator look back at the run", example: "looprail reflect a-028aac4ddb2f",
		details: []string{
			"On a run that ended and whose folder still exists, opens its operator on the folder for one reflection.",
			"The reflection holds a table per step, what went well, what was slow or broke, the changes it proposes to the looprail and its briefs as a diff, and the fix steps worth keeping in the file.",
			"Prints it, writes it to operator/reflection.md and records operator.reflect in the run's log.",
			"It needs no git and opens no pull request. A change it proposes takes a new run, since a resume is refused once the file changed.",
			"Exits 1, starting nothing, while a process runs the run or when its looprail has no enabled operator.",
		},
		arguments: []argument{{name: "run", required: true, complete: completeRunID, about: "A run folder, or the id of a run under --project. The run must have ended."}},
		values:    projectValues,
		exits: []exitCode{
			{0, "The operator reflected, and the reflection was printed."},
			{1, "No reflection: the run is still going, its looprail has no enabled operator, or the operator failed or wrote none."},
			{2, "The invocation was wrong, or the run folder could not be found or read."},
		},
		flags: func(fs *flag.FlagSet) { projectFlag(fs) },
		run:   func(c *call) int { return reflectCmd(c.ctx, c.args, c.stdout, c.stderr) },
	})
}

func reflectCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("reflect", stderr)
	project := projectFlag(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		recordError(telemetry.ClassInvalidInvocation, "reflect")
		return usageError(stderr, "reflect")
	}
	dir, ok := findRun(*project, pos[0], "reflect", stderr)
	if !ok {
		return 2
	}
	text, path, err := oprun.ReflectRun(ctx, dir, nil)
	if err != nil {
		recordError(telemetry.ClassOther, "reflect")
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 1
	}
	fmt.Fprint(stdout, withNewline(text))
	fmt.Fprintf(stderr, "looprail: the reflection is in %s. %s\n", path, oprun.ReflectNote)
	return 0
}
