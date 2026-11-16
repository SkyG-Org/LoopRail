import contextlib
import io
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import check


class ChecksTest(unittest.TestCase):
    def test_index_export_excludes_unstaged_and_untracked(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / "repo"
            root.mkdir()
            check.run(["git", "init", "--quiet"], root)
            (root / "new file").write_text("staged\n")
            (root / "deleted").write_text("staged\n")
            check.run(["git", "add", "."], root)
            (root / "new file").write_text("unstaged\n")
            (root / "deleted").unlink()
            (root / "untracked").write_text("not staged\n")
            before = check.run(
                ["git", "write-tree"], root, stdout=subprocess.PIPE
            ).stdout
            destination = Path(directory) / "snapshot"
            destination.mkdir()
            check.export_index(root, destination)
            self.assertEqual((destination / "new file").read_text(), "staged\n")
            self.assertTrue((destination / "deleted").exists())
            self.assertFalse((destination / "untracked").exists())
            self.assertEqual((root / "new file").read_text(), "unstaged\n")
            self.assertEqual(
                check.run(["git", "write-tree"], root, stdout=subprocess.PIPE).stdout,
                before,
            )
            self.assertEqual(
                set(check.changed_files(root, True)), {"new file", "deleted"}
            )

    def test_staged_cli_checks_index_and_propagates_failure(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            check.run(["git", "init", "--quiet"], root)
            (root / "looprail").mkdir()
            source = root / "looprail/main.go"
            source.write_text("package main\n\nfunc main() {}\n")
            check.run(["git", "add", "."], root)
            source.write_text("package main;func main(){}\n")
            (root / "looprail/untracked.go").write_text("not Go\n")
            command = [
                sys.executable,
                "-B",
                str(Path(check.__file__).resolve()),
                "go-format",
                "--staged",
            ]
            result = subprocess.run(command, cwd=root, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            check.run(["git", "add", "looprail/main.go"], root)
            result = subprocess.run(command, cwd=root, capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("main.go", result.stdout)
            self.assertEqual(source.read_text(), "package main;func main(){}\n")

    def test_build_selection(self):
        for path in [
            "flake.nix",
            "flake.lock",
            "nix/dev/shell.nix",
            "looprail/go.mod",
            "looprail/go.sum",
        ]:
            self.assertTrue(check.relevant(path), path)
        for path in ["README.md", "looprail/main.go", "docs/checks.md"]:
            self.assertFalse(check.relevant(path), path)
        with (
            tempfile.TemporaryDirectory() as directory,
            patch.object(check, "run") as run,
            contextlib.redirect_stdout(io.StringIO()),
        ):
            root = Path(directory)
            check.check("nix-build", root, ["README.md"], True)
            run.assert_not_called()
            check.check("nix-build", root, ["flake.lock"], True)
            self.assertIn(
                f"path:{root}?lastModified={int(root.stat().st_mtime)}#looprail",
                run.call_args.args[0],
            )

    def test_read_only_commands_and_contract_selection(self):
        expected = {
            "tidy": ["go", "mod", "tidy", "-diff"],
            "acp": [
                "go",
                "test",
                "-count=1",
                "-timeout=5m",
                "-skip",
                "^TestClaude",
                "./internal/harness",
            ],
            "shell": [
                "go",
                "test",
                "-count=1",
                "-timeout=5m",
                "-run",
                "^TestShell",
                "./internal/kinds",
            ],
        }
        for name, command in expected.items():
            with self.subTest(name=name), patch.object(check, "run") as run:
                check.check(name, Path("/snapshot"), [], True)
                self.assertEqual(run.call_args.args[0], command)

    def test_hooks_and_completions_cover_every_check(self):
        root = Path(__file__).resolve().parents[2]
        config = (root / ".pre-commit-config.yaml").read_text()
        for name in check.NAMES:
            self.assertIn(f"looprail-dev check {name} --staged", config)
            for filename in [
                "_looprail-dev",
                "looprail-dev.bash",
                "looprail-dev-completions.nu",
            ]:
                self.assertIn(
                    name, (root / "nix/dev/completions" / filename).read_text()
                )


if __name__ == "__main__":
    unittest.main()
