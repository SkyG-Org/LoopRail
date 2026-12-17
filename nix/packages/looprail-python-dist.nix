# The wheel and sdist. release = true rejects a development or local version,
# so a tagged build cannot publish the dev stamp. The version is an argument.
{ pkgs, version, pythonSrc, release ? false }:
let
  tools = import ./python-tools.nix { inherit pkgs; };
  public = builtins.match "([0-9]{4})\\.([1-9][0-9]?)\\.([1-9][0-9]?)(\\.post[1-9][0-9]*)?" version;
  version' =
    if release && public == null then
      throw "looprail-python-dist: a release version is YYYY.M.D or YYYY.M.D.postN, not ${version}"
    else version;
  check = pkgs.writeText "check-looprail-python-dist.py" ''
    import sys, tarfile, zipfile
    from pathlib import Path

    dist = Path(sys.argv[1])
    version = sys.argv[2]
    wheels = list(dist.glob("*.whl"))
    sdists = list(dist.glob("*.tar.gz"))
    if len(wheels) != 1 or len(sdists) != 1:
      raise SystemExit(f"want one wheel and one sdist, got {wheels} {sdists}")

    def forbidden(name):
        text = name.replace("\\", "/")
        return (
            text.endswith(".go")
            or "schema.json" in text
            or "/site/" in f"/{text}"
            or text.startswith("site/")
            or "/docs/" in f"/{text}"
            or text.startswith("docs/")
            or "looprail-gen" in text
            or "/docgen/" in f"/{text}"
            or text.startswith("docgen/")
        )

    wheel_ok = {
        "looprail/__init__.py",
        "looprail/_version.py",
        "looprail/protocol.py",
        "looprail/py.typed",
    }
    with zipfile.ZipFile(wheels[0]) as z:
        names = [n for n in z.namelist() if not n.endswith("/")]
        bad = [n for n in names if forbidden(n)]
        if bad:
            raise SystemExit("wheel holds forbidden files: " + " ".join(bad))
        missing = [n for n in ("looprail/protocol.py", "looprail/py.typed") if n not in names]
        if missing:
            raise SystemExit("wheel is missing " + " ".join(missing))
        if not any("LICENSE" in n for n in names):
            raise SystemExit("wheel is missing the license")
        unexpected = [n for n in names if n not in wheel_ok and ".dist-info/" not in n]
        if unexpected:
            raise SystemExit("unexpected wheel files: " + " ".join(unexpected))
        meta = next(n for n in names if n.endswith(".dist-info/METADATA"))
        text = z.read(meta).decode()
        if f"Version: {version}\n" not in text and f"Version: {version}\r\n" not in text:
            raise SystemExit("wheel version does not match " + version)
        if "Requires-Dist:" in text:
            raise SystemExit("wheel declares a runtime requirement")
        stamped = z.read("looprail/_version.py").decode()
        if f'__version__ = "{version}"' not in stamped:
            raise SystemExit("wheel _version.py is not " + version)

    sdist_ok = {
        "PKG-INFO",
        "pyproject.toml",
        "README.md",
        "LICENSE",
        "src/looprail/__init__.py",
        "src/looprail/_version.py",
        "src/looprail/protocol.py",
        "src/looprail/py.typed",
    }
    with tarfile.open(sdists[0]) as t:
        members = [m.name for m in t.getmembers() if m.isfile()]
        # The wheel filename replaces + with _. Hatchling may do the same to
        # the sdist directory. METADATA keeps the +.
        prefixes = tuple(
            f"looprail-{form}/" for form in {version, version.replace("+", "_")}
        )
        prefix = next(
            (
                item
                for item in prefixes
                if members and all(name.startswith(item) for name in members)
            ),
            None,
        )
        if prefix is None:
            raise SystemExit("sdist directory is not " + " or ".join(prefixes))
        rels = [m[len(prefix):] for m in members]
        bad = [n for n in rels if forbidden(n)]
        if bad:
            raise SystemExit("sdist holds forbidden files: " + " ".join(bad))
        for need in ("pyproject.toml", "README.md", "LICENSE", "src/looprail/protocol.py"):
            if need not in rels:
                raise SystemExit("sdist is missing " + need)
        if not any(n.startswith("tests/") and n.endswith(".py") for n in rels):
            raise SystemExit("sdist is missing the tests")
        unexpected = [
            n for n in rels
            if n not in sdist_ok and not (n.startswith("tests/") and n.endswith(".py"))
        ]
        if unexpected:
            raise SystemExit("unexpected sdist files: " + " ".join(unexpected))
        info = t.extractfile(prefix + "PKG-INFO").read().decode()
        if f"Version: {version}\n" not in info and f"Version: {version}\r\n" not in info:
            raise SystemExit("sdist version does not match " + version)
        if "Requires-Dist:" in info:
            raise SystemExit("sdist declares a runtime requirement")
  '';
in
pkgs.stdenv.mkDerivation {
  pname = "looprail-python-dist";
  version = version';
  src = pythonSrc;
  nativeBuildInputs = [ tools.python ];
  buildPhase = ''
    runHook preBuild
    sed -i 's|^__version__ = ".*"|__version__ = "${version'}"|' src/looprail/_version.py
    python -m build --no-isolation --sdist --outdir dist .
    python -m build --no-isolation --wheel --outdir dist dist/*.tar.gz
    python ${check} dist "${version'}"
    site=$(mktemp -d)
    home=$(mktemp -d)
    python -m pip install --no-index --no-deps --target "$site" dist/*.whl
    HOME="$home" PYTHONPATH="$site" python -P -c 'import looprail, importlib.metadata as m; reqs = m.requires("looprail"); assert not reqs, reqs; assert looprail.__version__ == "${version'}"'
    runHook postBuild
  '';
  installPhase = ''
    mkdir -p $out
    cp dist/*.whl dist/*.tar.gz $out/
  '';
}
