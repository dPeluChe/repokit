#!/bin/sh
# Installs the latest repokit in ~/.local/bin (or $REPOKIT_BIN). It changes nothing else.
set -eu

repo=https://github.com/dPeluChe/repokit/releases/latest/download
bin=${REPOKIT_BIN:-$HOME/.local/bin}
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in
  arm64 | aarch64) arch=arm64 ;;
  x86_64 | amd64) arch=amd64 ;;
  *) echo "repokit has no build for $(uname -m)" >&2; exit 1 ;;
esac
case $os in
  darwin | linux) ;;
  *) echo "repokit has no build for $os" >&2; exit 1 ;;
esac

file=repokit_${os}_$arch.tar.gz
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL "$repo/$file" -o "$tmp/$file"
curl -fsSL "$repo/SHA256SUMS" -o "$tmp/SHA256SUMS"
if command -v sha256sum >/dev/null 2>&1; then sum="sha256sum"; else sum="shasum -a 256"; fi
(cd "$tmp" && grep "  $file\$" SHA256SUMS | $sum -c - >/dev/null) || { echo "the download does not match its checksum" >&2; exit 1; }

mkdir -p "$bin"
tar -xzf "$tmp/$file" -C "$tmp" repokit
mv "$tmp/repokit" "$bin/repokit"
echo "repokit $("$bin/repokit" version) in $bin"
case ":$PATH:" in
  *":$bin:"*) echo "Next: repokit install --agents" ;;
  *) echo "Add $bin to your PATH, then: repokit install --agents" ;;
esac
