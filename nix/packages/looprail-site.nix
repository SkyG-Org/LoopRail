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
  installPhase = ''
    mkdir -p "$out"
    cp ${../../docs/looprail.html} "$out/index.html"
    cp ${./install.sh} "$out/install.sh"
    mv dist "$out/downloads"
  '';
  # The Go linker already stripped each executable for its target.
  dontFixup = true;
})
