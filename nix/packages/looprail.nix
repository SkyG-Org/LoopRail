# looprail for one system: it runs on laptops too, so flake.nix calls this for
# each system it builds for.
{ nixpkgs, src, version, vendorHash }:
system:
let
  p = nixpkgs.legacyPackages.${system};
in
p.buildGoModule.override { go = p.go_1_27; } {
  pname = "looprail";
  inherit version vendorHash src;
  ldflags = [ "-X main.version=${version}" ];
  subPackages = [ "." ];
  # The module path ends in LoopRail, so a main package at the module root is
  # built as bin/LoopRail. nbot and the install docs run it as looprail.
  postInstall = "mv $out/bin/LoopRail $out/bin/looprail";
  # Static, so one binary runs on any Linux.
  env.CGO_ENABLED = "0";
  doCheck = false;
  meta.mainProgram = "looprail";
}
