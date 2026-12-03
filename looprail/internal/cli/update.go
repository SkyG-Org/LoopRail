package cli

import (
	"context"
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

// versionCmd prints the version, as release.nu reads it. With --check it
// then asks GitHub at once whether a newer release is out.
func versionCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("version", stderr)
	check := fs.Bool("check", false, "ask GitHub now whether a newer release is out, whatever the cache and LOOPRAIL_UPDATE_CHECK say")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: version takes no arguments: looprail version [--check]")
		return 2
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
// session, empty unless the cache says a newer release is out. refresh
// starts a background check when the cache is stale.
func mcpUpdateNotice(refresh bool) string {
	if refresh {
		update.Start()
	}
	return update.Cached().Text()
}
