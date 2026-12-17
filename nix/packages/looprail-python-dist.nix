# The wheel and sdist. A release takes the public version and the commit's
# day, and python-archive.py refuses a version that is not that day or a post
# of it, so a tagged build cannot publish a development stamp. The stamp,
# build, archive rules and offline import are python-archive.py build, the
# same command the python-dist check runs.
{ pkgs, version, pythonSrc, release ? false, day ? "" }:
assert release -> day != "" || throw "looprail-python-dist: a release needs the commit's day";
let
  tools = import ./python-tools.nix { inherit pkgs; };
  archive = ../dev/python-archive.py;
in
pkgs.stdenv.mkDerivation {
  pname = "looprail-python-dist";
  inherit version;
  src = pythonSrc;
  nativeBuildInputs = [ tools.python ];
  buildPhase = ''
    runHook preBuild
    python -P ${archive} build . "${version}" ${pkgs.lib.optionalString release ''"${day}"''}
    runHook postBuild
  '';
  installPhase = ''
    mkdir -p $out
    cp dist/*.whl dist/*.tar.gz $out/
  '';
}
