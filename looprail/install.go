package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/SkyG-Org/LoopRail/looprail/internal/install"
)

func installCmd(args []string, stdout, stderr io.Writer) int {
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	return runInstall(args, stdout, stderr, []string{self}, []string{"looprail"})
}

// runInstall writes the skill and the MCP registration for every harness.
// global and project are the commands that start looprail in each scope,
// which the registration runs with "mcp" and the scope's flags after it.
// A project's files are committed and shared, so its command is the bare
// name found on PATH rather than this machine's path to the binary.
func runInstall(args []string, stdout, stderr io.Writer, global, project []string) int {
	fs := newFlags("install", stderr)
	asJSON := fs.Bool("json", false, "print what was written as JSON")
	dir := fs.String("dir", ".", "`path` the project to install into")
	asGlobal := fs.Bool("global", false, "install into your home instead")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: install takes no arguments: looprail install [--json] [--dir path] [--global]")
		return 2
	}
	abs, err := filepath.Abs(*dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	command := project
	if *asGlobal {
		command = global
	}
	r := install.Install(install.Options{Dir: abs, Home: home, Global: *asGlobal, Path: os.Getenv("PATH"), Getenv: os.Getenv, Command: command})
	if *asJSON {
		stdout.Write(r.JSON())
	} else {
		r.WriteText(stdout)
	}
	if r.Failed() {
		return 1
	}
	return 0
}
