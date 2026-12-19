"""Rules for the looprail wheels and sdist. The Nix build and the python-dist
check both run this file, so the rules live in one place.

    python-archive.py files KIND ROOT VERSION
        KIND is wheel or sdist. ROOT is the extracted tree of the pure wheel,
        or of an sdist with its looprail-VERSION prefix already removed.
        Prints one problem per line.

    python-archive.py dist DIST VERSION [--cli-version V --target OS/ARCH ...]
        DIST holds the pure wheel, the sdist and one platform wheel for each
        target. Prints one problem per line.

    python-archive.py build SRC VERSION [DAY] [--cli DIR --cli-version V --target OS/ARCH ...]
        SRC is a writable copy of python/ with the license beside
        pyproject.toml. Stamps VERSION into its _version.py, builds the sdist
        and then the pure wheel from the sdist into SRC/dist. With --cli, DIR
        holds looprail-OS-ARCH, the CLI of each target, stamped V, and a
        platform wheel of each target is the pure wheel with that CLI at
        looprail/_bin/looprail. Checks them all, installs the pure wheel
        offline into a temporary target and imports it outside SRC, then, when
        a target is the host's, installs its wheel the same way and runs a
        looprail through cli_path() with no looprail on PATH. With DAY, a
        release, VERSION must be DAY or DAY.postN.

    python-archive.py said DIST --target OS/ARCH --cli-version V
        OS/ARCH is the host's. Runs `looprail version` of the CLI unpacked
        from DIST's wheel of that target, and checks it says V, and that V is
        the CLI version of the wheel's own Version, as below. Prints one
        problem per line.

A platform wheel's version is the CLI's for the same commit, without the
CLI's local +REV part, which PyPI refuses: the CLI says YYYY.M.D+REV for the
release VERSION YYYY.M.D or YYYY.M.D.postN, and YYYY.M.D-dev+REV for the
local build YYYY.M.D.dev0+gREV, as nix/packages/version.nix makes them. The
CLI has no --version flag; `looprail version` prints it. dist and build can
run only the host's CLI, so they check the CLI of another target only to
carry V; the release runs said for each target on a runner of that target.
"""

import argparse
import base64
import csv
import hashlib
import io
import os
import platform
import re
import struct
import subprocess
import sys
import tarfile
import tempfile
import zipfile
from collections.abc import Callable
from pathlib import Path

Reader = Callable[[str], str]

UNSTAMPED = '__version__ = "0.dev0"'

# The package's one runtime requirement.
REQUIREMENT = "pydantic"

BINARY = "looprail/_bin/looprail"

# The wheel tags and the executable format of each target of
# nix/packages/release-targets.json. The CLI is static, so a Linux wheel
# also carries the musllinux tag.
TARGETS: dict[str, tuple[list[str], str]] = {
    "linux/amd64": (["manylinux_2_17_x86_64", "musllinux_1_1_x86_64"], "elf-x86_64"),
    "linux/arm64": (["manylinux_2_17_aarch64", "musllinux_1_1_aarch64"], "elf-aarch64"),
    "darwin/arm64": (["macosx_11_0_arm64"], "macho-arm64"),
}

PACKAGE = {
    "looprail/__init__.py",
    "looprail/_cli.py",
    "looprail/_version.py",
    "looprail/looprail_model.py",
    "looprail/protocol.py",
    "looprail/py.typed",
}

SMOKE = """
import sys
import importlib.metadata as m
import looprail
from looprail import Looprail, cli_path
reqs = [r.split(";")[0] for r in m.requires("looprail") or []]
if len(reqs) != 1 or not reqs[0].startswith(sys.argv[2]):
    raise SystemExit("runtime requirements: %s, want only %s" % (reqs, sys.argv[2]))
if looprail.__version__ != sys.argv[1]:
    raise SystemExit("imported %s, want %s" % (looprail.__version__, sys.argv[1]))
"""

