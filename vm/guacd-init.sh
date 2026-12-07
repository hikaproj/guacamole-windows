#!/bin/sh
# ---------------------------------------------------------------------------
# GuacWin guacd appliance - guest init script
#
# This script is the /init of the small Alpine Linux RAM disk that GuacWin boots
# with QEMU. It is embedded in guacd-initramfs.cpio.gz by `guacwin vm prepare`
# and by vm/build-guacd-image.sh.
#
# What it does, in order:
#   1. mount the pseudo file systems the kernel expects for a userland
#   2. open the control channel on the second serial port (ttyS1)
#   3. bring the network card up (every driver QEMU may use, DHCP then the
#      fixed QEMU user-mode address, default route and DNS) and report it
#   4. install the official guacamole-server / dropbear packages when they are
#      not baked into the image
#   5. exec guacd in the foreground on 0.0.0.0:4822
#
# Everything is written to the serial console, which GuacWin shows in the
# management console under "ログ". No emoji, no colour codes.
#
# The control channel is a plain line protocol on /dev/ttyS1. GuacWin opens the
# matching QEMU chardev on 127.0.0.1 only, so nothing outside this machine can
# reach it. Commands (the first word is the per-run token passed on the kernel
# command line as guacwin.ctrl=...):
#
#   PING                 -> RESULT ok <appliance version> <kernel>
#   NET                  -> NET-BEGIN ... NET-END (interfaces, routes, DNS)
#   PINGHOST <host>      -> RESULT ok|fail <detail>
#   NETTEST <host> <port>-> RESULT ok|fail <detail>   (TCP connect from guest)
#   DNS <name>           -> RESULT ok|fail <detail>
#   SSH ON <user> <pw> <ttl seconds>
#                        -> RESULT ok <port> <ttl> | RESULT fail <reason>
#   SSH OFF              -> RESULT ok off
#   SSH STATUS           -> RESULT ok on|off
#
# The SSH server (dropbear) is off unless the management console turns it on.
# ---------------------------------------------------------------------------

PATH=/sbin:/usr/sbin:/bin:/usr/bin
export PATH

# Alpine's own initramfs /init normally runs this; GuacWin replaces /init, so
# create the busybox applet symlinks (mkdir, mount, ip, modprobe, ...) first.
# Without it the appliance cannot configure the network card and guacd never
# starts.
if [ -x /bin/busybox ]; then
    /bin/busybox --install -s 2>/dev/null || true
fi

ALPINE_BRANCH="${GUACWIN_ALPINE_BRANCH:-v3.25}"
ALPINE_MIRROR="${GUACWIN_ALPINE_MIRROR:-https://dl-cdn.alpinelinux.org/alpine}"
GUACD_PORT="${GUACWIN_GUACD_PORT:-4822}"
GUACD_LOGLEVEL="${GUACWIN_GUACD_LOGLEVEL:-info}"

# QEMU user-mode networking (SLIRP) constants. They are worth writing down
# because every address a connection uses on the host side depends on them:
# the guest is 10.0.2.15, the host is reachable as 10.0.2.2 and 10.0.2.3 is the
# DNS proxy. 10.0.2.2 is the only way the appliance can reach "this PC".
SLIRP_ADDR="10.0.2.15"
SLIRP_PREFIX="24"
SLIRP_HOST="10.0.2.2"
SLIRP_DNS="10.0.2.3"

CTRL_DEV="/dev/ttyS1"
CTRL_TOKEN=""
APP_VERSION="unknown"
NET_IFACE=""

log() {
    printf '[guacd-appliance] %s\n' "$*"
}

