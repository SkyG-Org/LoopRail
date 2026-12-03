{ lib, package }:
let
  schemaName = baseNameOf (builtins.fromJSON (builtins.readFile ../../looprail/looprail.schema.json))."$id";
in
package.overrideAttrs (_: {
  pname = "looprail-site";
  # The guide is generated here, not committed: its generator runs from the
  # module root and reads README.md, docs/ and assets/ beside it.
  src = lib.fileset.toSource {
    root = ../..;
    fileset = lib.fileset.unions [ ../../README.md ../../docs ../../assets ../../looprail ];
  };
  modRoot = "looprail";
  # The same modules as the binary's, so the vendorHash is one.
  inherit (package) goModules;
  buildPhase = ''
    runHook preBuild
    go run ./cmd/looprail-gen -pages
    runHook postBuild
  '';
  # The landing page is the site's index; the guide it links into is served
  # beside it. The downloads are not here: the page and install.sh fetch them
  # from the latest GitHub release.
  installPhase = ''
    mkdir -p "$out/guide"
    cp ${../../site/index.html} "$out/index.html"
    cp ../docs/looprail.html "$out/guide/index.html"
    cp ${./install.sh} "$out/install.sh"
    cp looprail.schema.json "$out/${schemaName}"
  '';
  dontFixup = true;
})