# A run of FIXTURE through the bundled CLI, which cli_path() must find.
SMOKE_CLI = """
import subprocess
import sys
from pathlib import Path
from looprail import cli_path
from looprail.protocol import DoneEvent, iter_events
site, cli_version, fixture = sys.argv[1:4]
found = cli_path()
want = Path(site) / "looprail" / "_bin" / "looprail"
if found.resolve() != want.resolve():
    raise SystemExit("cli_path() is %s, want the bundled %s" % (found, want))
said = subprocess.run([str(found), "version"], capture_output=True, text=True, check=True)
if said.stdout.split()[:1] != [cli_version]:
    raise SystemExit("the bundled CLI says %r, want %s" % (said.stdout, cli_version))
run = subprocess.run(
    [str(found), "run", "--std", "--no-notify", fixture],
    stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=300,
)
events = list(iter_events(run.stdout.splitlines()))
last = events[-1] if events else None
if run.returncode != 0 or not isinstance(last, DoneEvent) or last.end != "passed":
    raise SystemExit("the run ended %r, exit %d:\\n%s" % (last, run.returncode, run.stderr))
"""

FIXTURE = """{
  "metadata": {"spec_version": "1.2.7", "name": "smoke", "description": "Runs one step."},
  "step": {"smoke": {"kind": "shell", "description": "Does nothing.", "run": ["true"]}}
}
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
    reqs = [line.split(":", 1)[1].strip() for line in lines if line.startswith("Requires-Dist:")]
    names = [re.split(r"[^A-Za-z0-9._-]", req, maxsplit=1)[0].lower() for req in reqs]
    if names != [REQUIREMENT]:
        found.append(f"{kind} runtime requirements are {reqs}, want only {REQUIREMENT}")
    return found


def version_literal(text: str, version: str, kind: str) -> list[str]:
    if f'__version__ = "{version}"' in text:
        return []
    return [f"{kind} _version.py is not {version}"]


def wheel_problems(
    names: list[str], read: Reader, version: str, bundled: bool = False
) -> list[str]:
    ok = PACKAGE | {BINARY} if bundled else PACKAGE
    found = []
    for need in ("looprail/protocol.py", "looprail/py.typed", "looprail/_version.py"):
        if need not in names:
            found.append(f"wheel is missing {need}")
    if bundled and BINARY not in names:
        found.append(f"wheel is missing {BINARY}")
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
    ok = {"PKG-INFO", "pyproject.toml", "README.md", "LICENSE"} | {f"src/{n}" for n in PACKAGE}
    found = []
    for need in (
        "pyproject.toml",
        "README.md",
        "LICENSE",
        "src/looprail/protocol.py",
        "src/looprail/looprail_model.py",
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


def record_digest(data: bytes) -> str:
    digest = base64.urlsafe_b64encode(hashlib.sha256(data).digest()).rstrip(b"=")
    return "sha256=" + digest.decode()


def record_problems(zipped: zipfile.ZipFile) -> list[str]:
    """RECORD lists every other file of the wheel with its digest and size."""
    records = [n for n in zipped.namelist() if n.endswith(".dist-info/RECORD")]
    if len(records) != 1:
        return ["wheel has no single RECORD"]
    rows = {row[0]: row[1:] for row in csv.reader(io.StringIO(zipped.read(records[0]).decode()))}
    found = []
    for name in zipped.namelist():
        if name.endswith("/") or name == records[0]:
            continue
        data = zipped.read(name)
        if rows.get(name) != [record_digest(data), str(len(data))]:
            found.append(f"RECORD does not list {name} as it is")
    extra = sorted(set(rows) - set(zipped.namelist()))
    if extra:
        found.append("RECORD lists files the wheel lacks: " + " ".join(extra))
    return found


def wheel_tags(target: str | None) -> list[str]:
    if target is None:
        return ["py3-none-any"]
    return [f"py3-none-{tag}" for tag in TARGETS[target][0]]


def wheel_name(pure: str, target: str) -> str:
    return (
        pure.removesuffix("py3-none-any.whl") + "py3-none-" + ".".join(TARGETS[target][0]) + ".whl"
    )


def wheel_meta_problems(zipped: zipfile.ZipFile, target: str | None) -> list[str]:
    infos = [n for n in zipped.namelist() if n.endswith(".dist-info/WHEEL")]
    if len(infos) != 1:
        return ["wheel has no single WHEEL"]
    lines = zipped.read(infos[0]).decode().splitlines()
    tags = [line.split(":", 1)[1].strip() for line in lines if line.startswith("Tag:")]
    purelib = "Root-Is-Purelib: true" if target is None else "Root-Is-Purelib: false"
    found = []
    if tags != wheel_tags(target):
        found.append(f"WHEEL tags are {tags}, want {wheel_tags(target)}")
    if purelib not in lines:
        found.append(f"WHEEL lacks {purelib}")
    return found


def binary_format(data: bytes) -> str:
    if data[:4] == b"\x7fELF" and data[4:6] == b"\x02\x01":
        return {62: "elf-x86_64", 183: "elf-aarch64"}.get(
            struct.unpack_from("<H", data, 18)[0], "elf"
        )
    if len(data) >= 8 and struct.unpack_from("<I", data)[0] == 0xFEEDFACF:
        return "macho-arm64" if struct.unpack_from("<I", data, 4)[0] == 0x0100000C else "macho"
    return "unknown"


def cli_version_problem(cli_version: str, version: str) -> str | None:
    """Whether the CLI version is the one built from the commit of VERSION."""
    release = re.fullmatch(r"([0-9]+\.[0-9]+\.[0-9]+)(\.post[1-9][0-9]*)?", version)
    if release and re.fullmatch(re.escape(release[1]) + r"\+[0-9a-f]+", cli_version):
        return None
    local = re.fullmatch(r"([0-9]+\.[0-9]+\.[0-9]+)\.dev0\+(.+)", version)
    if local and cli_version.startswith(local[1] + "-dev+"):
        rev = cli_version.removeprefix(local[1] + "-dev+")
        if local[2] == ("dirty" if rev == "dirty" else "g" + rev.replace("-", ".")):
            return None
    return f"the CLI version {cli_version} is not the one of {version}"


def binary_problems(zipped: zipfile.ZipFile, target: str, cli_version: str) -> list[str]:
    if BINARY not in zipped.namelist():
        return []
    found = []
    mode = zipped.getinfo(BINARY).external_attr >> 16
    if mode & 0o170000 != 0o100000 or mode & 0o111 != 0o111:
        found.append(f"{BINARY} is not an executable file: mode {oct(mode)}")
    data = zipped.read(BINARY)
    want = TARGETS[target][1]
    if binary_format(data) != want:
        found.append(f"{BINARY} is {binary_format(data)}, want {want}")
    if cli_version.encode() not in data:
        found.append(f"{BINARY} does not carry the version {cli_version}")
    return found


def said_problems(
    dist: str | Path, target: str, cli_version: str, host: str | None = None
) -> list[str]:
    """Runs `looprail version` of the CLI unpacked from DIST's wheel for
    TARGET, which must be HOST, by default the host's. It must say
    CLI_VERSION, which must be the CLI version of the wheel's own Version."""
    host = host_target() if host is None else host
    if target not in TARGETS:
        return [f"no wheel tags for the target {target}"]
    if host != target:
        return [f"the host is {host}, so it cannot run the CLI of {target}"]
    folder = Path(dist)
    pures = list(folder.glob("*-py3-none-any.whl"))
    if len(pures) != 1:
        return [f"want one pure wheel in {folder}, got {len(pures)}"]
    path = folder / wheel_name(pures[0].name, target)
    if not path.is_file():
        return [f"{folder} has no {path.name}"]
    with zipfile.ZipFile(path) as zipped:
        if BINARY not in zipped.namelist():
            return [f"{path.name}: no {BINARY}"]
        metas = [n for n in zipped.namelist() if n.endswith(".dist-info/METADATA")]
        lines = zipped.read(metas[0]).decode().splitlines() if len(metas) == 1 else []
        versions = [
            line.removeprefix("Version: ") for line in lines if line.startswith("Version: ")
        ]
        if len(versions) != 1:
            return [f"{path.name}: METADATA has no one Version"]
        with tempfile.TemporaryDirectory() as away:
            binary = Path(away) / "looprail"
            binary.write_bytes(zipped.read(BINARY))
            binary.chmod(0o755)
            env = os.environ | {"HOME": away, "DO_NOT_TRACK": "1", "LOOPRAIL_TELEMETRY": "off"}
            said = subprocess.run(
                [str(binary), "version"], capture_output=True, text=True, env=env, cwd=away
            )
    words = said.stdout.split()
    if said.returncode != 0 or not words:
        return [f"{path.name}: looprail version exited {said.returncode}: {said.stderr.strip()}"]
    found = []
    if words[0] != cli_version:
        found.append(f"{path.name}: its CLI says {words[0]}, want {cli_version}")
    problem = cli_version_problem(words[0], versions[0])
    if problem:
        found.append(f"{path.name}: {problem}")
    return found


