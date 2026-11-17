# staticcheck has to be built with the same Go as the code it reads, so
# nixpkgs' build (Go 1.26) can't check Go 1.27 code.
{ pkgs }:
pkgs.buildGoModule.override { go = import ./go.nix { inherit pkgs; }; } {
  pname = "go-tools";
  version = "2026.2.2";
  src = pkgs.fetchFromGitHub {
    owner = "dominikh";
    repo = "go-tools";
    tag = "2026.2.2";
    sha256 = "sha256-nmcXIQf9Mws4CMQDKQ1NUYHLYkm+ggSnh5sDiuvdnK4=";
  };
  vendorHash = "sha256-YC+DQZ3xjLGzhUXq/KBYhi1PGE63hBFaFor+XUZE1Ng=";
  excludedPackages = [ "website" ];
}
