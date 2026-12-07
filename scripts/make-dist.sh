#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Build every GuacWin release artifact on Linux or macOS. Every file name
# carries the version from VERSION so two releases never look alike:
#
#   dist/guacwin.exe                        cross compiled launcher
#   dist/guacwin-tray.exe                   tray build
#   dist/guacwin-autostart.exe              auto-start and service settings app
#   dist/GuacWin-Setup-<ver>.exe            NSIS installer (needs makensis)
#   dist/GuacWin-Setup-User-<ver>.exe       NSIS per-user installer (no UAC)
#   dist/GuacWin-Installer-<ver>.zip        installer payload + scripts
#   dist/GuacWin-Portable-<ver>.zip         portable edition
#   dist/GuacWin-Full-Source-<ver>.zip      complete source tree
#   dist/GuacWin-Guacd-Appliance-<ver>.zip  prebuilt guacd appliance
#
# Unversioned copies of the four archives are written as well, because the
# GitHub Actions workflow in .github/workflows/build.yml refers to those names
# when it collects build artifacts. They are never uploaded to a release.
#
# Usage: ./scripts/make-dist.sh [--skip-exe] [--skip-installer]
# ---------------------------------------------------------------------------
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT="$PWD"
DIST="$ROOT/dist"
PAYLOAD="$DIST/payload"
VERSION="$(tr -d ' \t\r\n' < VERSION)"
SKIP_EXE=0
SKIP_NSIS=0

SETUP="GuacWin-Setup-$VERSION.exe"
SETUP_USER="GuacWin-Setup-User-$VERSION.exe"
INSTALLER_ZIP="GuacWin-Installer-$VERSION.zip"
PORTABLE_ZIP="GuacWin-Portable-$VERSION.zip"
SOURCE_ZIP="GuacWin-Full-Source-$VERSION.zip"
APPLIANCE_ZIP="GuacWin-Guacd-Appliance-$VERSION.zip"

for arg in "$@"; do
    case "$arg" in
        --skip-exe) SKIP_EXE=1 ;;
        --skip-installer) SKIP_NSIS=1 ;;
        -h|--help) sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
        *) echo "unknown option: $arg" >&2; exit 2 ;;
    esac
done

log() { printf '\n[*] %s\n' "$*"; }
die() { printf '[NG] %s\n' "$*" >&2; exit 1; }

mkdir -p "$DIST"
rm -f "$DIST"/GuacWin-Setup*.exe "$DIST"/GuacWin-*.zip

if [ "$SKIP_EXE" -eq 0 ]; then
    log "実行ファイルをビルドしています (Windows/amd64)"
    VERSION="$VERSION" ./scripts/build-launcher.sh
fi
[ -f "$DIST/guacwin.exe" ] || die "dist/guacwin.exe がありません"

# The GitHub Actions workflow builds guacwin.exe and guacwin-tray.exe itself
# and then calls this script with --skip-exe. guacwin-autostart.exe is not in
# that list (the workflow may not be changed here), so it is built here when it
# is missing. The result is identical: pure Go, CGO disabled, same ldflags.
if [ ! -f "$DIST/guacwin-autostart.exe" ]; then
    log "guacwin-autostart.exe をビルドしています"
    GO="${GO:-go}" CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
        "${GO:-go}" build -trimpath \
        -ldflags "-s -w -X guacwin/src/version.Version=$VERSION -X guacwin/src/version.Commit=${COMMIT:-source} -X guacwin/src/version.Build=dist" \
        -o "$DIST/guacwin-autostart.exe" ./src/cmd/guacwin-autostart
fi
[ -f "$DIST/guacwin-autostart.exe" ] || die "dist/guacwin-autostart.exe がありません"

log "インストーラ用のファイルを集めています"
rm -rf "$PAYLOAD"
mkdir -p "$PAYLOAD/assets/icons" "$PAYLOAD/assets/diagrams" "$PAYLOAD/assets/badges" "$PAYLOAD/scripts" "$PAYLOAD/vm" "$PAYLOAD/installer" "$PAYLOAD/wiki" "$PAYLOAD/docs/i18n"

