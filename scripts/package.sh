#!/usr/bin/env bash
# Builds everything that a release has besides the image, in dist/:
# archives with the program, and bundles for Claude Desktop.
# Usage: scripts/package.sh v1.2.3
set -euo pipefail
cd "$(dirname "$0")/.."
tag=${1:?usage: scripts/package.sh v1.2.3}
version=${tag#v}

rm -rf dist
mkdir dist
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os=${target%/*} arch=${target#*/}
  name=gslbme-mcp_${version}_${os}_${arch}
  program=gslbme-mcp
  platform=$os
  if [ "$os" = windows ]; then
    program=gslbme-mcp.exe
    platform=win32
  fi
  echo "$name"

  mkdir -p "$work/$name"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch \
    go build -trimpath -ldflags "-s -w -X main.version=$tag" -o "$work/$name/$program" ./cmd/gslbme-mcp
  cp LICENSE README.md "$work/$name/"
  if [ "$os" = windows ]; then
    (cd "$work" && zip -qr - "$name") > "dist/$name.zip"
  else
    tar -C "$work" -czf "dist/$name.tar.gz" "$name"
  fi

  bundle=$work/bundle-$os-$arch
  mkdir -p "$bundle/server"
  cp "$work/$name/$program" "$bundle/server/"
  cp LICENSE "$bundle/"
  sed -e "s/\"version\": \"0.0.0\"/\"version\": \"$version\"/" -e "s/PLATFORM/$platform/" \
    -e "s#server/gslbme-mcp\"#server/$program\"#" desktop/manifest.json > "$bundle/manifest.json"
  (cd "$bundle" && zip -qr - .) > "dist/$name.mcpb"
done

(cd dist && sha256sum -- * > "$work/sums" && mv "$work/sums" checksums.txt)
