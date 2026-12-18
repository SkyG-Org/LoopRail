"""Rules for the looprail wheel and sdist. The Nix build and the python-dist
check both run this file, so the rules live in one place.

    python-archive.py files KIND ROOT VERSION
        KIND is wheel or sdist. ROOT is the extracted tree, an sdist with its
        looprail-VERSION prefix already removed. Prints one problem per line.

    python-archive.py dist DIST VERSION
        DIST holds one wheel and one sdist. Prints one problem per line.

    python-archive.py build SRC VERSION [DAY]
        SRC is a writable copy of python/ with the license beside
        pyproject.toml. Stamps VERSION into its _version.py, builds the sdist
        and then the wheel from the sdist into SRC/dist, checks both, installs
        the wheel offline into a temporary target and imports it outside SRC.
        With DAY, a release, VERSION must be DAY or DAY.postN.
"""

import os
import re
import subprocess
import sys
import tarfile
import tempfile
import zipfile
from collections.abc import Callable
from pathlib import Path

Reader = Callable[[str], str]

UNSTAMPED = '__version__ = "0.dev0"'

SMOKE = """
import sys
import importlib.metadata as m
import looprail
reqs = m.requires("looprail")
if reqs:
    raise SystemExit("runtime requirement: %s" % reqs)
if looprail.__version__ != sys.argv[1]:
    raise SystemExit("imported %s, want %s" % (looprail.__version__, sys.argv[1]))
"""


def forbidden(name: str) -> bool:
    text = name.replace("\\", "/")
    return (
        text.endswith(".go")
        or "schema.json" in text
        or "looprail-gen" in text
        or text.startswith("site/")
        or "/site/" in text
        or text.startswith("docs/")
        or "/docs/" in text
        or text.startswith("docgen/")
        or "/docgen/" in text
    )


def meta_problems(text: str, version: str, kind: str) -> list[str]:
    found: list[str] = []
    lines = text.splitlines()
    if f"Version: {version}" not in lines:
        found.append(f"{kind} version does not match {version}")
    if "Requires-Dist:" in text:
        found.append(f"{kind} declares a runtime requirement")
    return found


def version_literal(text: str, version: str, kind: str) -> list[str]:
    if f'__version__ = "{version}"' in text:
        return []
    return [f"{kind} _version.py is not {version}"]


def wheel_problems(names: list[str], read: Reader, version: str) -> list[str]:
    ok = {
        "looprail/__init__.py",
        "looprail/_version.py",
        "looprail/protocol.py",
        "looprail/py.typed",
    }
    found = []
    for need in ("looprail/protocol.py", "looprail/py.typed", "looprail/_version.py"):
        if need not in names:
            found.append(f"wheel is missing {need}")
    if not any("LICENSE" in name for name in names):
        found.append("wheel is missing the license")
    unexpected = [n for n in names if n not in ok and ".dist-info/" not in n]
    if unexpected:
        found.append("unexpected wheel files: " + " ".join(unexpected))
    metas = [n for n in names if n.endswith(".dist-info/METADATA")]
    if not metas:
        found.append("wheel is missing METADATA")
    else:
        found.extend(meta_problems(read(metas[0]), version, "wheel"))
    if "looprail/_version.py" in names:
        found.extend(version_literal(read("looprail/_version.py"), version, "wheel"))
    return found


def sdist_problems(names: list[str], read: Reader, version: str) -> list[str]:
    ok = {
        "PKG-INFO",
        "pyproject.toml",
        "README.md",
        "LICENSE",
        "src/looprail/__init__.py",
        "src/looprail/_version.py",
        "src/looprail/protocol.py",
        "src/looprail/py.typed",
    }
    found = []
    for need in (
        "pyproject.toml",
        "README.md",
        "LICENSE",
        "src/looprail/protocol.py",
        "src/looprail/_version.py",
    ):
        if need not in names:
            found.append(f"sdist is missing {need}")
    if not any(n.startswith("tests/") and n.endswith(".py") for n in names):
        found.append("sdist is missing the tests")
    unexpected = [
        n for n in names if n not in ok and not (n.startswith("tests/") and n.endswith(".py"))
    ]
    if unexpected:
        found.append("unexpected sdist files: " + " ".join(unexpected))
    if "PKG-INFO" in names:
        found.extend(meta_problems(read("PKG-INFO"), version, "sdist"))
    if "src/looprail/_version.py" in names:
        found.extend(version_literal(read("src/looprail/_version.py"), version, "sdist"))
    return found


