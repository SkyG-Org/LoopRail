# The looprail Python library for one interpreter. flake.nix calls this through
# python3Packages.callPackage, and the overlay does the same for python.withPackages.
{ lib, buildPythonPackage, hatchling, version, pythonSrc }:
buildPythonPackage {
  pname = "looprail";
  inherit version;
  pyproject = true;
  src = pythonSrc;
  build-system = [ hatchling ];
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
    description = "Python types for the looprail standard protocol";
    license = lib.licenses.asl20;
  };
}