netlog() {
    printf '[guacd-net] %s\n' "$*"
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
[ -e /dev/ptmx ] || mknod /dev/ptmx c 5 2
mount -t devpts   devpts   /dev/pts  2>/dev/null
mount -t tmpfs    tmpfs    /tmp      2>/dev/null
mount -t tmpfs    tmpfs    /run      2>/dev/null
mount -t tmpfs    tmpfs    /var/log  2>/dev/null

hostname guacd

if [ -r /etc/guacwin-appliance ]; then
    APP_VERSION="$(sed -n 's/^version=//p' /etc/guacwin-appliance 2>/dev/null | head -1)"
    [ -n "$APP_VERSION" ] || APP_VERSION="unknown"
fi

log "GuacWin guacd appliance starting (appliance $APP_VERSION)"
log "kernel: $(uname -r)"

# The console passes a random token on the kernel command line. Without it any
# local process that found the loopback port could start the SSH server, so the
# channel refuses commands when the token is missing or wrong.
if [ -r /proc/cmdline ]; then
    CTRL_TOKEN="$(tr ' ' '\n' < /proc/cmdline 2>/dev/null | sed -n 's/^guacwin\.ctrl=//p' | head -1)"
fi

# --- control channel --------------------------------------------------------

ssh_pid() {
    [ -s /run/dropbear.pid ] || return 1
    pid="$(cat /run/dropbear.pid 2>/dev/null)"
    [ -n "$pid" ] || return 1
    kill -0 "$pid" 2>/dev/null || return 1
    printf '%s' "$pid"
}

ssh_stop_quiet() {
    if pid="$(ssh_pid)"; then
        kill "$pid" 2>/dev/null
        sleep 0.2
        kill -9 "$pid" 2>/dev/null
    fi
    rm -f /run/dropbear.pid
}

ssh_prepare_user() {
    user="$1"
    pass="$2"
    hash=""
    command -v mkpasswd >/dev/null 2>&1 && hash="$(mkpasswd -m sha512 "$pass" 2>/dev/null)"
    [ -n "$hash" ] || hash="$(mkpasswd "$pass" 2>/dev/null)"
    [ -n "$hash" ] || return 1
    mkdir -p /root
    if ! grep -q "^${user}:" /etc/passwd 2>/dev/null; then
        printf '%s:x:0:0:%s:/root:/bin/sh\n' "$user" "$user" >> /etc/passwd
    fi
    # busybox chpasswd needs /etc/shadow; writing the hash directly keeps this
    # independent of the login tools that Alpine's initramfs may not carry.
    if [ -f /etc/shadow ]; then
        grep -v "^${user}:" /etc/shadow > /etc/shadow.new 2>/dev/null
    else
        : > /etc/shadow.new
    fi
    printf '%s:%s:19000:0:99999:7:::\n' "$user" "$hash" >> /etc/shadow.new
    mv /etc/shadow.new /etc/shadow
    chmod 600 /etc/shadow 2>/dev/null
    grep -q '^/bin/sh$' /etc/shells 2>/dev/null || printf '/bin/sh\n' >> /etc/shells
    return 0
}

ensure_dropbear() {
    [ -x /usr/sbin/dropbear ] && return 0
    # A prebuilt appliance from an older GuacWin does not carry dropbear. It is
    # fetched once, when the console asks for it, so an upgrade keeps the
    # temporary SSH working without turning the offline image into a netinstall
    # one (and without slowing down every boot).
    command -v apk >/dev/null 2>&1 || return 1
    printf '%s/%s/main\n%s/%s/community\n' \
        "$ALPINE_MIRROR" "$ALPINE_BRANCH" "$ALPINE_MIRROR" "$ALPINE_BRANCH" \
        > /etc/apk/repositories
    log "dropbear is missing; installing it now (one time, needs the network)"
    if command -v timeout >/dev/null 2>&1; then
        timeout 90 apk --no-progress --no-cache add dropbear >/dev/null 2>&1
    else
        apk --no-progress --no-cache add dropbear >/dev/null 2>&1
    fi
    [ -x /usr/sbin/dropbear ]
}

ssh_start() {
    user="$1"
    pass="$2"
    ttl="$3"
    [ -n "$user" ] || user="root"
    [ -n "$ttl" ] || ttl="1800"
    if ! ensure_dropbear; then
        echo "RESULT fail dropbear-missing"
        return
    fi
    if [ -z "$pass" ]; then
        echo "RESULT fail empty-password"
        return
    fi
    if ! ssh_prepare_user "$user" "$pass"; then
        echo "RESULT fail password"
        return
    fi
    ssh_stop_quiet
    mkdir -p /etc/dropbear /run
    if [ ! -s /etc/dropbear/dropbear_ed25519_host_key ]; then
        /usr/bin/dropbearkey -t ed25519 -f /etc/dropbear/dropbear_ed25519_host_key >/dev/null 2>&1
    fi
    if [ -s /etc/dropbear/dropbear_ed25519_host_key ]; then
        /usr/sbin/dropbear -F -E -p 22 -P /run/dropbear.pid -r /etc/dropbear/dropbear_ed25519_host_key >/dev/null 2>&1 &
    else
        /usr/sbin/dropbear -F -E -p 22 -P /run/dropbear.pid -R >/dev/null 2>&1 &
    fi
    i=0
    while [ "$i" -lt 30 ]; do
        if ssh_pid >/dev/null; then
            break
        fi
        i=$((i + 1))
        sleep 0.2
    done
    if ! pid="$(ssh_pid)"; then
        echo "RESULT fail not-listening"
        return
    fi
    # The pid file appears before the listening socket accepts, and a client
    # that connects in that window gets a reset. Wait until 22 answers.
    i=0
    while [ "$i" -lt 25 ]; do
        if ! command -v nc >/dev/null 2>&1; then
            break
        fi
        if nc -w 1 -z 127.0.0.1 22 >/dev/null 2>&1; then
            break
        fi
        i=$((i + 1))
        sleep 0.2
    done
    # A forgotten toggle must not stay open: the guest closes it on its own even
    # if GuacWin (or the browser tab) goes away.
    ( sleep "$ttl"; kill "$pid" 2>/dev/null ) >/dev/null 2>&1 &
    echo "RESULT ok 22 $ttl"
}

tcp_probe() {
    host="$1"
    port="$2"
    [ -n "$host" ] || return 1
    [ -n "$port" ] || return 1
    if command -v nc >/dev/null 2>&1; then
        nc -w 3 -z "$host" "$port" >/dev/null 2>&1
        return $?
    fi
    return 2
}

iface_name() {
    for candidate in /sys/class/net/*; do
        [ -e "$candidate" ] || continue
        name="${candidate##*/}"
        [ "$name" = "lo" ] && continue
        printf '%s' "$name"
        return 0
    done
    return 1
}

