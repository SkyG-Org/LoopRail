{
  description = "Looprails: runs looprail files";

  inputs.nixpkgs.url = "https://flakehub.com/f/NixOS/nixpkgs/0.1";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ];
      version = import ./nix/packages/version.nix self;
      vendorHash = "sha256-6lR1vW4jLx8WTu7uxnYrKGbndL/oMsJz+qP39y7mEL4=";
      looprail = import ./nix/packages/looprail.nix { inherit nixpkgs version vendorHash; src = ./looprail; };
      looprailDev = system: import ./nix/dev/looprail-dev.nix { pkgs = nixpkgs.legacyPackages.${system}; };
    in
    {
      packages = nixpkgs.lib.genAttrs systems (system: {
        looprail = looprail system;
        looprail-site = import ./nix/packages/looprail-site.nix { inherit (nixpkgs) lib; package = looprail system; };
        default = looprail system;
        looprail-dev = looprailDev system;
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

      devShells = nixpkgs.lib.genAttrs systems (system: {
        default = import ./nix/dev/shell.nix {
          inherit nixpkgs system;
          looprail = looprail system;
          looprailDev = looprailDev system;
        };
      });
    };
}
