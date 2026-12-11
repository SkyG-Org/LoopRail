# Go 1.27.5, ahead of nixpkgs, which still has 1.27.4 and its GO-2026-7052,
# GO-2026-7051, GO-2026-7049 (net/http) and GO-2026-7038 (encoding/json)
# vulnerabilities. Drop this and use pkgs.go_1_27 again once nixpkgs ships 1.27.5.
{ pkgs }:
pkgs.go_1_27.overrideAttrs (old: {
  version = "1.27.5";
  src = pkgs.fetchurl {
    url = "https://go.dev/dl/go1.27.5.src.tar.gz";
    sha256 = "72b8bac669666b1a72706f0703babf8936f316183afd4cdc479adb2a59b34779";
  };
})
