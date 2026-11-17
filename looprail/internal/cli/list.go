package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/catalog"
)

func listCmd(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("list", stderr)
	asJSON := fs.Bool("json", false, "print the list as JSON")
	dir := fs.String("dir", ".", "`path` the project")
	global := fs.Bool("global", false, "list only your home's looprails")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: list takes no arguments: looprail list [--json] [--dir d] [--global]")
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	res, err := catalog.List(*dir, home, *global)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if *asJSON {
		stdout.Write(res.JSON())
		return 0
	}
	res.WriteText(stdout)
	return 0
}
