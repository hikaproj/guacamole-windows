#!/usr/bin/env bash
# Build GuacWin for Windows from Linux or macOS (cross compilation).
#
#   ./scripts/build-launcher.sh              # builds dist/guacwin.exe, guacwin-tray.exe, guacwin-autostart.exe
#   VERSION=1.0.1 ./scripts/build-launcher.sh
#
# Requires Go 1.21 or newer. No cgo, no MinGW: the launcher only uses the
# standard library, so GOOS=windows GOARCH=amd64 is enough.
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT="$PWD"
VERSION="${VERSION:-$(cat VERSION 2>/dev/null || echo 1.0.0)}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo source)}"
DIST="$ROOT/dist"

GO="${GO:-go}"
export CGO_ENABLED=0
export GOOS=windows
export GOARCH="${GOARCH:-amd64}"

echo "GuacWin $VERSION ($COMMIT) を Windows/$GOARCH 向けにビルドします"

mkdir -p "$DIST"

LDFLAGS="-s -w -X guacwin/src/version.Version=$VERSION -X guacwin/src/version.Commit=$COMMIT -X guacwin/src/version.Build=cross"

"$GO" build -trimpath -ldflags "$LDFLAGS" -o "$DIST/guacwin.exe" ./src/cmd/guacwin
"$GO" build -trimpath -ldflags "$LDFLAGS" -o "$DIST/guacwin-tray.exe" ./src/cmd/guacwin-tray
"$GO" build -trimpath -ldflags "$LDFLAGS" -o "$DIST/guacwin-autostart.exe" ./src/cmd/guacwin-autostart

ls -l "$DIST"/guacwin*.exe
echo "完了: $DIST/guacwin.exe, guacwin-tray.exe, guacwin-autostart.exe"
