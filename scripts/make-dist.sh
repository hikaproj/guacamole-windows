#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Build every GuacWin release artifact on Linux or macOS:
#
#   dist/guacwin.exe             cross compiled launcher
#   dist/guacwin-tray.exe        tray build
#   dist/GuacWin-Setup.exe       NSIS installer (needs makensis)
#   dist/GuacWin-Installer.zip   installer payload + scripts
#   dist/GuacWin-Portable.zip    portable edition
#   dist/GuacWin-Full-Source.zip complete source tree
#
# Usage: ./scripts/make-dist.sh [--skip-exe] [--skip-installer]
# ---------------------------------------------------------------------------
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT="$PWD"
DIST="$ROOT/dist"
PAYLOAD="$DIST/payload"
VERSION="$(cat VERSION 2>/dev/null || echo 1.0.0)"
SKIP_EXE=0
SKIP_NSIS=0

for arg in "$@"; do
    case "$arg" in
        --skip-exe) SKIP_EXE=1 ;;
        --skip-installer) SKIP_NSIS=1 ;;
        -h|--help) sed -n '2,15p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
        *) echo "unknown option: $arg" >&2; exit 2 ;;
    esac
done

log() { printf '\n[*] %s\n' "$*"; }
die() { printf '[NG] %s\n' "$*" >&2; exit 1; }

mkdir -p "$DIST"

if [ "$SKIP_EXE" -eq 0 ]; then
    log "実行ファイルをビルドしています (Windows/amd64)"
    VERSION="$VERSION" ./scripts/build-launcher.sh
fi
[ -f "$DIST/guacwin.exe" ] || die "dist/guacwin.exe がありません"

log "インストーラ用のファイルを集めています"
rm -rf "$PAYLOAD"
mkdir -p "$PAYLOAD/assets/icons" "$PAYLOAD/scripts" "$PAYLOAD/vm" "$PAYLOAD/installer" "$PAYLOAD/wiki"

