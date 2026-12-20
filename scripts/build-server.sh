#!/usr/bin/env bash
# Builds the web panel and kbcloud-server for Windows x64 and Linux x64 into
# dist/ with SHA-256 checksums. SKIP_WEB=1 builds the engine only (the panel
# then answers 503; the API is unaffected).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
if [ "${SKIP_WEB:-0}" != "1" ]; then
  (cd "$ROOT/apps/web" && npm ci --no-audit --no-fund && npm run check && npm run build)
fi
cd "$ROOT/apps/server"
VERSION="${VERSION:-0.3.0-dev}"
COMMIT="$(git rev-parse --verify -q HEAD 2>/dev/null || echo unknown)"
PKG=github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo
LDFLAGS="-s -w -X $PKG.Version=$VERSION -X $PKG.Commit=$COMMIT -X $PKG.Date=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
# Public update keys to trust (ADR-0038), e.g. KBCLOUD_UPDATE_KEYS=kbup1:...; never a private key.
if [ -n "${KBCLOUD_UPDATE_KEYS:-}" ]; then
  [[ "$KBCLOUD_UPDATE_KEYS" =~ ^kbup1:[A-Za-z0-9_-]{43}(,kbup1:[A-Za-z0-9_-]{43})*$ ]] || { echo "KBCLOUD_UPDATE_KEYS: expected kbup1:... public keys" >&2; exit 1; }
  LDFLAGS="$LDFLAGS -X $PKG.UpdateKeys=$KBCLOUD_UPDATE_KEYS"
fi
OUT="$ROOT/dist"
mkdir -p "$OUT"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$OUT/kbcloud-server-$VERSION-windows-amd64.exe" ./cmd/kbcloud-server
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$OUT/kbcloud-server-$VERSION-linux-amd64" ./cmd/kbcloud-server
cd "$OUT" && sha256sum kbcloud-server-"$VERSION"-* > "SHA256SUMS-$VERSION.txt" && cat "SHA256SUMS-$VERSION.txt"
