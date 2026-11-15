{
  description = "looprail: runs looprail files";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ];
      version = import ./nix/packages/version.nix self;
      # dependabot-vendorhash.yml rewrites this binding.
      vendorHash = "sha256-xXf4eCEZawnN8j6HhPkRXPiCJsPoG5ek/X/3P4Npz8Y=";
      looprail = import ./nix/packages/looprail.nix { inherit nixpkgs version vendorHash; src = ./looprail; };
    in
    {
      packages = nixpkgs.lib.genAttrs systems (system: {
        looprail = looprail system;
        default = looprail system;
      });

      apps = nixpkgs.lib.genAttrs systems (system: {
        looprail = {
          type = "app";
          program = "${self.packages.${system}.looprail}/bin/looprail";
          meta.description = "Run one looprail file";
        };
        default = {
          type = "app";
          program = "${self.packages.${system}.looprail}/bin/looprail";
          meta.description = "Run one looprail file";
        };
      });
    };
}
