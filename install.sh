#!/bin/sh
set -eu
repo=${1:?Pass owner/0pass}
case $(uname -s) in Darwin) os=darwin;; Linux) os=linux;; *) exit 1;; esac
case $(uname -m) in arm64|aarch64) arch=arm64;; x86_64) arch=amd64;; *) exit 1;; esac
file=0pass-$os-$arch
url=https://github.com/$repo/releases/latest/download
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
curl -fsSLO "$url/$file"
curl -fsSLO "$url/SHA256SUMS"
grep "  $file$" SHA256SUMS > check
if command -v sha256sum >/dev/null; then sha256sum -c check; else shasum -a 256 -c check; fi
dir=$HOME/.local/bin
mkdir -p "$dir"
install -m 755 "$file" "$dir/0pass"
case ":$PATH:" in
  *":$dir:"*) echo 'Run 0pass';;
  *) echo 'Add export PATH="$HOME/.local/bin:$PATH" to your shell profile, then restart your shell.';;
esac
