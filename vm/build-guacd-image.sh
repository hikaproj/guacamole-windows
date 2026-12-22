#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Build the guacd appliance for GuacWin (Linux or macOS build machine).
#
# Two modes:
#
#   ./vm/build-guacd-image.sh            # 通常: Alpine netboot を基にした initramfs
#   ./vm/build-guacd-image.sh --offline  # オフライン: guacd を initramfs に同梱
#
# The appliance is a single initramfs image plus the Alpine kernel:
#
#   runtime/vm/vmlinuz-virt
#   runtime/vm/guacd-initramfs.cpio.gz
#
# QEMU boots it with 127.0.0.1:34822 forwarded to the guest's guacd. The normal
# image installs guacamole-server from the official Alpine repository at boot
# (about 30 seconds, needs internet). The --offline image already contains guacd,
# starts in a couple of seconds and works without network access.
#
# No root privileges are needed: apk.static is used in --usermode, and the cpio
# archives are produced by vm/cpio_tool.py (Python standard library only).
# ---------------------------------------------------------------------------
set -euo pipefail

VERSION="$(tr -d ' \t\r\n' < "$(cd "$(dirname "$0")/.." && pwd)/VERSION")"
ALPINE_BRANCH="${ALPINE_BRANCH:-v3.25}"
ALPINE_VERSION="${ALPINE_VERSION:-3.25.0}"
MIRROR="${GUACWIN_ALPINE_MIRROR:-https://dl-cdn.alpinelinux.org/alpine}"
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
VM_DIR="${ROOT_DIR}/runtime/vm"
CACHE_DIR="${ROOT_DIR}/runtime/cache"
WORK_DIR=""
OFFLINE=0
FORCE=0

usage() {
    sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//'
    exit 0
}

for arg in "$@"; do
    case "$arg" in
        --offline) OFFLINE=1 ;;
        --force) FORCE=1 ;;
        --root) shift; ROOT_DIR="$1" ;;
        -h|--help) usage ;;
        *) echo "不明なオプション: $arg" >&2; exit 2 ;;
    esac
done