def shared_problems(zipped: zipfile.ZipFile, pure: zipfile.ZipFile) -> list[str]:
    """A platform wheel holds the pure wheel's files, byte for byte."""
    found = []
    for name in pure.namelist():
        if name.endswith(("/RECORD", "/WHEEL")):
            continue
        if name not in zipped.namelist() or zipped.read(name) != pure.read(name):
            found.append(f"{name} differs from the pure wheel's")
    return found


def zip_problems(path: Path, version: str, target: str | None, cli_version: str) -> list[str]:
    with zipfile.ZipFile(path) as zipped:
        names = [n for n in zipped.namelist() if not n.endswith("/")]
        found = [f"forbidden: {n}" for n in names if forbidden(n)]

        def read(name: str, archive: zipfile.ZipFile = zipped) -> str:
            return archive.read(name).decode()

        found.extend(wheel_problems(names, read, version, bundled=target is not None))
        found.extend(record_problems(zipped))
        found.extend(wheel_meta_problems(zipped, target))
        if target is not None:
            found.extend(binary_problems(zipped, target, cli_version))
    return [f"{path.name}: {problem}" for problem in found]


def dist_problems(
    dist: str | Path, version: str, targets: list[str] | None = None, cli_version: str = ""
) -> list[str]:
    targets = targets or []
    folder = Path(dist)
    pures = list(folder.glob("*-py3-none-any.whl"))
    sdists = list(folder.glob("*.tar.gz"))
    if len(pures) != 1 or len(sdists) != 1:
        raise SystemExit(f"want one pure wheel and one sdist, got {pures} {sdists}")
    want = {pures[0].name} | {wheel_name(pures[0].name, t) for t in targets}
    got = {path.name for path in folder.glob("*.whl")}
    found: list[str] = []
    if got != want:
        found.append(f"wheels are {sorted(got)}, want {sorted(want)}")
    found.extend(zip_problems(pures[0], version, None, cli_version))
    for target in targets:
        path = folder / wheel_name(pures[0].name, target)
        if not path.exists():
            continue
        found.extend(zip_problems(path, version, target, cli_version))
        with zipfile.ZipFile(path) as zipped, zipfile.ZipFile(pures[0]) as pure:
            found.extend(f"{path.name}: {p}" for p in shared_problems(zipped, pure))
    if targets:
        problem = cli_version_problem(cli_version, version)
        if problem:
            found.append(problem)
    with tarfile.open(sdists[0]) as tar:
        rels, blobs = sdist_members(tar, version)
        found.extend(f"forbidden: {n}" for n in rels if forbidden(n))
        found.extend(sdist_problems(rels, blobs.__getitem__, version))
    return found


