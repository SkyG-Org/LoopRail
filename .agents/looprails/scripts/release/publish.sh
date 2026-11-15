#!/bin/sh
# usage: publish.sh <notes>
L="$(gh repo view --json url --jq .url)/raw/$(git rev-parse HEAD)/assets/looprails.jpg"
N="$(printf '![LoopRails](%s)\n\n%s' "$L" "$1")"
V="$(TZ=UTC0 git log -1 --format=%cd --date=format-local:%Y.%m.%d-%H%M%S)-$(git rev-parse --short=7 HEAD)"
gh release create "looprail-$V" --target "$(git rev-parse HEAD)" --title "looprail $V" --notes "$N" --latest "$NBOT_LR_RUN_DIR"/dist/* &&
  gh release view "looprail-$V" --json url --jq '"url=" + .url' >> "$NBOT_LR_OUTPUTS"
