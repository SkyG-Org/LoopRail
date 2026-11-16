"""Read-only checks; hooks run against an export of the index, not the worktree."""

import argparse
import os
import subprocess
import tempfile
from pathlib import Path

NAMES = (
    "go-format",
    "nix-format",
    "vet",
    "staticcheck",
    "tidy",
    "generated",
    "format",
    "std",
    "mcp",
    "acp",
    "shell",
    "tooling",
    "nix-build",
)


def run(args, root, **kwargs):
    return subprocess.run(args, cwd=root, check=True, **kwargs)


def git_files(root, *args):
    return (
        run(["git", *args, "-z"], root, stdout=subprocess.PIPE)
        .stdout.decode()
        .split("\0")[:-1]
    )


def relevant(path):
    return path in {
        "flake.nix",
        "flake.lock",
        "looprail/go.mod",
        "looprail/go.sum",
    } or path.startswith("nix/")


def changed_files(root, staged):
    if staged:
        return git_files(root, "diff", "--cached", "--no-renames", "--name-only")
    base = (
        run(["git", "rev-parse", "--verify", "HEAD"], root, stdout=subprocess.PIPE)
        .stdout.decode()
        .strip()
    )
    ancestor = subprocess.run(
        ["git", "merge-base", "origin/main", "HEAD"],
        cwd=root,
        capture_output=True,
        text=True,
    )
    if ancestor.returncode == 0:
        base = ancestor.stdout.strip()
    return git_files(root, "diff", "--no-renames", "--name-only", base) + git_files(
        root, "ls-files", "--others", "--exclude-standard"
    )


def export_index(root, destination):
    run(
        ["git", "checkout-index", "--all", "--prefix=" + str(destination) + os.sep],
        root,
    )
    commit = subprocess.run(
        ["git", "log", "-1", "--format=%ct"], cwd=root, capture_output=True, text=True
    )
    timestamp = (
        int(commit.stdout.strip())
        if commit.returncode == 0 and commit.stdout.strip()
        else 0
    )
    os.utime(destination, (timestamp, timestamp))


def check(name, root, changes, staged):
    go = root / "looprail"

    def test(*args):
        run(["go", "test", "-count=1", "-timeout=5m", *args], go)

    if name == "go-format":
        result = run(["gofmt", "-l", "."], go, stdout=subprocess.PIPE, text=True).stdout
        if result:
            raise RuntimeError("Run looprail-dev lint go:\n" + result)
    elif name == "nix-format":
        files = sorted(
            str(p.relative_to(root))
            for p in root.rglob("*.nix")
            if not any(
                part in {".git", ".direnv", ".worktrees", "vendor", "result"}
                for part in p.relative_to(root).parts
            )
        )
        if files:
            run(["nixpkgs-fmt", "--check", *files], root)
    elif name in {"vet", "staticcheck"}:
        run(["go", "vet", "./..."] if name == "vet" else ["staticcheck", "./..."], go)
    elif name == "tidy":
        run(["go", "mod", "tidy", "-diff"], go)
    elif name == "generated":
        test("-run", "^TestSpecMatchesTheCommittedFiles$", ".")
        test("./internal/guidedoc")
    elif name == "format":
        test(
            "./internal/spec",
            "./internal/rules",
            "./internal/looprail",
            "./internal/tmpl",
        )
    elif name in {"std", "mcp"}:
        test("./internal/" + {"std": "std", "mcp": "mcpserver"}[name])
    elif name == "acp":
        test("-skip", "^TestClaude", "./internal/harness")
    elif name == "shell":
        test("-run", "^TestShell", "./internal/kinds")
    elif name == "tooling":
        run(
            [
                "python3",
                "-B",
                "-m",
                "unittest",
                "discover",
                "-s",
                "nix/dev",
                "-p",
                "check_test.py",
            ],
            root,
        )
    elif name == "nix-build":
        if not any(relevant(path) for path in changes):
            print("No Nix or dependency changes; skipping package build.", flush=True)
            return
        if not staged:
            untracked = git_files(root, "ls-files", "--others", "--exclude-standard")
            omitted = [p for p in untracked if relevant(p) or p.startswith("looprail/")]
            if omitted:
                raise RuntimeError(
                    "Git flakes omit untracked build inputs; review and stage them yourself before this check:\n"
                    + "\n".join(omitted)
                )
        # A path flake includes the whole exported index, including newly staged files.
        flake = (
            f"path:{root}?lastModified={int(root.stat().st_mtime)}" if staged else "."
        )
        run(
            ["nix", "build", "--no-link", "--no-update-lock-file", flake + "#looprail"],
            root,
        )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("name", choices=(*NAMES, "all"))
    parser.add_argument(
        "--staged",
        action="store_true",
        help="check an isolated export of the Git index",
    )
    args = parser.parse_args()
    root = Path(
        run(
            ["git", "rev-parse", "--show-toplevel"],
            Path.cwd(),
            stdout=subprocess.PIPE,
            text=True,
        ).stdout.strip()
    )
    changes = changed_files(root, args.staged)
    names = NAMES if args.name == "all" else (args.name,)
    failed = []
    with tempfile.TemporaryDirectory(prefix="looprail-check-") as directory:
        target = Path(directory) if args.staged else root
        if args.staged:
            export_index(root, target)
        for name in names:
            print("==> " + name, flush=True)
            try:
                check(name, target, changes, args.staged)
            except (subprocess.CalledProcessError, RuntimeError, OSError) as error:
                print(f"{name}: {error}", flush=True)
                failed.append(name)
    if failed:
        raise SystemExit("Failed: " + ", ".join(failed))


if __name__ == "__main__":
    main()
