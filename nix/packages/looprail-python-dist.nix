# The wheels and sdist: the pure wheel, the sdist, and one platform wheel for
# each target of release-targets.json, which carries that target's CLI from
# cli, a looprail-release build. Its version is the CLI's for the same commit,
# which python-archive.py checks against the wheel's. A release takes the
# public version and the commit's day, and python-archive.py refuses a
# version that is not that day or a post of it, so a tagged build cannot
# publish a development stamp. The stamp, build, archive rules and offline
# install are python-archive.py build, the same command the python-dist
# check runs.
{ pkgs, version, pythonSrc, cli, release ? false, day ? "" }:
assert release -> day != "" || throw "looprail-python-dist: a release needs the commit's day";
let
  tools = import ./python-tools.nix { inherit pkgs; };
  archive = ../dev/python-archive.py;
  targets = builtins.fromJSON (builtins.readFile ./release-targets.json);
  targetFlags = pkgs.lib.concatMapStringsSep " " (t: "--target ${t.os}/${t.arch}") targets;
in
pkgs.stdenv.mkDerivation {
  pname = "looprail-python-dist";
  inherit version;
  src = pythonSrc;
  nativeBuildInputs = [ tools.python ];
  buildPhase = ''
    runHook preBuild
    python -P ${archive} build . "${version}" ${pkgs.lib.optionalString release ''"${day}"''} \
      --cli ${cli} --cli-version "${cli.version}" ${targetFlags}
    runHook postBuild
  '';
  installPhase = ''
    mkdir -p $out
    cp dist/*.whl dist/*.tar.gz $out/
  '';
}
