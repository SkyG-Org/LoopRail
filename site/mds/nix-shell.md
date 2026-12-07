# The Nix dev shell

This page covers how `looprail run` enters the Nix shell that [`enable_nix`](../../docs/LRPS/file.md#the-nix-dev-shell) asks for: when, which shell, what it costs, and the errors it prints when it cannot.

## When it enters

- `looprail run` enters before any step, when no Nix shell is active. So do the runs that `runs resume` and the MCP server start, since both go through `run`. `runs resume` works from the run's project directory.
- Only the file given to `run` counts: `enable_nix` in a `looprail` step's file has no effect.
- With no mode flag, at a terminal, `run` asks for a mode before it enters the shell, as [Ways to run one](running.md#ways-to-run-one) says. It asks once, and the shell's run gets the mode as a flag.
- With `IN_NIX_SHELL` set to any value, the run stays where it is, and looks for neither shell files nor tools. The entered shell sets it, so the run enters only once.

## Which shell

`run` looks for `flake.nix`, then `shell.nix`, only in the directory it was invoked from. It looks in no parent directory, nor in the looprail file's folder or `--dir`.

| File | The command |
| ---- | ----------- |
| `flake.nix` | `nix develop <dir> -c` |
| `shell.nix` | `nix-shell <dir>/shell.nix --run` |

- A directory with a `flake.nix` needs `nix`, even with `nix-shell` installed and a `shell.nix` beside it.
- `run` replaces itself with the same command inside the shell. Its process, streams and exit code stay the run's.
- Nix evaluates the shell once before the first step, building it if needed.
- [`looprail doctor`](../../docs/reference/cli/doctor.md) shows whether `nix` and `nix-shell` are on `PATH`, and never fails over it.

## When it cannot enter

When the shell cannot be entered, `run` prints one of these on stderr and exits 2 before any step. `<dir>` is the directory's absolute path.

| Message | Cause |
|---|---|
| `looprail: Missing Nix installation but enable_nix is on` | The needed tool is not on `PATH`: `nix` for a `flake.nix`, `nix-shell` for a `shell.nix`. |
| `looprail: enable_nix is on but <dir> has neither a flake.nix nor a shell.nix` | No shell file. |
| `looprail: enable_nix is on but <dir> could not be checked for a Nix shell: <reason>` | Looking for a shell file failed, as on a symlink loop. |
| `looprail: enable_nix is on and the looprail cannot be read again inside the Nix shell; pass a regular file, or start the run inside the shell` | The looprail came from stdin or a pipe, and entering the shell runs the command again. |
| `looprail: enable_nix is on and --set-file <file> cannot be read again inside the Nix shell; pass a regular file, or start the run inside the shell` | The same, for a `--set-file` that is a pipe, such as `/dev/fd/3`. |
| `looprail: entering the Nix shell: <reason>` | The shell's command could not start. |
