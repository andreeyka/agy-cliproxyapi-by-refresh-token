#!/usr/bin/env bash
# Run on Linux amd64 after a GoReleaser snapshot.
set -euo pipefail

cd dist/release
version=$(jq -er .version metadata.json)
prefix="agygate-v$version"
sha256sum --check SHA256SUMS
test "$(wc -l < SHA256SUMS)" -eq 9

for arch in amd64 arm64; do
  for os in darwin linux; do
    archive="$prefix-$os-$arch.tar.gz"
    tar -tzf "$archive" | grep -Fx agygate
  done
  deb="$prefix-linux-$arch.deb"
  test "$(dpkg-deb -f "$deb" Architecture)" = "$arch"
  test -s "$prefix-linux-$arch.rpm"
done
python3 -m zipfile -l "$prefix-windows-amd64.zip" | awk '{print $1}' | grep -Fx agygate.exe

work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
tar -xzf "$prefix-linux-amd64.tar.gz" -C "$work" agygate
dpkg-deb -x "$prefix-linux-amd64.deb" "$work/deb"
cmp "$work/agygate" "$work/deb/usr/bin/agygate"
test "$("$work/agygate" --version)" = "AgyGate $version"