def platform_wheel(pure: Path, binary: bytes, target: str) -> bytes:
    """The pure wheel with the CLI at looprail/_bin/looprail, its WHEEL tagged
    for TARGET and its RECORD rewritten. The same inputs give the same bytes."""
    out = io.BytesIO()
    with zipfile.ZipFile(pure) as src, zipfile.ZipFile(out, "w") as dst:
        infos = src.infolist()
        entries: list[tuple[zipfile.ZipInfo, bytes]] = []
        for info in infos:
            data = src.read(info)
            if info.filename.endswith(".dist-info/RECORD"):
                continue
            if info.filename.endswith(".dist-info/WHEEL"):
                lines = [
                    line
                    for line in data.decode().splitlines()
                    if not line.startswith("Tag:") and not line.startswith("Root-Is-Purelib:")
                ]
                lines.insert(2, "Root-Is-Purelib: false")
                lines.extend(f"Tag: {tag}" for tag in wheel_tags(target))
                data = ("\n".join(lines) + "\n").encode()
            if ".dist-info/" in info.filename and not any(i.filename == BINARY for i, _ in entries):
                entry = zipfile.ZipInfo(BINARY, date_time=infos[0].date_time)
                entry.external_attr = 0o100755 << 16
                entry.create_system = 3
                entry.compress_type = zipfile.ZIP_DEFLATED
                entries.append((entry, binary))
            entries.append((info, data))
        record = next(i.filename for i in infos if i.filename.endswith(".dist-info/RECORD"))
        lines = [f"{i.filename},{record_digest(d)},{len(d)}" for i, d in entries] + [f"{record},,"]
        entries.append((src.getinfo(record), ("\n".join(lines) + "\n").encode()))
        for info, data in entries:
            dst.writestr(info, data, compress_type=info.compress_type)
    return out.getvalue()


def host_target() -> str | None:
    system = {"Linux": "linux", "Darwin": "darwin"}.get(platform.system())
    arch = {"x86_64": "amd64", "AMD64": "amd64", "aarch64": "arm64", "arm64": "arm64"}.get(
        platform.machine()
    )
    return f"{system}/{arch}" if system and arch else None


