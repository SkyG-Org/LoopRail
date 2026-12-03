#!/bin/sh
set -eu

install_looprail() {
  case "$(uname -s)/$(uname -m)" in
    Linux/x86_64) binary=looprail-linux-amd64 ;;
    Linux/aarch64|Linux/arm64) binary=looprail-linux-arm64 ;;
    Darwin/arm64) binary=looprail-darwin-arm64 ;;
    *) echo "Unsupported platform: $(uname -s) $(uname -m)" >&2; exit 1 ;;
  esac

  destination="$HOME/.local/bin"
  mkdir -p "$destination"
  temp=$(mktemp -d "$destination/.looprail.XXXXXXXX")
  trap 'rm -rf "$temp"' EXIT
  cd "$temp"
  base=https://github.com/SkyG-Org/LoopRail/releases/latest/download
  curl -fsSLo "$binary" "$base/$binary"
  curl -fsSLo SHA256SUMS "$base/SHA256SUMS"
  awk -v name="$binary" '$2 == name { print $1 "  " name; count++ } END { exit count != 1 }' SHA256SUMS > selected.sha256
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c selected.sha256
  else
    shasum -a 256 -c selected.sha256
  fi
  chmod 755 "$binary"
  mv -f "$binary" "$destination/looprail"
  echo "Installed $destination/looprail"
}

install_looprail
