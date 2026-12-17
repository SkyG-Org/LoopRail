# Command Code's CLI, `cmd`, whose `cmd acp` is the ACP harness the repo's
# operators run on. It is unfree and published only as a built npm package
# with no lockfile, so command-code-lock.json is one generated from its
# package.json, less the optional @vscode/ripgrep, whose install downloads
# rg: cmd falls back to the rg on PATH, which the wrapper puts there.
# To upgrade: bump version and hash, regenerate the lockfile with
# `npm install --package-lock-only --ignore-scripts` from the package's
# package.json with the same keys deleted, and refresh npmDepsHash.
{ pkgs }:
let
  helper = import ./agent-home-wrapper.nix { inherit pkgs; };
  unwrapped = pkgs.buildNpmPackage rec {
    pname = "command-code";
    version = "1.93.5";
    src = pkgs.fetchurl {
      url = "https://registry.npmjs.org/command-code/-/command-code-${version}.tgz";
      hash = "sha512-5+gVtextr7hxEFrnF9mhfJMNLTWJ2gjh8SzG3KtC7eR2N+1huDHM7nEfiKtRed+wKMRhnkkip0f7s8/OxsB6yg==";
    };
    postPatch = ''
      ${pkgs.jq}/bin/jq 'del(.optionalDependencies, .devDependencies, .scripts)' package.json > package.json.new
      mv package.json.new package.json
      cp ${./command-code-lock.json} package-lock.json
    '';
    npmDepsHash = "sha256-31DUBfsBQZVfKamjptZlRhRHPnF1ZyUWTpuA46nVR4c=";
    npmFlags = [ "--ignore-scripts" ];
    dontNpmBuild = true;
    nativeBuildInputs = [ pkgs.makeWrapper ];
    postFixup = ''
      for bin in $out/bin/*; do
        wrapProgram "$bin" --prefix PATH : ${pkgs.ripgrep}/bin
      done
    '';
    meta.license = pkgs.lib.licenses.unfree;
  };
in
helper.wrapPackageBins {
  name = "command-code";
  pkg = unwrapped;
  subdir = "commandcode";
}
