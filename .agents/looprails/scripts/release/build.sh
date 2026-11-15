#!/bin/sh
# usage: build.sh
# Builds the static binaries as looprail-release.yml does, with SHA256SUMS.
set -e
nix build .#looprail --out-link "$NBOT_LR_RUN_DIR/looprail"
"$NBOT_LR_RUN_DIR/looprail/bin/looprail" version
V="$(TZ=UTC0 git log -1 --format=%cd --date=format-local:%Y.%m.%d-%H%M%S)-$(git rev-parse --short=7 HEAD)"
D="$NBOT_LR_RUN_DIR/dist"
rm -rf "$D"
mkdir -p "$D"
nix develop -c sh -c 'for t in linux/amd64 linux/arm64 darwin/arm64; do
  o=${t%/*} a=${t#*/}
  CGO_ENABLED=0 GOOS="$o" GOARCH="$a" go -C looprail build -trimpath -ldflags "-s -w -X main.version='"$V"'" -o "'"$D"'/looprail-$o-$a" . || exit 1
done'
(cd "$D" && sha256sum looprail-* > SHA256SUMS)