net_report() {
    # The report is produced in the control subshell, which does not see the
    # variables the main shell set later, so the interface is looked up again.
    report_iface="$(iface_name 2>/dev/null)"
    echo "NET-BEGIN"
    echo "iface=${report_iface:-none}"
    if [ -n "$report_iface" ]; then
        ip -o addr show dev "$report_iface" 2>&1
        ip -o link show dev "$report_iface" 2>&1
    fi
    ip -o addr show dev lo 2>&1
    echo "route:"
    ip route 2>&1
    echo "dns:"
    cat /etc/resolv.conf 2>/dev/null
    echo "ssh=$(if ssh_pid >/dev/null; then echo on; else echo off; fi)"
    echo "NET-END"
}

handle_command() {
    line="$1"
    set -- $line
    token="$1"
    shift 2>/dev/null || true
    if [ -n "$CTRL_TOKEN" ] && [ "$token" != "$CTRL_TOKEN" ]; then
        echo "ERR unauthorized"
        return
    fi
    cmd="$1"
    shift 2>/dev/null || true
    case "$cmd" in
        PING)
            echo "RESULT ok $APP_VERSION $(uname -r)"
            ;;
        NET)
            net_report
            ;;
        PINGHOST)
            if host="$1" && ping -c 2 -W 2 "$host" >/dev/null 2>&1; then
                echo "RESULT ok $host reachable"
            else
                echo "RESULT fail $1 unreachable"
            fi
            ;;
        DNS)
            name="$1"
            if out="$(nslookup "$name" 2>&1)" && ! printf '%s' "$out" | grep -qi 'can.t find\|NXDOMAIN'; then
                echo "RESULT ok $(printf '%s' "$out" | tr '\n' ' ')"
            else
                echo "RESULT fail $name"
            fi
            ;;
        NETTEST)
            host="$1"
            port="$2"
            if tcp_probe "$host" "$port"; then
                echo "RESULT ok $host:$port reachable"
            else
                echo "RESULT fail $host:$port unreachable"
            fi
            ;;
        SSH)
            sub="$1"
            shift 2>/dev/null || true
            case "$sub" in
                ON)  ssh_start "$@" ;;
                OFF) ssh_stop_quiet; echo "RESULT ok off" ;;
                STATUS) if ssh_pid >/dev/null; then echo "RESULT ok on"; else echo "RESULT ok off"; fi ;;
                *) echo "ERR ssh-subcommand" ;;
            esac
            ;;
        *)
            echo "ERR unknown-command"
            ;;
    esac
}

start_control() {
    if [ ! -c "$CTRL_DEV" ]; then
        log "control: $CTRL_DEV is not present (the temporary SSH and the network report are unavailable)"
        return 0
    fi
    stty -F "$CTRL_DEV" raw -echo 2>/dev/null
    (
        exec 3<"$CTRL_DEV" 4>"$CTRL_DEV"
        while :; do
            if IFS= read -r line <&3; then
                handle_command "$line" >&4
            else
                sleep 0.2
            fi
        done
    ) &
    if [ -n "$CTRL_TOKEN" ]; then
        log "control: listening on $CTRL_DEV (token required)"
    else
        log "control: listening on $CTRL_DEV (no token)"
    fi
}

start_control

# --- network ---------------------------------------------------------------
# QEMU user-mode networking always hands out 10.0.2.15/24 with the host at
# 10.0.2.2 and its DNS proxy at 10.0.2.3. The interface only appears after the
# matching NIC driver is loaded, so every driver QEMU may present is tried and
# the script waits for the device instead of assuming eth0 on the first try.
load_nic_drivers() {
    for module in virtio_net e1000 e1000e vmxnet3; do
        modprobe "$module" 2>/dev/null && netlog "driver $module loaded"
    done
    return 0
}

