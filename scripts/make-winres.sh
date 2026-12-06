#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Embed the Windows resources of the three GuacWin programs:
#
#   CompanyName / LegalCopyright = Hikaproj  (shown in the file properties,
#   the UAC dialog and Task Manager)
#   application icon              = assets/guacwin.ico
#   manifest                      = as invoker (launcher, tray) and
#                                   requireAdministrator (guacwin-autostart.exe)
#
# The generated rsrc_windows_amd64.syso files are committed so the normal build
# (and GitHub Actions, which does not call this script) picks them up without
# any extra tool. Run this script again after changing the version in VERSION,
# the icon or the manifest:
#
#   go install github.com/tc-hib/go-winres@latest
#   ./scripts/make-winres.sh
# ---------------------------------------------------------------------------
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT="$PWD"
VERSION="$(tr -d ' \t\r\n' < VERSION)"
GO_WINRES="${GO_WINRES:-go-winres}"

if ! command -v "$GO_WINRES" >/dev/null 2>&1; then
    if [ -x "$HOME/go/bin/go-winres" ]; then
        GO_WINRES="$HOME/go/bin/go-winres"
    else
        echo "go-winres が見つかりません: go install github.com/tc-hib/go-winres@latest" >&2
        exit 1
    fi
fi

embed() {
    local name="$1" cmd="$2"
    echo "[*] $name -> $cmd/rsrc_windows_amd64.syso"
    "$GO_WINRES" make \
        --in "build/winres/$name.json" \
        --out "$cmd/rsrc" \
        --arch amd64 \
        --product-version "$VERSION.0" \
        --file-version "$VERSION.0"
}

cd "$ROOT"
embed guacwin src/cmd/guacwin
embed guacwin-tray src/cmd/guacwin-tray
embed guacwin-autostart src/cmd/guacwin-autostart

ls -l src/cmd/*/rsrc_windows_amd64.syso