log() { printf '[build-guacd-image] %s\n' "$*"; }
die() { printf '[build-guacd-image] ERROR: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "$1 が見つかりません"; }

need curl
need python3
[ "$(uname -s)" = "Linux" ] || log "注意: Linux 以外では apk.static が動作しない場合があります"

mkdir -p "$VM_DIR" "$CACHE_DIR"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/guacwin-appliance.XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

fetch() {
    local url="$1" dest="$2"
    if [ -s "$dest" ] && [ "$FORCE" -eq 0 ]; then
        log "取得済み: $(basename "$dest")"
        return 0
    fi
    log "ダウンロード: $url"
    curl -fsSL --retry 3 --connect-timeout 20 -o "${dest}.part" "$url" || die "ダウンロード失敗: $url"
    mv "${dest}.part" "$dest"
}

# --- 1. Alpine kernel and initramfs ---------------------------------------
KERNEL="${VM_DIR}/vmlinuz-virt"
BASE_INITRD="${CACHE_DIR}/initramfs-virt.base"

fetch "${MIRROR}/${ALPINE_BRANCH}/releases/x86_64/netboot/vmlinuz-virt" "$KERNEL"
fetch "${MIRROR}/${ALPINE_BRANCH}/releases/x86_64/netboot/initramfs-virt" "$BASE_INITRD"

# --- 2. unpack the official initramfs -------------------------------------
log "initramfs-virt を展開しています"
ROOTFS="${WORK_DIR}/rootfs"
mkdir -p "$ROOTFS"
python3 "${ROOT_DIR}/vm/cpio_tool.py" unpack "$BASE_INITRD" "$ROOTFS"

# --- 3. optionally pre-install guacamole-server ---------------------------
if [ "$OFFLINE" -eq 1 ]; then
    APK_STATIC="${CACHE_DIR}/apk.static"
    if [ ! -s "$APK_STATIC" ]; then
        log "apk-tools-static を取得しています"
        INDEX="${WORK_DIR}/index.html"
        curl -fsSL --retry 3 -o "$INDEX" "${MIRROR}/${ALPINE_BRANCH}/main/x86_64/" || die "パッケージ一覧の取得に失敗しました"
        PKG="$(grep -o 'apk-tools-static-[0-9][^"<]*\.apk' "$INDEX" | sort -u | tail -1)"
        [ -n "$PKG" ] || die "apk-tools-static のファイル名を特定できませんでした"
        curl -fsSL --retry 3 -o "${WORK_DIR}/apk-tools.apk" "${MIRROR}/${ALPINE_BRANCH}/main/x86_64/${PKG}" || die "apk-tools-static の取得に失敗しました"
        tar -xzf "${WORK_DIR}/apk-tools.apk" -C "$WORK_DIR" sbin/apk.static || die "apk-tools-static の展開に失敗しました"
        cp "${WORK_DIR}/sbin/apk.static" "$APK_STATIC"
        chmod +x "$APK_STATIC"
    fi

    log "guacamole-server を rootfs に導入しています (${ALPINE_BRANCH})"
    KEYS="${ROOTFS}/etc/apk/keys"
    mkdir -p "$KEYS"
    if ! ls "$KEYS"/*.rsa.pub >/dev/null 2>&1; then
        # Alpine's initramfs ships the keys; if a future image does not, install
        # the alpine-keys package the same way.
        log "Alpine の署名キーを取得しています"
        KPKG="$(curl -fsSL "${MIRROR}/${ALPINE_BRANCH}/main/x86_64/" | grep -o 'alpine-keys-[0-9][^"<]*\.apk' | sort -u | tail -1)"
        [ -n "$KPKG" ] || die "alpine-keys が見つかりません"
        curl -fsSL -o "${WORK_DIR}/keys.apk" "${MIRROR}/${ALPINE_BRANCH}/main/x86_64/${KPKG}"
        tar -xzf "${WORK_DIR}/keys.apk" -C "${WORK_DIR}/keys" 2>/dev/null || {
            mkdir -p "${WORK_DIR}/keys"
            tar -xzf "${WORK_DIR}/keys.apk" -C "${WORK_DIR}/keys"
        }
        cp "${WORK_DIR}/keys/etc/apk/keys/"*.rsa.pub "$KEYS/"
    fi

    "$APK_STATIC" --usermode --root "$ROOTFS" --initdb --arch x86_64 \
        --keys-dir "$KEYS" \
        --repository "${MIRROR}/${ALPINE_BRANCH}/main" \
        --repository "${MIRROR}/${ALPINE_BRANCH}/community" \
        -U --no-scripts --no-cache add guacamole-server \
        guacamole-server-rdp guacamole-server-ssh guacamole-server-vnc dropbear \
        font-dejavu \
        || die "guacamole-server の導入に失敗しました"

    # The SSH, Telnet and Kubernetes clients draw their terminal with Pango and
    # cairo, and they refuse to start when no font is installed
    # ("Unable to set initial font"). Alpine's initramfs carries no font at all,
    # so the appliance ships DejaVu (which also provides the "monospace" family
    # fontconfig asks for).
    [ -n "$(find "${ROOTFS}/usr/share/fonts" -name '*.ttf' -print -quit 2>/dev/null)" ] \
        || die "フォントが rootfs に入っていません (SSH ターミナルが起動できません)"
    [ -x "${ROOTFS}/usr/sbin/guacd" ] || die "guacd が rootfs に入っていません"
    log "guacd: $(ls -l "${ROOTFS}/usr/sbin/guacd" | awk '{print $5}') バイト"
    [ -x "${ROOTFS}/usr/sbin/dropbear" ] || log "注意: dropbear が入っていません (一時 SSH は使えません)"
fi

# --- 4. overlay: /init and the apk repository list ------------------------
log "GuacWin の init スクリプトを組み込んでいます"
install -m 0755 "${ROOT_DIR}/vm/guacd-init.sh" "${ROOTFS}/init"

mkdir -p "${ROOTFS}/etc/apk"
{
    printf '%s/%s/main\n' "$MIRROR" "$ALPINE_BRANCH"
    printf '%s/%s/community\n' "$MIRROR" "$ALPINE_BRANCH"
} > "${ROOTFS}/etc/apk/repositories"

{
    printf 'guacwin appliance\n'
    printf 'Alpine %s\n' "$ALPINE_VERSION"
    printf 'Guacamole 1.6.0\n'
    printf 'mode %s\n' "$([ "$OFFLINE" -eq 1 ] && echo offline || echo netinstall)"
    printf 'built %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
} > "${ROOTFS}/etc/guacwin-release"

# /etc/guacwin-appliance is what the guest and the management console read: the
# version decides whether an installed appliance is replaced on upgrade.
BUILT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
{
    printf 'version=%s\n' "$VERSION"
    printf 'guacd=1.6.0\n'
    printf 'alpine=%s\n' "$ALPINE_VERSION"
    printf 'mode=%s\n' "$([ "$OFFLINE" -eq 1 ] && echo offline || echo netinstall)"
    printf 'built=%s\n' "$BUILT"
} > "${ROOTFS}/etc/guacwin-appliance"

# --- 5. pack -------------------------------------------------------------
OUT="${VM_DIR}/guacd-initramfs.cpio.gz"
log "initramfs を作成しています (展開後 $(du -sh "$ROOTFS" | cut -f1))"
python3 "${ROOT_DIR}/vm/cpio_tool.py" pack "$ROOTFS" "$OUT"

# The marker next to the initramfs is what `guacwin vm prepare` compares with the
# running version, so an older appliance is rebuilt instead of silently kept.
{
    printf 'version=%s built=%s alpine=%s guacamole=1.6.0 mode=%s\n' \
        "$VERSION" "$BUILT" "$ALPINE_VERSION" "$([ "$OFFLINE" -eq 1 ] && echo offline || echo netinstall)"
} > "${VM_DIR}/.appliance"

ls -lh "$KERNEL" "$OUT"
log "完了しました。'guacwin console' で起動できます。"
if [ "$OFFLINE" -eq 1 ]; then
    log "オフライン版: guacd は同梱済みです (起動が速く、ネットワーク不要)。"
else
    log "通常版: 初回起動時に Alpine のリポジトリから guacamole-server を導入します。"
fi
