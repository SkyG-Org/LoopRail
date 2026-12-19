"""The failure paths of python-archive.py's rules for a platform wheel, on
fake wheels: a RECORD that omits the CLI, a CLI that is missing, not
executable, of another target or of another version, and a CLI that says
another version when it runs. check_test.nu runs it: python3 -P
python_archive_test.py.
"""

import importlib.util
import shutil
import struct
import sys
import tempfile
import unittest
import zipfile
from collections.abc import Callable
from pathlib import Path

# Loading python-archive.py writes no __pycache__ into the checkout.
sys.dont_write_bytecode = True
_spec = importlib.util.spec_from_file_location(
    "python_archive", Path(__file__).with_name("python-archive.py")
)
assert _spec is not None and _spec.loader is not None
archive = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(archive)

VERSION = "2026.12.17"
CLI = "2026.12.17+c0ffee0"
TARGET = "linux/amd64"
INFO = f"looprail-{VERSION}.dist-info"
DATE = (2026, 12, 17, 0, 0, 0)

Change = Callable[[zipfile.ZipInfo, bytes], tuple[zipfile.ZipInfo, bytes] | None]


def elf(machine: int, text: bytes) -> bytes:
    """A 64-bit little-endian ELF header for MACHINE, then TEXT."""
    head = bytearray(b"\x7fELF\x02\x01" + bytes(58))
    struct.pack_into("<H", head, 18, machine)
    return bytes(head) + text


def script(says: str, code: int = 0) -> bytes:
    """A CLI that runs anywhere: `looprail version` prints SAYS."""
    return f'#!/bin/sh\necho "{says} spec 1.2.7"\nexit {code}\n'.encode()


def pure_wheel(folder: Path) -> Path:
    files = {
        "looprail/__init__.py": "",
        "looprail/_cli.py": "",
        "looprail/_version.py": f'__version__ = "{VERSION}"\n',
        "looprail/looprail_model.py": "",
        "looprail/protocol.py": "",
        "looprail/py.typed": "",
        f"{INFO}/METADATA": (
            f"Metadata-Version: 2.1\nName: looprail\nVersion: {VERSION}\n"
            "Requires-Dist: pydantic<3,>=2.11\n"
        ),
        f"{INFO}/WHEEL": "Wheel-Version: 1.0\nRoot-Is-Purelib: true\nTag: py3-none-any\n",
        f"{INFO}/licenses/LICENSE": "License\n",
    }
    rows = [f"{n},{archive.record_digest(t.encode())},{len(t.encode())}" for n, t in files.items()]
    files[f"{INFO}/RECORD"] = "\n".join([*rows, f"{INFO}/RECORD,,"]) + "\n"
    path = folder / f"looprail-{VERSION}-py3-none-any.whl"
    with zipfile.ZipFile(path, "w") as zipped:
        for name, text in files.items():
            zipped.writestr(zipfile.ZipInfo(name, date_time=DATE), text)
    return path


def rewrite(path: Path, change: Change) -> None:
    """Writes PATH again with CHANGE applied to each entry, which it may
    drop by returning None."""
    with zipfile.ZipFile(path) as src:
        entries = [change(info, src.read(info)) for info in src.infolist()]
    with zipfile.ZipFile(path, "w") as dst:
        for entry in entries:
            if entry is not None:
                dst.writestr(entry[0], entry[1])


