{ package }:
let
  targets = builtins.fromJSON (builtins.readFile ./release-targets.json);
  buildTarget = { os, arch }: ''
    GOOS=${os} GOARCH=${arch} go build -ldflags="-s -w -X main.version=${package.version}" \
      -o "dist/looprail-${os}-${arch}" ./cmd/looprail
  '';
in
package.overrideAttrs (_: {
  pname = "looprail-site";
  buildPhase = ''
    runHook preBuild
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
    cp ${../../docs/looprail.html} "$out/guide/index.html"
    cp ${./install.sh} "$out/install.sh"
    mv dist "$out/downloads"
  '';
  # The Go linker already stripped each executable for its target.
  dontFixup = true;
})
