# looprail for one system: it runs on laptops too, so flake.nix calls this for
# each system it builds for.
{ nixpkgs, src, version, vendorHash }:
system:
let
  p = nixpkgs.legacyPackages.${system};
in
p.buildGoModule.override { go = import ./go.nix { pkgs = p; }; } {
  pname = "looprail";
  inherit version vendorHash src;
  ldflags = [ "-X main.version=${version}" ];
  subPackages = [ "cmd/looprail" ];
  # Static, so one binary runs on any Linux.
  env.CGO_ENABLED = "0";
  doCheck = false;
  meta.mainProgram = "looprail";
}
