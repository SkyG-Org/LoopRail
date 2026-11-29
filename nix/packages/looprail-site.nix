{ lib, package }:
let
  targets = builtins.fromJSON (builtins.readFile ./release-targets.json);
  schemaName = baseNameOf (builtins.fromJSON (builtins.readFile ../../looprail/looprail.schema.json))."$id";
  buildTarget = { os, arch }: ''
    GOOS=${os} GOARCH=${arch} go build -ldflags="-s -w -X main.version=${package.version}" \
      -o "dist/looprail-${os}-${arch}" ./cmd/looprail
  '';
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
    mkdir -p dist
    ${builtins.concatStringsSep "\n" (map buildTarget targets)}
    (cd dist && sha256sum looprail-* > SHA256SUMS)
    runHook postBuild
  '';
  # The landing page is the site's index; the guide it links into is served
  # beside it, and install.sh holds the site's address.
  installPhase = ''
    mkdir -p "$out/guide"
    cp ${../../site/index.html} "$out/index.html"
    cp ../docs/looprail.html "$out/guide/index.html"
    cp ${./install.sh} "$out/install.sh"
    cp looprail.schema.json "$out/${schemaName}"
    mv dist "$out/downloads"
  '';
  # The Go linker already stripped each executable for its target.
  dontFixup = true;
})
