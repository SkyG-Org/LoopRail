# Command Code's provider for pi, a pi extension. It has no dependencies of
# its own: pi supplies the @earendil-works packages it imports.
{ pkgs }:
pkgs.fetchFromGitHub {
  owner = "patlux";
  repo = "pi-commandcode-provider";
  tag = "v0.8.8";
  hash = "sha256-xAlW8GOibuKyoZQn2tH/ltLY00DvTPc62XW5GgM68IA=";
}
