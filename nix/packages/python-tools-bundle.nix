# Binaries the Python checks run. python3 is the default interpreter with
# Hatchling, build and pip. python3.11 is the minimum the package declares.
# A shell entered before shell.nix added these has none of the names on PATH,
# so the checks build this bundle from the same flake.
{ flake ? builtins.getFlake (toString ../..), system ? builtins.currentSystem }:
let
  pkgs = flake.inputs.nixpkgs.legacyPackages.${system};
  tools = import ./python-tools.nix { inherit pkgs; };
in
pkgs.runCommand "looprail-python-tools" { } ''
  mkdir -p "$out/bin"
  ln -s ${tools.python}/bin/python3 "$out/bin/python3"
  ln -s ${tools.python311}/bin/python3.11 "$out/bin/python3.11"
  ln -s ${tools.ruff}/bin/ruff "$out/bin/ruff"
  ln -s ${tools.ty}/bin/ty "$out/bin/ty"
''
