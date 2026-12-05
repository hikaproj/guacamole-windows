#!/bin/sh
# ---------------------------------------------------------------------------
# GuacWin guacd appliance - guest init script
#
# This script is the /init of the small Alpine Linux RAM disk that GuacWin boots
# with QEMU. It is embedded in guacd-initramfs.cpio.gz by `guacwin vm prepare`.
#
# What it does, in order:
#   1. mount the pseudo file systems the kernel expects for a userland
#   2. bring up the virtio network card with the fixed QEMU user-mode address
#   3. install the official guacamole-server package when guacd is not baked in
#   4. exec guacd in the foreground on 0.0.0.0:4822
#
# Everything is written to the serial console, which GuacWin shows in the
# management console under "ログ". No emoji, no colour codes.
# ---------------------------------------------------------------------------

PATH=/sbin:/usr/sbin:/bin:/usr/bin
export PATH

# Alpine's own initramfs /init normally runs this; GuacWin replaces /init, so
# create the busybox applet symlinks (mkdir, mount, ip, modprobe, ...) first.
# Without it the appliance cannot configure virtio-net and guacd never starts.
if [ -x /bin/busybox ]; then
    /bin/busybox --install -s 2>/dev/null || true
fi

ALPINE_BRANCH="${GUACWIN_ALPINE_BRANCH:-v3.25}"
ALPINE_MIRROR="${GUACWIN_ALPINE_MIRROR:-https://dl-cdn.alpinelinux.org/alpine}"
GUACD_PORT="${GUACWIN_GUACD_PORT:-4822}"
GUACD_LOGLEVEL="${GUACWIN_GUACD_LOGLEVEL:-info}"

log() {
    printf '[guacd-appliance] %s\n' "$*"
}

fail() {
    printf '[guacd-appliance] ERROR: %s\n' "$*"
    # Keep the VM alive so the operator can read the message on the console
    # (and in the GuacWin log pane) instead of watching it vanish.
    sleep 86400
}

mkdir -p /proc /sys /dev /dev/pts /tmp /run /var/log /etc/guacamole
mount -t proc     proc     /proc     2>/dev/null
mount -t sysfs    sysfs    /sys      2>/dev/null
mount -t devtmpfs devtmpfs /dev      2>/dev/null
[ -e /dev/null ] || mknod /dev/null c 1 3
mount -t devpts   devpts   /dev/pts  2>/dev/null
mount -t tmpfs    tmpfs    /tmp      2>/dev/null
mount -t tmpfs    tmpfs    /run      2>/dev/null
mount -t tmpfs    tmpfs    /var/log  2>/dev/null

hostname guacd

log "GuacWin guacd appliance starting"
log "kernel: $(uname -r)"

# --- network ---------------------------------------------------------------
# QEMU user-mode networking always hands out 10.0.2.15/24 with the host at
# 10.0.2.2 and its DNS proxy at 10.0.2.3. Assigning it statically removes the
# need for a DHCP client in the RAM disk.
modprobe virtio_net 2>/dev/null

ip link set lo up 2>/dev/null
ip link set eth0 up 2>/dev/null
ip addr add 10.0.2.15/24 dev eth0 2>/dev/null
ip route add default via 10.0.2.2 2>/dev/null
printf 'nameserver 10.0.2.3\n' > /etc/resolv.conf

# --- guacd -----------------------------------------------------------------
if [ ! -x /usr/sbin/guacd ]; then
    log "guacamole-server is not baked into this image; installing it now"

    printf '%s/%s/main\n%s/%s/community\n' \
        "$ALPINE_MIRROR" "$ALPINE_BRANCH" "$ALPINE_MIRROR" "$ALPINE_BRANCH" \
        > /etc/apk/repositories

    install_ok=no
    # Alpine's own initramfs already ships apk-tools and its libraries.
    if [ -x /usr/sbin/apk ]; then
        if [ ! -d /lib/apk/db ]; then
            /usr/sbin/apk --initdb --no-progress --no-cache add guacamole-server && install_ok=yes
        else
            /usr/sbin/apk --no-progress --no-cache add guacamole-server && install_ok=yes
        fi
    fi
    # Static apk is only present when the image was built with it.
    if [ "$install_ok" != yes ] && [ -x /sbin/apk.static ]; then
        log "retrying with apk.static"
        /sbin/apk.static --root / --initdb --arch x86_64 --keys-dir /etc/apk/keys \
            --repositories-file /etc/apk/repositories --no-progress \
            add guacamole-server && install_ok=yes
    fi
    if [ "$install_ok" != yes ]; then
        fail "could not install guacamole-server (check the network and the Alpine mirror)"
    fi
    log "guacamole-server installed"
fi

[ -x /usr/sbin/guacd ] || fail "guacd binary is still missing after installation"

mkdir -p /var/lib/guacd /var/run/guacd /etc/guacamole
if [ ! -e /etc/guacamole/guacd.conf ]; then
    cat > /etc/guacamole/guacd.conf <<EOF
[daemon]
pid_file = /var/run/guacd/guacd.pid
log_level = $GUACD_LOGLEVEL
EOF
fi

log "starting guacd on 0.0.0.0:$GUACD_PORT (log level $GUACD_LOGLEVEL)"
exec /usr/sbin/guacd -f -b 0.0.0.0 -l "$GUACD_PORT" -L "$GUACD_LOGLEVEL"
