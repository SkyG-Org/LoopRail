# Go 1.27.4, ahead of nixpkgs, which still has 1.27.3 and its GO-2026-6859 (net/http)
# vulnerability. Drop this and use pkgs.go_1_27 again once nixpkgs ships 1.27.4.
{ pkgs }:
pkgs.go_1_27.overrideAttrs (old: {
  version = "1.27.4";
  src = pkgs.fetchurl {
    url = "https://go.dev/dl/go1.27.4.src.tar.gz";
    sha256 = "73cfb8571aec0c01177687db87163d46aa20e9779672772891aa17654d9a6099";
  };
})