def tree_problems(kind: str, root: str, version: str) -> list[str]:
    base = Path(root)
    names = (
        sorted(path.relative_to(base).as_posix() for path in base.rglob("*") if path.is_file())
        if base.is_dir()
        else []
    )
    found = [f"forbidden: {name}" for name in names if forbidden(name)]

    def read(name: str) -> str:
        return (base / name).read_text()

    if kind == "wheel":
        found.extend(wheel_problems(names, read, version))
    elif kind == "sdist":
        found.extend(sdist_problems(names, read, version))
    else:
        found.append(f"unknown archive kind {kind}")
    return found


def sdist_members(tar: tarfile.TarFile, version: str) -> tuple[list[str], dict[str, str]]:
    members = [m.name for m in tar.getmembers() if m.isfile()]
    forms = {version, version.replace("+", "_")}
    prefixes = [f"looprail-{form}/" for form in sorted(forms)]
    prefix = next(
        (item for item in prefixes if members and all(name.startswith(item) for name in members)),
        None,
    )
    if prefix is None:
        raise SystemExit("sdist directory is not " + " or ".join(prefixes))
    rels: list[str] = []
    blobs: dict[str, str] = {}
    for member in tar.getmembers():
        if not member.isfile():
            continue
        rel = member.name[len(prefix) :]
        if rel.startswith("/") or ".." in Path(rel).parts:
            raise SystemExit(f"sdist path escapes: {member.name}")
        extracted = tar.extractfile(member)
        if extracted is None:
            raise SystemExit(f"missing {member.name}")
        rels.append(rel)
        blobs[rel] = extracted.read().decode()
    return rels, blobs


def dist_problems(dist: str | Path, version: str) -> list[str]:
    folder = Path(dist)
    wheels = list(folder.glob("*.whl"))
    sdists = list(folder.glob("*.tar.gz"))
    if len(wheels) != 1 or len(sdists) != 1:
        raise SystemExit(f"want one wheel and one sdist, got {wheels} {sdists}")
    found: list[str] = []
    with zipfile.ZipFile(wheels[0]) as zipped:
        names = [n for n in zipped.namelist() if not n.endswith("/")]
        found.extend(f"forbidden: {n}" for n in names if forbidden(n))

        def read(name: str, archive: zipfile.ZipFile = zipped) -> str:
            return archive.read(name).decode()

        found.extend(wheel_problems(names, read, version))
    with tarfile.open(sdists[0]) as tar:
        rels, blobs = sdist_members(tar, version)
        found.extend(f"forbidden: {n}" for n in rels if forbidden(n))
        found.extend(sdist_problems(rels, blobs.__getitem__, version))
    return found


def release_problem(version: str, day: str) -> str | None:
    if re.fullmatch(re.escape(day) + r"(\.post[1-9][0-9]*)?", version):
        return None
    return f"{version} is not {day} or {day}.postN"


def run(*args: str, cwd: str | None = None, env: dict[str, str] | None = None) -> None:
    subprocess.run([sys.executable, *args], check=True, cwd=cwd, env=env)


def build(src: str, version: str, day: str | None = None) -> list[str]:
    if day is not None:
        problem = release_problem(version, day)
        if problem:
            return [problem]
    tree = Path(src)
    version_file = tree / "src" / "looprail" / "_version.py"
    text = version_file.read_text()
    if UNSTAMPED not in text:
        return [f"{version_file} has no {UNSTAMPED} literal to stamp"]
    version_file.write_text(text.replace(UNSTAMPED, f'__version__ = "{version}"'))
    dist = tree / "dist"
    run("-m", "build", "--no-isolation", "--sdist", "--outdir", str(dist), str(tree))
    sdists = list(dist.glob("*.tar.gz"))
    if len(sdists) != 1:
        return [f"want one sdist, got {sdists}"]
    run("-m", "build", "--no-isolation", "--wheel", "--outdir", str(dist), str(sdists[0]))
    found = dist_problems(dist, version)
    if found:
        return found
    with tempfile.TemporaryDirectory() as away:
        site = Path(away) / "site"
        wheel = next(dist.glob("*.whl"))
        run("-m", "pip", "install", "--no-index", "--no-deps", "--target", str(site), str(wheel))
        env = dict(os.environ, PYTHONPATH=str(site), HOME=away)
        run("-P", "-c", SMOKE, version, cwd=away, env=env)
    return []


def main(argv: list[str]) -> int:
    if len(argv) == 4 and argv[0] == "files":
        found = tree_problems(argv[1], argv[2], argv[3])
    elif len(argv) in (3, 4) and argv[0] == "build":
        found = build(*argv[1:])
    elif len(argv) == 3 and argv[0] == "dist":
        found = dist_problems(argv[1], argv[2])
    else:
        print(__doc__, file=sys.stderr)
        return 2
    if found:
        print("\n".join(found))
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