class PlatformWheel(unittest.TestCase):
    def setUp(self) -> None:
        self.dir = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.dir)
        self.pure = pure_wheel(self.dir)

    def wheel(self, binary: bytes, target: str = TARGET) -> Path:
        path = self.dir / archive.wheel_name(self.pure.name, target)
        path.write_bytes(archive.platform_wheel(self.pure, binary, target))
        return path

    def problems(self, path: Path, target: str = TARGET) -> str:
        return "\n".join(archive.zip_problems(path, VERSION, target, CLI))

    def test_a_good_wheel_passes_and_is_reproducible(self) -> None:
        binary = elf(62, CLI.encode())
        path = self.wheel(binary)
        self.assertEqual(self.problems(path), "")
        self.assertEqual(path.read_bytes(), archive.platform_wheel(self.pure, binary, TARGET))

    def test_a_record_that_omits_the_cli_fails(self) -> None:
        path = self.wheel(elf(62, CLI.encode()))

        def drop_row(info: zipfile.ZipInfo, data: bytes) -> tuple[zipfile.ZipInfo, bytes]:
            if info.filename.endswith("/RECORD"):
                rows = data.decode().splitlines()
                data = "\n".join(r for r in rows if not r.startswith(archive.BINARY)).encode()
            return info, data

        rewrite(path, drop_row)
        self.assertIn(f"RECORD does not list {archive.BINARY}", self.problems(path))

    def test_a_wheel_without_its_cli_fails(self) -> None:
        path = self.wheel(elf(62, CLI.encode()))

        def drop_cli(info: zipfile.ZipInfo, data: bytes) -> tuple[zipfile.ZipInfo, bytes] | None:
            return None if info.filename == archive.BINARY else (info, data)

        rewrite(path, drop_cli)
        self.assertIn(f"wheel is missing {archive.BINARY}", self.problems(path))

    def test_a_cli_that_is_not_executable_fails(self) -> None:
        path = self.wheel(elf(62, CLI.encode()))

        def no_exec(info: zipfile.ZipInfo, data: bytes) -> tuple[zipfile.ZipInfo, bytes]:
            if info.filename == archive.BINARY:
                info.external_attr = 0o100644 << 16
            return info, data

        rewrite(path, no_exec)
        self.assertIn(f"{archive.BINARY} is not an executable file", self.problems(path))

    def test_a_cli_of_another_target_fails(self) -> None:
        self.assertIn("is elf-aarch64, want elf-x86_64", self.problems(self.wheel(elf(183, b""))))
        macho = struct.pack("<II", 0xFEEDFACF, 0x0100000C) + CLI.encode()
        self.assertIn("is macho-arm64, want elf-x86_64", self.problems(self.wheel(macho)))

    def test_a_cli_without_the_version_fails(self) -> None:
        path = self.wheel(elf(62, b"2026.12.16+c0ffee0"))
        self.assertIn(f"does not carry the version {CLI}", self.problems(path))

    def test_the_cli_version_is_the_one_of_the_wheel(self) -> None:
        for cli, version in (
            (CLI, VERSION),
            (CLI, f"{VERSION}.post2"),
            ("2026.12.17-dev+c0ffee0", "2026.12.17.dev0+gc0ffee0"),
        ):
            self.assertIsNone(archive.cli_version_problem(cli, version), (cli, version))
        for cli, version in (
            ("2026.12.18+c0ffee0", VERSION),
            ("2026.12.17-dev+c0ffee0", VERSION),
            (CLI, "2026.12.17.dev0+gc0ffee0"),
            ("2026.12.17-dev+c0ffee0", "2026.12.17.dev0+gbadbad0"),
        ):
            self.assertIsNotNone(archive.cli_version_problem(cli, version), (cli, version))

    def said(self, binary: bytes, host: str = TARGET) -> str:
        self.wheel(binary)
        return "\n".join(archive.said_problems(self.dir, TARGET, CLI, host))

    def test_a_cli_that_says_the_version_passes(self) -> None:
        self.assertEqual(self.said(script(CLI)), "")

    def test_a_cli_that_says_another_day_fails(self) -> None:
        said = self.said(script("2026.12.18+c0ffee0"))
        self.assertIn(f"its CLI says 2026.12.18+c0ffee0, want {CLI}", said)
        self.assertIn(f"is not the one of {VERSION}", said)

    def test_a_cli_of_another_commit_fails(self) -> None:
        self.assertIn(
            f"its CLI says 2026.12.17+badbad0, want {CLI}", self.said(script("2026.12.17+badbad0"))
        )

    def test_a_cli_that_fails_to_run_fails(self) -> None:
        self.assertIn("looprail version exited 3", self.said(script(CLI, 3)))

    def test_a_cli_of_another_host_is_not_run(self) -> None:
        said = self.said(script(CLI), host="darwin/arm64")
        self.assertIn(f"the host is darwin/arm64, so it cannot run the CLI of {TARGET}", said)


if __name__ == "__main__":
    unittest.main()