def release_problem(version: str, day: str) -> str | None:
    if re.fullmatch(re.escape(day) + r"(\.post[1-9][0-9]*)?", version):
        return None
    return f"{version} is not {day} or {day}.postN"


def run(*args: str, cwd: str | None = None, env: dict[str, str] | None = None) -> None:
    subprocess.run([sys.executable, *args], check=True, cwd=cwd, env=env)


def without_looprail(path: str) -> str:
    """PATH with every folder that holds a looprail left out."""
    keep = [d for d in path.split(os.pathsep) if d and not (Path(d) / "looprail").exists()]
    return os.pathsep.join(keep)


def install_and_import(wheel: Path, version: str, cli_version: str = "") -> None:
    with tempfile.TemporaryDirectory() as away:
        site = Path(away) / "site"
        run("-m", "pip", "install", "--no-index", "--no-deps", "--target", str(site), str(wheel))
        env = {k: v for k, v in os.environ.items() if k not in ("LOOPRAIL_CLI", "PYTHONPATH")} | {
            "PYTHONPATH": str(site),
            "HOME": away,
            "PATH": without_looprail(os.environ.get("PATH", "")),
            "DO_NOT_TRACK": "1",
            "LOOPRAIL_TELEMETRY": "off",
        }
        run("-P", "-c", SMOKE, version, REQUIREMENT, cwd=away, env=env)
        if cli_version:
            fixture = Path(away) / "smoke.json"
            fixture.write_text(FIXTURE)
            run("-P", "-c", SMOKE_CLI, str(site), cli_version, str(fixture), cwd=away, env=env)


def build(
    src: str,
    version: str,
    day: str | None = None,
    cli: str | None = None,
    cli_version: str = "",
    targets: list[str] | None = None,
) -> list[str]:
    targets = targets or []
    if day is not None:
        problem = release_problem(version, day)
        if problem:
            return [problem]
    if (cli is None) != (not targets) or (cli is not None and not cli_version):
        return ["--cli needs --cli-version and at least one --target"]
    unknown = [t for t in targets if t not in TARGETS]
    if unknown:
        return [f"no wheel tags for the target {t}" for t in unknown]
    if targets:
        problem = cli_version_problem(cli_version, version)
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
    pure = next(dist.glob("*-py3-none-any.whl"))
    for target in targets:
        os_name, arch = target.split("/")
        binary = Path(cli or "") / f"looprail-{os_name}-{arch}"
        if not binary.is_file():
            return [f"{binary} is missing: --cli holds no CLI for {target}"]
        data = platform_wheel(pure, binary.read_bytes(), target)
        if platform_wheel(pure, binary.read_bytes(), target) != data:
            return [f"the {target} wheel is not reproducible"]
        (dist / wheel_name(pure.name, target)).write_bytes(data)
    found = dist_problems(dist, version, targets, cli_version)
    if found:
        return found
    install_and_import(pure, version)
    host = host_target()
    if host in targets:
        found = said_problems(dist, host, cli_version)
        if found:
            return found
        install_and_import(dist / wheel_name(pure.name, host), version, cli_version)
    return []


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(add_help=False)
    parser.add_argument("command", choices=["files", "dist", "build", "said"])
    parser.add_argument("args", nargs="*")
    parser.add_argument("--cli")
    parser.add_argument("--cli-version", default="")
    parser.add_argument("--target", action="append", default=[])
    try:
        opts = parser.parse_args(argv)
    except SystemExit:
        print(__doc__, file=sys.stderr)
        return 2
    args: list[str] = opts.args
    if opts.command == "files" and len(args) == 3 and not opts.target:
        found = tree_problems(*args)
    elif opts.command == "build" and len(args) in (2, 3):
        day = args[2] if len(args) == 3 else None
        found = build(args[0], args[1], day, opts.cli, opts.cli_version, opts.target)
    elif opts.command == "dist" and len(args) == 2 and opts.cli is None:
        found = dist_problems(args[0], args[1], opts.target, opts.cli_version)
    elif (
        opts.command == "said"
        and len(args) == 1
        and opts.cli is None
        and len(opts.target) == 1
        and opts.cli_version
    ):
        found = said_problems(args[0], opts.target[0], opts.cli_version)
    else:
        print(__doc__, file=sys.stderr)
        return 2
    if found:
        print("\n".join(found))
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
