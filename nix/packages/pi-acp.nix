# pi's ACP adapter, which provider "pi" starts. It runs the pi in
# PI_ACP_PI_COMMAND, which here is the devshell's pi with Command Code's
# provider loaded, so a looprail can run a commandcode/<model> row on pi.
# The pi on PATH stays unwrapped: the pi extension's tests find its
# declarations through it.
{ pkgs }:
let
  piAcp = pkgs.buildNpmPackage rec {
    pname = "pi-acp";
    version = "0.0.35";
    src = pkgs.fetchFromGitHub {
      owner = "svkozak";
      repo = "pi-acp";
      tag = "v${version}";
      hash = "sha256-/5ga4YEi5GZ95ru+9gDpXp9iWVqmLeInIHddskO4uXg=";
    };
    npmDepsHash = "sha256-BtLtlL0zpoOzN094Wf9GZrpfQm4eVpcITzMxfEeMpKI=";
  };
  commandcode = import ./pi-commandcode-provider.nix { inherit pkgs; };
  pi = pkgs.writeShellScript "pi" ''
    exec ${pkgs.pi-coding-agent}/bin/pi -e ${commandcode}/index.ts "$@"
  '';
in
pkgs.writeShellScriptBin "pi-acp" ''
  export PI_ACP_PI_COMMAND=${pi}
  exec ${piAcp}/bin/pi-acp "$@"
''
