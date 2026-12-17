# The wheel and sdist. A release takes the public version and the commit's
# day, and refuses a version whose date is not that day, so a tagged build
# cannot publish a development stamp. The archive rules are python-archive.py,
# the same file the python-dist check runs.
{ pkgs, version, pythonSrc, release ? false, day ? "" }:
let
  tools = import ./python-tools.nix { inherit pkgs; };
  public = builtins.match "([0-9]{4})\\.([1-9][0-9]?)\\.([1-9][0-9]?)(\\.post[1-9][0-9]*)?" version;
  dated = if public == null then "" else "${builtins.elemAt public 0}.${builtins.elemAt public 1}.${builtins.elemAt public 2}";
  version' =
    if !release then version
    else if day == "" then
      throw "looprail-python-dist: a release needs the commit's day"
    else if public == null || dated != day then
      throw "looprail-python-dist: ${version} is not ${day} or ${day}.postN"
    else version;
  archive = ../dev/python-archive.py;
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
    python ${archive} dist dist "${version'}"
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
