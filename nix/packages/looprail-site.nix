# The website, as the site generator writes it: looprail/sitegen is built as
# the looprail package builds its binary, and run on the site folder with the
# release's YYYY.M.D, which flake.nix sets as version and which each page shows
# under the wordmark. It writes index.html, docs/index.html,
# cheatsheet/index.html and guide/index.html; install.sh, the link previews'
# pictures assets/og.gif and assets/og.png and the schema, under the name its
# $id gives, go beside them. The downloads are not here: the landing page and install.sh
# fetch them from the latest GitHub release.
{ pkgs, version, vendorHash }:
let
  lib = pkgs.lib;
  schema = ../../looprail/looprail.schema.json;
  schemaName = baseNameOf (builtins.fromJSON (builtins.readFile schema))."$id";
  # The generator reads the site folder, whose guides are site/mds/, and,
  # beside it, the examples of docs/ and the diagrams of assets/, so the
  # build gets the whole of each folder.
  tree = lib.fileset.toSource {
    root = ../..;
    fileset = lib.fileset.unions [ ../../site ../../docs ../../assets ];
  };
  sitegen = pkgs.buildGoModule.override { go = import ./go.nix { inherit pkgs; }; } {
    pname = "looprail-sitegen";
    inherit version vendorHash;
    src = ../../looprail;
    subPackages = [ "sitegen" ];
    env.CGO_ENABLED = "0";
    doCheck = false;
    # The Go the generator draws on embeds the pages' compiled TypeScript,
    # which Git does not track.
    postConfigure = ''
      go generate ./...
    '';
    nativeBuildInputs = [ pkgs.typescript ];
  };
in
pkgs.runCommandLocal "looprail-site" { } ''
  ${sitegen}/bin/sitegen --version "${version}" --site ${tree}/site --out "$out"
  cp ${./install.sh} "$out/install.sh"
  cp ${../../assets/og.gif} "$out/og.gif"
  cp ${../../assets/og.png} "$out/og.png"
  cp ${schema} "$out/${schemaName}"
''
