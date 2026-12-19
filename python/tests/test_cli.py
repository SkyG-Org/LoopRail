"""cli_path: the order it looks in, and the error when it finds nothing."""

from __future__ import annotations

import os
import stat
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import looprail._cli as cli
from looprail import CLINotFoundError, cli_path


def fake(folder: Path, name: str) -> Path:
    path = folder / name
    path.write_text("#!/bin/sh\n")
    path.chmod(path.stat().st_mode | stat.S_IXUSR)
    return path


class TestCLIPath(unittest.TestCase):
    def setUp(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = Path(tmp.name)
        on_path = self.dir / "bin"
        on_path.mkdir()
        self.arg = fake(self.dir, "arg")
        self.env = fake(self.dir, "env")
        self.bundled = fake(self.dir, "bundled")
        self.path = fake(on_path, "looprail")
        self.environ = {"PATH": str(on_path), cli.ENV: str(self.env)}

    def find(self, environ: dict[str, str], bundled: Path, path: Path | None = None) -> Path:
        with (
            mock.patch.dict(os.environ, environ, clear=True),
            mock.patch.object(cli, "BUNDLED", bundled),
        ):
            return cli_path(path)

    def test_each_place_wins_over_the_ones_after_it(self) -> None:
        self.assertEqual(self.find(self.environ, self.bundled, self.arg), self.arg)
        self.assertEqual(self.find(self.environ, self.bundled), self.env)
        no_env = {"PATH": self.environ["PATH"]}
        self.assertEqual(self.find(no_env, self.bundled), self.bundled)
        self.assertEqual(self.find(no_env, self.dir / "absent"), self.path)

    def test_a_bare_name_is_looked_up_on_path(self) -> None:
        self.assertEqual(self.find({**self.environ, cli.ENV: "looprail"}, self.bundled), self.path)

    def test_a_wrong_path_argument_raises_and_runs_no_other_cli(self) -> None:
        with self.assertRaises(CLINotFoundError) as caught:
            self.find(self.environ, self.bundled, self.dir / "nothing")
        text = str(caught.exception)
        self.assertIn(f"the path argument {self.dir / 'nothing'}", text)
        self.assertNotIn(cli.ENV, text)

    def test_a_wrong_env_raises_and_runs_no_other_cli(self) -> None:
        environ = {**self.environ, cli.ENV: str(self.dir / "gone")}
        with self.assertRaises(CLINotFoundError) as caught:
            self.find(environ, self.bundled)
        text = str(caught.exception)
        self.assertIn("the path argument: none given", text)
        self.assertIn(f"{cli.ENV}={self.dir / 'gone'}", text)
        self.assertNotIn("the bundled CLI", text)

    def test_nothing_found_names_every_place(self) -> None:
        with self.assertRaises(CLINotFoundError) as caught:
            self.find({"PATH": str(self.dir / "empty")}, self.dir / "absent")
        text = str(caught.exception)
        for place in (
            "the path argument: none given",
            f"{cli.ENV}: unset",
            f"the bundled CLI {self.dir / 'absent'}",
            f"looprail on PATH {str(self.dir / 'empty')!r}",
        ):
            self.assertIn(place, text)
        self.assertIsInstance(caught.exception, FileNotFoundError)


if __name__ == "__main__":
    unittest.main()
