package cli

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

// The exit codes of version --check.
const (
	versionCurrent     = 0
	versionOutdated    = 1
	versionUncheckable = 2
)

func init() {
	register(&node{
		name: "version", group: "Setup", position: 90,
		summary: "Print the version", example: "looprail version",
		details: []string{
			"Prints the version and the spec version this binary reads, as 2026.12.2+e67c989 (spec 1.1.2).",
			"A release's version is YYYY.M.D+<short commit>, from the commit's UTC date with no leading zeros, and any other Nix build's YYYY.M.D-dev+<short commit>.",
			"An uncommitted tree's version ends in -dirty, and a plain go build prints dev. The static and live HTML pages show the version at the top right.",
			"--check asks GitHub at once for the latest release: exit 0 when this build is current or no release build, 1 when a newer release is out, and 2 when it could not ask.",
			"run at a terminal or with --web or --web2, doctor, install and mcp ask GitHub in the background when the cache is stale; LOOPRAIL_UPDATE_CHECK=off, DO_NOT_TRACK=1 or update.check = false stops that.",
			"The cache is stale a day after an answer, an hour after a failure or timeout, and a minute after a check its process left. --check still asks.",
		},
		exits: []exitCode{
			{versionCurrent, "Printed; with --check, this build is the latest release or newer, or no release build."},
			{versionOutdated, "With --check, a newer release is out."},
			{versionUncheckable, "The invocation was wrong, or --check could not reach GitHub or read its answer."},
		},
		flags: func(fs *flag.FlagSet) { versionFlags(fs) },
		run:   func(c *call) int { return versionCmd(c.ctx, c.args, c.stdout, c.stderr) },
	})
}

// versionFlags registers the flags of version on fs.
func versionFlags(fs *flag.FlagSet) (check *bool) {
	return fs.Bool("check", false, "ask GitHub now whether a newer release is out, whatever the cache and LOOPRAIL_UPDATE_CHECK say")
}

// versionCmd prints the version, as release.nu reads it. With --check it
// then asks GitHub at once whether a newer release is out.
func versionCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("version", stderr)
	check := versionFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: version takes no arguments")
		return usageError(stderr, "version")
	}
	fmt.Fprintf(stdout, "%s (spec %s)\n", version, spec.Version)
	if !*check {
		return 0
	}
	if !update.Release(version) {
		fmt.Fprintf(stdout, "%s is not a release build, so it has no release to compare with.\n", version)
		return versionCurrent
	}
	s, err := update.Check(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: could not check for a newer release: %v\n", err)
		return versionUncheckable
	}
	if s.Outdated {
		fmt.Fprintln(stdout, s.Text())
		return versionOutdated
	}
	fmt.Fprintf(stdout, "%s is current: the latest release is %s.\n", version, s.Latest)
	return versionCurrent
}

// screenVersion is what the terminal UI shows beside "looprail": the
// version, and "update available" when the cache says a newer release is
// out.
func screenVersion() string {
	if update.Cached().Outdated {
		return version + " · update available"
	}
	return version
}

// updateURL is the release page the live page links "update available"
// to, empty when the cache knows of no newer release.
func updateURL() string {
	if s := update.Cached(); s.Outdated {
		return s.URL()
	}
	return ""
}

// mcpUpdateNotice is the line the MCP server shows the user once a
// session, empty unless the cache says a newer release is out. It starts a
// background check when the cache is stale.
func mcpUpdateNotice() string {
	update.Start()
	return update.Cached().Text()
}
