package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

const reflectUsage = "looprail: usage: looprail reflect [--project path] <run folder | run id>"

func reflectCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("reflect", stderr)
	project := fs.String("project", ".", "`path` the project, whose runs folder (.tmp/agents/looprail/runs, or LOOPRAIL_RUN_DIR) holds the runs")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		recordError(telemetry.ClassInvalidInvocation, "reflect")
		fmt.Fprintln(stderr, reflectUsage)
		return 2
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
