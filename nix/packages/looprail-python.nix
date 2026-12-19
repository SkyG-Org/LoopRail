# The looprail Python library for one interpreter. flake.nix calls this through
# python3Packages.callPackage, and the overlay does the same for python.withPackages.
# It is the pure package, with no CLI of its own: cli_path() finds the looprail
# package on PATH.
{ lib, buildPythonPackage, hatchling, pydantic, version, pythonSrc }:
buildPythonPackage {
  pname = "looprail";
  inherit version;
  pyproject = true;
  src = pythonSrc;
  build-system = [ hatchling ];
  dependencies = [ pydantic ];
  # Stamp the copy Nix unpacked. The checkout's _version.py stays 0.dev0.
  preBuild = ''
    sed -i 's|^__version__ = ".*"|__version__ = "${version}"|' src/looprail/_version.py
  '';
  pythonImportsCheck = [ "looprail" ];
  # doCheck is excluded and, when false, turns the install check off too.
  # The default leaves the install check on. This phase replaces it.
  installCheckPhase = ''
    runHook preInstallCheck
    python -m unittest discover -s tests -t tests
    runHook postInstallCheck
  '';
  meta = {
    description = "Run looprails from Python: the standard protocol's types and a model of a looprail file";
    license = lib.licenses.asl20;
  };
}
