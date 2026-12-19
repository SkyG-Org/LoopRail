"""Finds the looprail CLI a Python program runs."""

from __future__ import annotations

import os
import shutil
from pathlib import Path

ENV = "LOOPRAIL_CLI"

# Where a platform wheel puts the CLI it carries. A pure wheel has none.
BUNDLED = Path(__file__).parent / "_bin" / "looprail"


class CLINotFoundError(FileNotFoundError):
    """No looprail CLI was found. The message names every place looked."""


def _not_found(looked: list[str], hint: str) -> CLINotFoundError:
    return CLINotFoundError(
        f"looprail CLI not found. {hint} Looked at:\n" + "\n".join(f"  {item}" for item in looked)
    )


def cli_path(path: str | os.PathLike[str] | None = None) -> Path:
    """The looprail CLI to run.

    In order: path, the LOOPRAIL_CLI environment variable, the CLI the wheel
    carries, then looprail on PATH. A bare name, in path or LOOPRAIL_CLI, is
    looked up on PATH. A path given, or a LOOPRAIL_CLI set, that is not an
    executable file raises CLINotFoundError at once, so a wrong choice never
    runs another CLI. Otherwise CLINotFoundError names each of the four when
    none holds a CLI.
    """
    looked: list[str] = []
    if path is None:
        looked.append("the path argument: none given")
    else:
        found = shutil.which(os.fspath(path))
        if found is not None:
            return Path(found)
        looked.append(f"the path argument {os.fspath(path)}: not an executable file")
        raise _not_found(looked, "Pass the path of an executable looprail.")
    env = os.environ.get(ENV, "")
    if env == "":
        looked.append(f"{ENV}: unset")
    else:
        found = shutil.which(env)
        if found is not None:
            return Path(found)
        looked.append(f"{ENV}={env}: not an executable file")
        raise _not_found(looked, f"Set {ENV} to an executable looprail, or unset it.")
    found = shutil.which(str(BUNDLED))
    if found is not None:
        return Path(found)
    looked.append(f"the bundled CLI {BUNDLED}: absent, as in the pure wheel")
    found = shutil.which("looprail")
    if found is not None:
        return Path(found)
    looked.append(f"looprail on PATH {os.environ.get('PATH', '')!r}: none")
    raise _not_found(
        looked, "Install a platform wheel of looprail, which carries it, or install the CLI."
    )