cp "$DIST/guacwin.exe" "$DIST/guacwin-tray.exe" "$DIST/guacwin-autostart.exe" "$PAYLOAD/"
cp README.md LICENSE VERSION CHANGELOG.md THIRD-PARTY-NOTICES.md "$PAYLOAD/"
cp assets/guacwin.ico "$PAYLOAD/assets/"
cp assets/icons/*.svg "$PAYLOAD/assets/icons/"
cp assets/diagrams/*.svg "$PAYLOAD/assets/diagrams/"
cp assets/badges/*.svg "$PAYLOAD/assets/badges/"
cp docs/i18n/*.md "$PAYLOAD/docs/i18n/"
cp scripts/fetch-runtime.ps1 scripts/Install-TapDriver.ps1 scripts/build-launcher.ps1 scripts/verify-install.ps1 "$PAYLOAD/scripts/"
cp vm/guacd-init.sh vm/build-guacd-image.sh vm/start-guacd-vm.ps1 vm/stop-guacd-vm.ps1 "$PAYLOAD/vm/"
cp installer/Uninstall-GuacWin.ps1 installer/Install-GuacWin.ps1 installer/Stop-GuacWinProcesses.ps1 installer/Install.cmd "$PAYLOAD/installer/"
cp wiki/*.md "$PAYLOAD/wiki/"

if [ "$SKIP_NSIS" -eq 0 ]; then
    log "インストーラをコンパイルしています"
    if [ -z "${NSISDIR:-}" ]; then
        for candidate in /usr/share/nsis "$ROOT/.build-tools/nsisroot/usr/share/nsis" /workspace/.build-tools/nsisroot/usr/share/nsis /usr/local/share/nsis; do
            if [ -d "$candidate/Stubs" ]; then
                export NSISDIR="$candidate"
                break
            fi
        done
    fi
    if command -v makensis >/dev/null 2>&1; then
        MAKENSIS="makensis"
    elif [ -x "$ROOT/.build-tools/nsisroot/usr/bin/makensis" ]; then
        MAKENSIS="$ROOT/.build-tools/nsisroot/usr/bin/makensis"
    elif [ -x "/workspace/.build-tools/nsisroot/usr/bin/makensis" ]; then
        MAKENSIS="/workspace/.build-tools/nsisroot/usr/bin/makensis"
    elif [ -n "${MAKENSIS:-}" ]; then
        :
    else
        MAKENSIS=""
    fi
    # -WX turns an NSIS warning into a failure; the release build uses it so a
    # deprecated section flag or an unquoted path cannot slip into a release.
    NSIS_FLAGS="${NSIS_FLAGS:--V2}"
    if [ -n "$MAKENSIS" ]; then
        "$MAKENSIS" $NSIS_FLAGS "-DPRODUCT_VERSION=$VERSION" "-DPRODUCT_FILEVERSION=$VERSION.0" installer/guacwin.nsi
        [ -f "$DIST/$SETUP" ] || die "dist/$SETUP が作られませんでした"
        log "dist/$SETUP を作成しました"
        log "ローカルユーザー用インストーラをコンパイルしています"
        "$MAKENSIS" $NSIS_FLAGS "-DPRODUCT_VERSION=$VERSION" "-DPRODUCT_FILEVERSION=$VERSION.0" installer/guacwin-user.nsi
        [ -f "$DIST/$SETUP_USER" ] || die "dist/$SETUP_USER が作られませんでした"
        log "dist/$SETUP_USER を作成しました"
    else
        printf '[!] makensis が見つかりません。インストーラのコンパイルを省略します。\n'
    fi
fi

log "zip を作成しています"
python3 - "$ROOT" "$DIST" "$PAYLOAD" "$VERSION" "$INSTALLER_ZIP" "$PORTABLE_ZIP" "$SOURCE_ZIP" <<'PY'
import os, sys, zipfile

root, dist, payload, version = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
installer_zip_name, portable_zip_name, source_zip_name = sys.argv[5], sys.argv[6], sys.argv[7]
setup_name = "GuacWin-Setup-" + version + ".exe"
setup_user_name = "GuacWin-Setup-User-" + version + ".exe"

def add_tree(zf, src, prefix):
    for base, dirs, files in os.walk(src):
        dirs.sort()
        for name in sorted(files):
            full = os.path.join(base, name)
            rel = os.path.relpath(full, src).replace(os.sep, "/")
            zf.write(full, prefix + "/" + rel if prefix else rel)

def report(path):
    size = os.path.getsize(path) / (1 << 20)
    print("    %-34s %6.1f MB" % (os.path.basename(path), size))

# Installer bundle: payload + NSIS sources + compiled setup
installer_zip = os.path.join(dist, installer_zip_name)
with zipfile.ZipFile(installer_zip, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    add_tree(zf, payload, "")
    for name in ("guacwin.nsi", "guacwin-user.nsi", "build-installer.ps1"):
        zf.write(os.path.join(root, "installer", name), name)
    for name in ("lang/strings.nsh",):
        zf.write(os.path.join(root, "installer", name), name)
    for name in sorted(os.listdir(os.path.join(root, "installer", "licenses"))):
        zf.write(os.path.join(root, "installer", "licenses", name), "licenses/" + name)
    for name in (setup_name, setup_user_name):
        setup = os.path.join(dist, name)
        if os.path.exists(setup):
            zf.write(setup, name)
report(installer_zip)

# Portable edition
portable_zip = os.path.join(dist, portable_zip_name)
src = os.path.join(root, "portable", "GuacWin-Portable")
with zipfile.ZipFile(portable_zip, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    add_tree(zf, src, "GuacWin-Portable")
    zf.write(os.path.join(dist, "guacwin.exe"), "GuacWin-Portable/GuacWin-Portable.exe")
    zf.write(os.path.join(dist, "guacwin-tray.exe"), "GuacWin-Portable/guacwin-tray.exe")
    zf.write(os.path.join(root, "assets", "guacwin.ico"), "GuacWin-Portable/assets/guacwin.ico")
    for name in ("fetch-runtime.ps1", "verify-install.ps1"):
        zf.write(os.path.join(root, "scripts", name), "GuacWin-Portable/scripts/" + name)
    zf.write(os.path.join(root, "LICENSE"), "GuacWin-Portable/LICENSE")
    zf.write(os.path.join(root, "THIRD-PARTY-NOTICES.md"), "GuacWin-Portable/THIRD-PARTY-NOTICES.md")
report(portable_zip)

# Full source
source_zip = os.path.join(dist, source_zip_name)
skip_dirs = {".git", "dist", "runtime", "data"}
with zipfile.ZipFile(source_zip, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    for name in sorted(os.listdir(root)):
        full = os.path.join(root, name)
        if name in skip_dirs:
            continue
        if os.path.isdir(full):
            add_tree(zf, full, "guacamole-windows-native/" + name)
        else:
            zf.write(full, "guacamole-windows-native/" + name)
report(source_zip)
PY

if [ -s "$ROOT/runtime/vm/guacd-initramfs.cpio.gz" ] && [ -s "$ROOT/runtime/vm/vmlinuz-virt" ]; then
    log "guacd アプライアンス (ビルド済み) をまとめています"
    python3 - "$ROOT" "$DIST" "$VERSION" "$APPLIANCE_ZIP" <<'PY'
import os, sys, zipfile
root, dist, version, name = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
out = os.path.join(dist, name)
readme = """GuacWin guacd appliance (prebuilt) / GuacWin """ + version + """

  vmlinuz-virt               Alpine netboot kernel
  guacd-initramfs.cpio.gz    Alpine RAM disk with guacamole-server and dropbear

使い方: この 2 ファイルを GuacWin の runtime\\vm\\ に展開し、
        設定の「guacd を initramfs に同梱済み」を有効にしてください。
        QEMU (runtime\\qemu) と JRE / Tomcat / guacamole.war は別途取得が必要です。
"""
with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    zf.write(os.path.join(root, "runtime", "vm", "vmlinuz-virt"), "runtime/vm/vmlinuz-virt")
    zf.write(os.path.join(root, "runtime", "vm", "guacd-initramfs.cpio.gz"), "runtime/vm/guacd-initramfs.cpio.gz")
    marker = os.path.join(root, "runtime", "vm", ".appliance")
    if os.path.exists(marker):
        zf.write(marker, "runtime/vm/.appliance")
    zf.writestr("README.txt", readme)
print("    %-34s %6.1f MB" % (os.path.basename(out), os.path.getsize(out) / (1 << 20)))
PY
else
    printf '[!] runtime/vm にアプライアンスがないため %s は作りません。\n' "$APPLIANCE_ZIP"
fi

log "絵文字の検査"
python3 scripts/check-emoji.py "$ROOT" || die "絵文字が含まれています"

rm -rf "$PAYLOAD"

# Compatibility copies for .github/workflows/build.yml (artifact collection
# only). Releases use the versioned names above.
if [ -f "$DIST/$SETUP" ]; then cp -f "$DIST/$SETUP" "$DIST/GuacWin-Setup.exe"; fi
if [ -f "$DIST/$SETUP_USER" ]; then cp -f "$DIST/$SETUP_USER" "$DIST/GuacWin-Setup-User.exe"; fi
for pair in "$INSTALLER_ZIP:GuacWin-Installer.zip" "$PORTABLE_ZIP:GuacWin-Portable.zip" "$SOURCE_ZIP:GuacWin-Full-Source.zip" "$APPLIANCE_ZIP:GuacWin-Guacd-Appliance.zip"; do
    from="${pair%%:*}"; to="${pair##*:}"
    if [ -f "$DIST/$from" ]; then cp -f "$DIST/$from" "$DIST/$to"; fi
done

log "完了しました"
ls -lh "$DIST"/guacwin*.exe "$DIST"/*.zip 2>/dev/null || true