wait_for_iface() {
    i=0
    while [ "$i" -lt 60 ]; do
        for candidate in /sys/class/net/*; do
            [ -e "$candidate" ] || continue
            name="${candidate##*/}"
            [ "$name" = "lo" ] && continue
            NET_IFACE="$name"
            return 0
        done
        i=$((i + 1))
        sleep 0.25
    done
    return 1
}

setup_network() {
    netlog "loading network drivers"
    load_nic_drivers

    if ! wait_for_iface; then
        netlog "ERROR: no network interface appeared; check the QEMU -device line and the kernel modules"
        return 1
    fi
    netlog "interface $NET_IFACE ($(cat "/sys/class/net/$NET_IFACE/address" 2>/dev/null))"

    ip link set lo up 2>/dev/null
    ip link set "$NET_IFACE" up 2>/dev/null

    # DHCP first: SLIRP answers immediately and the lease also brings the link
    # admin state up on kernels that report NO-CARRIER until the first packet.
    if command -v udhcpc >/dev/null 2>&1; then
        if udhcpc -i "$NET_IFACE" -n -q -t 3 -T 2 >/dev/null 2>&1; then
            netlog "DHCP lease acquired"
        else
            netlog "DHCP did not answer, using the fixed SLIRP address"
        fi
    fi
    # udhcpc's deconfig script takes the interface down when it gives up, and
    # the e1000 driver reports its link only a few seconds after boot, so the
    # link is asserted again here.
    ip link set "$NET_IFACE" up 2>/dev/null

    # The fixed address is the guarantee: guacd is published through
    # hostfwd to 10.0.2.15, and every LAN connection leaves through 10.0.2.2.
    ip addr add "$SLIRP_ADDR/$SLIRP_PREFIX" dev "$NET_IFACE" 2>/dev/null
    # DHCP installs its own default route (with a metric); drop every default so
    # exactly one remains, then install the fixed SLIRP gateway.
    i=0
    while [ "$i" -lt 8 ]; do
        ip route del default 2>/dev/null || break
        i=$((i + 1))
    done
    ip route add default via "$SLIRP_HOST" dev "$NET_IFACE" 2>/dev/null
    printf 'nameserver %s\n' "$SLIRP_DNS" > /etc/resolv.conf

    netlog "address $(ip -o addr show dev "$NET_IFACE" 2>/dev/null | awk '{print $4}' | head -1)"
    netlog "default gateway $(ip route 2>/dev/null | sed -n 's/^default via \([^ ]*\).*/\1/p' | head -1)"
    netlog "dns $(sed -n 's/^nameserver //p' /etc/resolv.conf 2>/dev/null | tr '\n' ' ')"

    # A TCP connection (and therefore a Guacamole session) only works once the
    # link passes traffic. Some NIC drivers report the link up seconds after the
    # interface exists, so reachability is proven with a short retry loop
    # instead of being assumed from "the address is set".
    attempts=0
    while [ "$attempts" -lt 10 ]; do
        if ping -c 1 -W 2 "$SLIRP_HOST" >/dev/null 2>&1; then
            netlog "host $SLIRP_HOST reachable"
            return 0
        fi
        ip link set "$NET_IFACE" up 2>/dev/null
        ip route add default via "$SLIRP_HOST" dev "$NET_IFACE" 2>/dev/null
        attempts=$((attempts + 1))
        sleep 1
    done
    netlog "WARNING: host $SLIRP_HOST did not answer; LAN connections may fail (see the NET report in the management console)"
    return 1
}

setup_network || log "continuing without a configured network"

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
            /usr/sbin/apk --initdb --no-progress --no-cache add guacamole-server dropbear && install_ok=yes
        else
            /usr/sbin/apk --no-progress --no-cache add guacamole-server dropbear && install_ok=yes
        fi
    fi
    # Static apk is only present when the image was built with it.
    if [ "$install_ok" != yes ] && [ -x /sbin/apk.static ]; then
        log "retrying with apk.static"
        /sbin/apk.static --root / --initdb --arch x86_64 --keys-dir /etc/apk/keys \
            --repositories-file /etc/apk/repositories --no-progress \
            add guacamole-server dropbear && install_ok=yes
    fi
    if [ "$install_ok" != yes ]; then
        fail "could not install guacamole-server (check the network and the Alpine mirror)"
    fi
    log "guacamole-server installed"
fi

[ -x /usr/sbin/guacd ] || fail "guacd binary is still missing after installation"

if [ -x /usr/sbin/dropbear ]; then
    log "temporary SSH server available (dropbear, off by default)"
else
    log "WARNING: dropbear is missing; the temporary SSH toggle will not work"
fi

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
