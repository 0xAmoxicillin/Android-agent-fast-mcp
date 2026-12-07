#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
OUT="$ROOT/npm/dist"
rm -rf "$OUT"
mkdir -p "$OUT"

build() {
  local os="$1" arch="$2" cmd="$3"
  local ext=""
  if [ "$os" = "windows" ]; then ext=".exe"; fi
  GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags '-s -w' \
    -o "$OUT/${cmd}-${os}-${arch}${ext}" "$ROOT/cmd/${cmd}"
  if [ "$os" != "windows" ]; then chmod 755 "$OUT/${cmd}-${os}-${arch}"; fi
}

for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64; do
  os="${target%/*}"
  arch="${target#*/}"
  build "$os" "$arch" aam-mcp
  build "$os" "$arch" aam-helper
done

cp "$ROOT/bin/aam-a11y-helper.apk" "$OUT/aam-a11y-helper.apk"
echo "npm binaries:"
ls -lh "$OUT"
