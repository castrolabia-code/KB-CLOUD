#!/usr/bin/env bash
# Builds kbcloud-server for Windows x64 and Linux x64 into dist/ with SHA-256 checksums.
set -euo pipefail
cd "$(dirname "$0")/../apps/server"
VERSION="${VERSION:-0.1.0-dev}"
COMMIT="$(git rev-parse --verify -q HEAD 2>/dev/null || echo unknown)"
PKG=github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo
LDFLAGS="-s -w -X $PKG.Version=$VERSION -X $PKG.Commit=$COMMIT -X $PKG.Date=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
OUT=../../dist
mkdir -p "$OUT"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$OUT/kbcloud-server-$VERSION-windows-amd64.exe" ./cmd/kbcloud-server
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$OUT/kbcloud-server-$VERSION-linux-amd64" ./cmd/kbcloud-server
cd "$OUT" && sha256sum kbcloud-server-"$VERSION"-* > "SHA256SUMS-$VERSION.txt" && cat "SHA256SUMS-$VERSION.txt"
