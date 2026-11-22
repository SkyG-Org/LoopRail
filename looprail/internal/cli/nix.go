package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"syscall"

	"github.com/SkyG-Org/LoopRail/looprail/internal/nixshell"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

var errNixStdin = errors.New("looprail: enable_nix is on and the looprail cannot be read again inside the Nix shell; pass a regular file, or start the run inside the shell")

// errNixSetFile is errNixStdin for a --set-file, as a pipe of /dev/fd/<n>.
func errNixSetFile(file string) error {
	return fmt.Errorf("looprail: enable_nix is on and --set-file %s cannot be read again inside the Nix shell; pass a regular file, or start the run inside the shell", file)
}

type loadedLooprail struct {
	data []byte
	src  spec.Source
	err  error
}

func (o runOptions) readLooprail(stdin io.Reader) ([]byte, spec.Source, error) {
	if o.loaded != nil {
		return o.loaded.data, o.loaded.src, o.loaded.err
	}
	return readLooprail(o.path, stdin)
}

// enterNixShell replaces this process with the same run inside the Nix dev
// shell when the looprail sets enable_nix and no Nix shell is active. Replacing
// it, not starting a child, keeps the pid and process group the MCP server
// signals, the standard streams and the exit code. A looprail that cannot be
// read or parsed is left for the run to report.
func enterNixShell(opts *runOptions, args []string, stdin io.Reader) error {
	if fromStdin(opts.path) && !opts.std && !opts.served() {
		return nil
	}
	data, src, err := readLooprail(opts.path, stdin)
	opts.loaded = &loadedLooprail{data: data, src: src, err: err}
	if err != nil {
		return nil
	}
	f, err := spec.Parse(data, src)
	if err != nil || !f.Config.EnableNix {
		return nil
	}
	entry, err := nixshell.Resolve(".", os.Environ(), exec.LookPath)
	if err != nil {
		return err
	}
	if entry.Inside {
		return nil
	}
	if !rereadable(opts.path) {
		return errNixStdin
	}
	for _, file := range opts.setFiles {
		if !rereadable(file) {
			return errNixSetFile(file)
		}
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("looprail: entering the Nix shell: %w", err)
	}
	argv := entry.Wrap(slices.Concat([]string{self, "run"}, withPicked(args, *opts)))
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return fmt.Errorf("looprail: entering the Nix shell: %w", err)
	}
	return fmt.Errorf("looprail: entering the Nix shell: %w", syscall.Exec(bin, argv, os.Environ()))
}

func rereadable(path string) bool {
	if fromStdin(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// withPicked puts the file the person picked in place of its bare name, so
// the re-entered run does not ask again. Parsing each candidate tells the
// looprail argument from a flag value that happens to equal the name.
func withPicked(args []string, opts runOptions) []string {
	if opts.picked == "" {
		return args
	}
	for i, arg := range args {
		if arg != opts.picked {
			continue
		}
		try := slices.Clone(args)
		try[i] = opts.path
		if parsed, err := parseRunArgs(try, io.Discard); err == nil && parsed.path == opts.path {
			return try
		}
	}
	return args
}
