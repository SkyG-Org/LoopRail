{
  description = "Looprails: runs looprail files";

  inputs.nixpkgs.url = "https://flakehub.com/f/NixOS/nixpkgs/0.1";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ];
      versions = import ./nix/packages/version.nix self;
      vendorHash = "sha256-BT4qoA7TB812qd++qTGmiGYxWuVjA6o4Cx/b2A4saDE=";
      looprail = import ./nix/packages/looprail.nix { inherit nixpkgs vendorHash; version = versions.dev; src = ./looprail; };
      looprailRelease = system: import ./nix/packages/looprail-release.nix { package = looprail system; version = versions.stable; };
      looprailDev = system: import ./nix/dev/looprail-dev.nix { pkgs = nixpkgs.legacyPackages.${system}; };
    in
    {
      packages = nixpkgs.lib.genAttrs systems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          pythonSrc = import ./nix/packages/looprail-python-src.nix { inherit pkgs; root = ./.; };
        in
        {
          looprail = looprail system;
          looprail-release = looprailRelease system;
          looprail-site = import ./nix/packages/looprail-site.nix { inherit vendorHash pkgs; version = versions.day; };
          looprail-python = pkgs.python3Packages.callPackage ./nix/packages/looprail-python.nix {
            version = versions.python;
            inherit pythonSrc;
          };
          # The platform wheels carry the dev CLI of each release target.
          looprail-python-dist = import ./nix/packages/looprail-python-dist.nix {
            inherit pkgs pythonSrc;
            version = versions.python;
            cli = import ./nix/packages/looprail-release.nix { package = looprail system; version = versions.dev; };
          };
          default = looprail system;
          looprail-dev = looprailDev system;
        });

      # Not applied to this flake's nixpkgs: a consumer's python.withPackages
      # can take looprail. The package outputs above call the derivation directly.
      overlays.default = final: prev: {
        pythonPackagesExtensions = prev.pythonPackagesExtensions ++ [
          (pyFinal: pyPrev: {
            looprail = pyFinal.callPackage ./nix/packages/looprail-python.nix {
              version = versions.python;
              pythonSrc = import ./nix/packages/looprail-python-src.nix { pkgs = prev; root = ./.; };
            };
          })
        ];
      };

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
