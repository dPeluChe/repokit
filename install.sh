#!/bin/sh
# Installs the latest repokit, or $REPOKIT_VERSION, in ~/.local/bin (or $REPOKIT_BIN). It changes nothing else.
set -eu

# all in a function: with a download cut short, `curl | sh` runs nothing
main() {
  repo=${REPOKIT_RELEASES:-https://github.com/dPeluChe/repokit/releases}
  if [ -n "${REPOKIT_VERSION:-}" ]; then repo=$repo/download/v${REPOKIT_VERSION#v}; else repo=$repo/latest/download; fi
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

  case $repo in
    https://*) get() { curl -fsSL --proto '=https' --tlsv1.2 "$@"; } ;;
    *) get() { curl -fsSL "$@"; } ;; # a server of one's own, as in the tests
  esac

  file=repokit_${os}_$arch.tar.gz
  tmp=$(mktemp -d)
  next=
  trap 'rm -rf "$tmp" ${next:+"$next"}' EXIT
  get "$repo/$file" -o "$tmp/$file" || { echo "could not download $repo/$file${REPOKIT_VERSION:+: is there a version $REPOKIT_VERSION?}" >&2; exit 1; }
  get "$repo/SHA256SUMS" -o "$tmp/SHA256SUMS"
  if command -v sha256sum >/dev/null 2>&1; then sum="sha256sum"; else sum="shasum -a 256"; fi
  # compared here and not with -c: the sha256sum of macOS accepts a line that it cannot read
  want=$(awk -v f="$file" '$2 == f { print $1; exit }' "$tmp/SHA256SUMS")
  got=$($sum <"$tmp/$file")
  [ -n "$want" ] && [ "${got%% *}" = "$want" ] || { echo "the download does not match its checksum" >&2; exit 1; }

  mkdir -p "$bin"
  tar -xzf "$tmp/$file" -C "$tmp" repokit
  # the hooks of every repo call this file: the copy goes next to it, and the rename is all or nothing
  next=$(mktemp "$bin/.repokit-XXXXXX")
  cat "$tmp/repokit" >"$next"
  chmod 755 "$next"
  mv -f "$next" "$bin/repokit"
  next=
  echo "repokit $("$bin/repokit" version) in $bin"
  case ":$PATH:" in
    *":$bin:"*) echo "Next: repokit install --agents" ;;
    *) echo "Add $bin to your PATH, then: repokit install --agents" ;;
  esac
}

main