cp "$DIST/guacwin.exe" "$DIST/guacwin-tray.exe" "$PAYLOAD/"
cp README.md LICENSE VERSION CHANGELOG.md THIRD-PARTY-NOTICES.md "$PAYLOAD/"
cp assets/guacwin.ico "$PAYLOAD/assets/"
cp assets/icons/*.svg "$PAYLOAD/assets/icons/"
cp scripts/fetch-runtime.ps1 scripts/build-launcher.ps1 scripts/verify-install.ps1 "$PAYLOAD/scripts/"
cp vm/guacd-init.sh vm/build-guacd-image.sh vm/start-guacd-vm.ps1 vm/stop-guacd-vm.ps1 "$PAYLOAD/vm/"
cp installer/Uninstall-GuacWin.ps1 installer/Install-GuacWin.ps1 installer/Install.cmd "$PAYLOAD/installer/"
cp wiki/*.md "$PAYLOAD/wiki/"

if [ "$SKIP_NSIS" -eq 0 ]; then
    log "インストーラをコンパイルしています"
    if [ -z "${NSISDIR:-}" ]; then
        for candidate in /usr/share/nsis "$ROOT/.build-tools/nsisroot/usr/share/nsis" /usr/local/share/nsis; do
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
    elif [ -n "${MAKENSIS:-}" ]; then
        :
    else
        MAKENSIS=""
    fi
    if [ -n "$MAKENSIS" ]; then
        "$MAKENSIS" -V2 "-DPRODUCT_VERSION=$VERSION" "-DPRODUCT_FILEVERSION=$VERSION.0" installer/guacwin.nsi
        log "dist/GuacWin-Setup.exe を作成しました"
    else
        printf '[!] makensis が見つかりません。インストーラのコンパイルを省略します。\n'
    fi
fi

log "zip を作成しています"
python3 - "$ROOT" "$DIST" "$PAYLOAD" <<'PY'
import os, sys, zipfile

root, dist, payload = sys.argv[1], sys.argv[2], sys.argv[3]

def add_tree(zf, src, prefix):
    for base, dirs, files in os.walk(src):
        dirs.sort()
        for name in sorted(files):
            full = os.path.join(base, name)
            rel = os.path.relpath(full, src).replace(os.sep, "/")
            zf.write(full, prefix + "/" + rel if prefix else rel)

def zip_dir(path, prefix, extra=()):
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
        add_tree(zf, prefix, "")
        for item in extra:
            zf.write(item, os.path.basename(item))
    size = os.path.getsize(path) / (1 << 20)
    print("    %-28s %6.1f MB" % (os.path.basename(path), size))

# Installer bundle: payload + NSIS sources + compiled setup
installer_zip = os.path.join(dist, "GuacWin-Installer.zip")
with zipfile.ZipFile(installer_zip, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    add_tree(zf, payload, "")
    for name in ("guacwin.nsi", "build-installer.ps1"):
        zf.write(os.path.join(root, "installer", name), name)
    setup = os.path.join(dist, "GuacWin-Setup.exe")
    if os.path.exists(setup):
        zf.write(setup, "GuacWin-Setup.exe")
print("    %-28s %6.1f MB" % ("GuacWin-Installer.zip", os.path.getsize(installer_zip) / (1 << 20)))

# Portable edition
portable_zip = os.path.join(dist, "GuacWin-Portable.zip")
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
print("    %-28s %6.1f MB" % ("GuacWin-Portable.zip", os.path.getsize(portable_zip) / (1 << 20)))

# Full source
source_zip = os.path.join(dist, "GuacWin-Full-Source.zip")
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
print("    %-28s %6.1f MB" % ("GuacWin-Full-Source.zip", os.path.getsize(source_zip) / (1 << 20)))
PY

if [ -s "$ROOT/runtime/vm/guacd-initramfs.cpio.gz" ] && [ -s "$ROOT/runtime/vm/vmlinuz-virt" ]; then
    log "guacd アプライアンス (ビルド済み) をまとめています"
    python3 - "$ROOT" "$DIST" <<'PY'
import os, sys, zipfile
root, dist = sys.argv[1], sys.argv[2]
out = os.path.join(dist, "GuacWin-Guacd-Appliance.zip")
readme = """GuacWin guacd appliance (prebuilt)

  vmlinuz-virt               Alpine netboot kernel
  guacd-initramfs.cpio.gz    Alpine RAM disk with guacamole-server baked in

使い方: この 2 ファイルを GuacWin の runtime\\vm\\ に展開し、
        設定の「guacd を initramfs に同梱済み」を有効にしてください。
        QEMU (runtime\\qemu) と JRE / Tomcat / guacamole.war は別途取得が必要です。
"""
with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    zf.write(os.path.join(root, "runtime", "vm", "vmlinuz-virt"), "runtime/vm/vmlinuz-virt")
    zf.write(os.path.join(root, "runtime", "vm", "guacd-initramfs.cpio.gz"), "runtime/vm/guacd-initramfs.cpio.gz")
    zf.writestr("README.txt", readme)
print("    %-28s %6.1f MB" % ("GuacWin-Guacd-Appliance.zip", os.path.getsize(out) / (1 << 20)))
PY
fi

log "絵文字の検査"
if python3 - "$ROOT" <<'PY'
import os, sys, unicodedata
root = sys.argv[1]
bad = []
for base, dirs, files in os.walk(root):
    dirs[:] = [d for d in dirs if d not in {".git", "runtime", "data", "dist", ".build-tools"}]
    for name in files:
        if not name.endswith((".md", ".go", ".ps1", ".sh", ".py", ".nsi", ".html", ".css", ".js",
                              ".json", ".xml", ".properties", ".bat", ".cmd", ".txt", ".svg", ".mod")):
            continue
        path = os.path.join(base, name)
        try:
            text = open(path, encoding="utf-8").read()
        except UnicodeDecodeError:
            continue
        for lineno, line in enumerate(text.splitlines(), 1):
            for ch in line:
                cp = ord(ch)
                if cp in (0xFE0F, 0x200D):
                    continue
                if (0x1F300 <= cp <= 0x1FAFF or 0x1F000 <= cp <= 0x1F2FF or
                        0x2600 <= cp <= 0x27BF or 0x2B00 <= cp <= 0x2BFF or
                        0x1F1E6 <= cp <= 0x1F1FF or cp in (0x203C, 0x2049, 0x2122, 0x2139)):
                    bad.append("%s:%d: U+%04X %s" % (os.path.relpath(path, root), lineno, cp, ch))
if bad:
    print("\n".join(bad[:40]))
    print("絵文字が %d 件見つかりました" % len(bad))
    sys.exit(1)
print("    絵文字は見つかりませんでした")
PY
then :; else die "絵文字が含まれています"; fi

rm -rf "$PAYLOAD"

log "完了しました"
ls -lh "$DIST"/*.exe "$DIST"/*.zip 2>/dev/null || true
