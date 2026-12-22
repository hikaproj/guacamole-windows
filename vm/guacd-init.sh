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
#   SSH ON <user> <pw> <ttl seconds>      (0 = indefinite)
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

# Alpine splits guacd and its protocol plug-ins into separate packages:
# guacamole-server only carries /usr/sbin/guacd, and without
# guacamole-server-rdp / -ssh / -vnc every connection fails with
# "Support for protocol X is not installed". That was one reason Guacamole
# could not open a session even when guacd itself answered.
GUACD_PACKAGES="guacamole-server guacamole-server-rdp guacamole-server-ssh guacamole-server-vnc font-dejavu"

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

# How the appliance is attached to the network, from the kernel command line:
#
#   (nothing) or guacwin.net=nat   QEMU user-mode networking, fixed 10.0.2.15
#   guacwin.net=dhcp               bridged, address from a DHCP server
#   guacwin.net=static             bridged, address set by GuacWin
#       guacwin.ip=192.168.1.50 guacwin.prefix=24
#       guacwin.gw=192.168.1.1  guacwin.dns=192.168.1.1,8.8.8.8
NET_MODE="nat"
NET_IP=""
NET_PREFIX=""
NET_GW=""
NET_DNS=""
PROBE_HOST="$SLIRP_HOST"

cmdline_value() {
    tr ' ' '\n' < /proc/cmdline 2>/dev/null | sed -n "s/^guacwin\\.$1=//p" | head -1
}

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
# devtmpfs covers /dev, so /dev/pts created before the mount is gone by now.
# Without this second mkdir the devpts mount below fails silently, no PTY can
# be opened, and every interactive SSH session (dropbear, and Guacamole's SSH
# client asking for a PTY) is refused with "PTY request failed" /
# "Unable to allocate PTY".
mkdir -p /dev/pts
[ -e /dev/ptmx ] || mknod /dev/ptmx c 5 2
mount -t devpts devpts /dev/pts 2>/dev/null
if ! grep -q ' /dev/pts devpts ' /proc/mounts 2>/dev/null; then
    log "WARNING: devpts をマウントできませんでした。SSH の対話セッション (PTY) は使えません"
fi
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
    case "$(cmdline_value net)" in
        static) NET_MODE="static" ;;
        dhcp)   NET_MODE="dhcp" ;;
    esac
    NET_IP="$(cmdline_value ip)"
    NET_PREFIX="$(cmdline_value prefix)"
    NET_GW="$(cmdline_value gw)"
    NET_DNS="$(cmdline_value dns)"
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

# protocols_present prints the plug-ins guacd will actually be able to load.
protocols_present() {
    out=""
    for proto in rdp ssh vnc; do
        [ -e "/usr/lib/libguac-client-$proto.so.0" ] && out="$out $proto"
    done
    printf '%s' "${out# }"
}

# ensure_protocol_plugins installs the protocol packages when an appliance built
# by an older GuacWin (or a stripped image) has guacd but no plug-ins. It runs
# once, needs the network, and never stops the boot: the management console
# reports a missing plug-in through the guacd answer test.
ensure_protocol_plugins() {
    missing=""
    for proto in rdp ssh vnc; do
        [ -e "/usr/lib/libguac-client-$proto.so.0" ] || missing="$missing guacamole-server-$proto"
    done
    [ -n "$missing" ] || return 0
    command -v apk >/dev/null 2>&1 || return 1
    printf '%s/%s/main\n%s/%s/community\n' \
        "$ALPINE_MIRROR" "$ALPINE_BRANCH" "$ALPINE_MIRROR" "$ALPINE_BRANCH" \
        > /etc/apk/repositories
    log "guacd のプロトコル プラグインがありません。追加しています:$missing (初回のみ、ネットワークが必要です)"
    if command -v timeout >/dev/null 2>&1; then
        timeout 180 apk --no-progress --no-cache add $missing >/dev/null 2>&1
    else
        apk --no-progress --no-cache add $missing >/dev/null 2>&1
    fi
    missing=""
    for proto in rdp ssh vnc; do
        [ -e "/usr/lib/libguac-client-$proto.so.0" ] || missing="$missing $proto"
    done
    if [ -n "$missing" ]; then
        log "WARNING: プロトコル プラグインを導入できませんでした:$missing。RDP/SSH/VNC の接続は失敗します"
        return 1
    fi
    log "guacd のプロトコル プラグインを導入しました"
    return 0
}

# link_protocol_plugins gives guacd the unversioned name it asks for.
#
# guacd opens a protocol plug-in as "libguac-client-<protocol>.so", but Alpine's
# subpackages ship only the versioned shared object (libguac-client-rdp.so.0).
# Without the plain name dlopen fails and every connection is refused with
# "Support for protocol X is not installed", even though the package is
# installed. The symlink costs nothing and is created on every boot.
link_protocol_plugins() {
    for proto in rdp ssh vnc kubernetes; do
        if [ -e "/usr/lib/libguac-client-$proto.so.0" ] && [ ! -e "/usr/lib/libguac-client-$proto.so" ]; then
            ln -s "libguac-client-$proto.so.0" "/usr/lib/libguac-client-$proto.so" 2>/dev/null \
                && log "guacd の $proto プラグインに libguac-client-$proto.so を用意しました"
        fi
    done
}

# ensure_terminal_font makes sure at least one font is installed.
#
# The SSH, Telnet and Kubernetes clients draw the terminal with Pango and cairo.
# With no font installed they answer every connection with
# "Unable to set initial font \"monospace\"" and the session is aborted, which
# looks like a broken SSH support even though the plug-in is present. The
# offline appliance ships font-dejavu; an image built by an older GuacWin gets it
# here (one time, needs the network) and a boot without network still starts
# guacd, only the terminal protocols stay unusable.
ensure_terminal_font() {
    if [ -n "$(find /usr/share/fonts -name '*.ttf' -print -quit 2>/dev/null)" ]; then
        return 0
    fi
    log "フォントがありません。SSH / Telnet のターミナル用に font-dejavu を導入します (初回のみ)"
    command -v apk >/dev/null 2>&1 || return 1
    printf '%s/%s/main\n%s/%s/community\n' \
        "$ALPINE_MIRROR" "$ALPINE_BRANCH" "$ALPINE_MIRROR" "$ALPINE_BRANCH" \
        > /etc/apk/repositories
    if command -v timeout >/dev/null 2>&1; then
        timeout 180 apk --no-progress --no-cache add font-dejavu >/dev/null 2>&1
    else
        apk --no-progress --no-cache add font-dejavu >/dev/null 2>&1
    fi
    if [ -n "$(find /usr/share/fonts -name '*.ttf' -print -quit 2>/dev/null)" ]; then
        log "ターミナル用のフォントを導入しました"
        return 0
    fi
    log "WARNING: フォントを導入できませんでした。SSH / Telnet / Kubernetes の接続は失敗します"
    return 1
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
    case "$ttl" in
        ''|*[!0-9]*) ttl="1800" ;;
    esac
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
    # if GuacWin (or the browser tab) goes away. A lifetime of 0 means
    # indefinite: nothing closes it except an explicit SSH OFF or the stack
    # stopping. The user asked for that so a fixed password keeps working
    # across restarts.
    if [ "$ttl" != "0" ]; then
        ( sleep "$ttl"; kill "$pid" 2>/dev/null ) >/dev/null 2>&1 &
    fi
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
    echo "mode=$NET_MODE"
    echo "plugins=$(printf '%s' "$(protocols_present)" | tr ' ' ',')"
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

write_resolv() {
    : > /etc/resolv.conf
    for server in $(printf '%s' "$1" | tr ',' ' '); do
        [ -n "$server" ] && printf 'nameserver %s\n' "$server" >> /etc/resolv.conf
    done
}

# DHCP script for busybox udhcpc. The stock initramfs does not always carry the
# distribution's default script, and without one udhcpc gets a lease but never
# configures the interface (which looked exactly like "the VM has no network").
write_udhcpc_script() {
    cat > /run/udhcpc.script <<'EOF'
#!/bin/sh
case "$1" in
    deconfig)
        ip link set "$interface" up 2>/dev/null
        ;;
    bound|renew)
        ip link set "$interface" up 2>/dev/null
        ip addr flush dev "$interface" 2>/dev/null
        ip addr add "$ip/$mask" dev "$interface" 2>/dev/null
        if [ -n "$router" ]; then
            ip route del default 2>/dev/null
            ip route add default via ${router%% *} dev "$interface" 2>/dev/null
        fi
        : > /etc/resolv.conf
        for server in $dns; do
            printf 'nameserver %s\n' "$server" >> /etc/resolv.conf
        done
        ;;
esac
exit 0
EOF
    chmod +x /run/udhcpc.script 2>/dev/null
}

link_and_wait() {
    ip link set lo up 2>/dev/null
    ip link set "$NET_IFACE" up 2>/dev/null
}

setup_nat_network() {
    netlog "mode nat (QEMU ユーザーモード)"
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
    link_and_wait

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
    PROBE_HOST="$SLIRP_HOST"
}

setup_dhcp_network() {
    netlog "mode dhcp (単独 IP, DHCP サーバーから取得)"
    write_udhcpc_script
    if ! command -v udhcpc >/dev/null 2>&1; then
        netlog "ERROR: udhcpc is missing; cannot use DHCP in bridged mode"
        return 1
    fi
    udhcpc -i "$NET_IFACE" -s /run/udhcpc.script -n -q -t 8 -T 3 >/dev/null 2>&1
    link_and_wait
    # The guest asks again a few times: a bridge or switch port is often not
    # forwarding for the first seconds after the VM starts.
    i=0
    while [ "$i" -lt 5 ]; do
        if ip -o addr show dev "$NET_IFACE" 2>/dev/null | grep -q 'inet '; then
            break
        fi
        udhcpc -i "$NET_IFACE" -s /run/udhcpc.script -n -q -t 4 -T 2 >/dev/null 2>&1
        link_and_wait
        i=$((i + 1))
        sleep 1
    done
    PROBE_HOST="$(ip route 2>/dev/null | sed -n 's/^default via \([^ ]*\).*/\1/p' | head -1)"
}

setup_static_network() {
    netlog "mode static (単独 IP $NET_IP/$NET_PREFIX)"
    if [ -z "$NET_IP" ] || [ -z "$NET_PREFIX" ]; then
        netlog "ERROR: guacwin.net=static without guacwin.ip / guacwin.prefix"
        return 1
    fi
    ip addr flush dev "$NET_IFACE" 2>/dev/null
    ip addr add "$NET_IP/$NET_PREFIX" dev "$NET_IFACE" 2>/dev/null
    link_and_wait
    if [ -n "$NET_GW" ]; then
        i=0
        while [ "$i" -lt 8 ]; do
            ip route del default 2>/dev/null || break
            i=$((i + 1))
        done
        ip route add default via "$NET_GW" dev "$NET_IFACE" 2>/dev/null
        PROBE_HOST="$NET_GW"
    fi
    if [ -n "$NET_DNS" ]; then
        write_resolv "$NET_DNS"
    elif [ -n "$NET_GW" ]; then
        printf 'nameserver %s\n' "$NET_GW" > /etc/resolv.conf
    fi
}

setup_network() {
    netlog "loading network drivers"
    load_nic_drivers

    if ! wait_for_iface; then
        netlog "ERROR: no network interface appeared; check the QEMU -device line and the kernel modules"
        return 1
    fi
    netlog "interface $NET_IFACE ($(cat "/sys/class/net/$NET_IFACE/address" 2>/dev/null))"
    link_and_wait

    case "$NET_MODE" in
        static) setup_static_network || return 1 ;;
        dhcp)   setup_dhcp_network || return 1 ;;
        *)      setup_nat_network ;;
    esac
    if [ "$NET_MODE" != "nat" ] && [ -z "$PROBE_HOST" ]; then
        # Without a gateway (DHCP that handed none out, or a static setup
        # without one) the first DNS server is the reachability target; 10.0.2.2
        # only exists in QEMU user-mode networking.
        first_dns="$(sed -n 's/^nameserver //p' /etc/resolv.conf 2>/dev/null | head -1)"
        if [ -n "$first_dns" ]; then
            PROBE_HOST="$first_dns"
        else
            PROBE_HOST="1.1.1.1"
        fi
    fi
    link_and_wait

    netlog "address $(ip -o addr show dev "$NET_IFACE" 2>/dev/null | awk '{print $4}' | head -1)"
    netlog "default gateway $(ip route 2>/dev/null | sed -n 's/^default via \([^ ]*\).*/\1/p' | head -1)"
    netlog "dns $(sed -n 's/^nameserver //p' /etc/resolv.conf 2>/dev/null | tr '\n' ' ')"
    netlog "probe target $PROBE_HOST"

    # A TCP connection (and therefore a Guacamole session) only works once the
    # link passes traffic. Some NIC drivers report the link up seconds after the
    # interface exists, so reachability is proven with a short retry loop
    # instead of being assumed from "the address is set". The target follows the
    # configured gateway, not a fixed SLIRP address.
    attempts=0
    while [ "$attempts" -lt 10 ]; do
        if ping -c 1 -W 2 "$PROBE_HOST" >/dev/null 2>&1; then
            netlog "gateway $PROBE_HOST reachable"
            return 0
        fi
        link_and_wait
        [ -n "$NET_GW" ] && ip route add default via "$NET_GW" dev "$NET_IFACE" 2>/dev/null
        attempts=$((attempts + 1))
        sleep 1
    done
    netlog "WARNING: $PROBE_HOST did not answer; remote connections may fail (see the NET report in the management console)"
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
            /usr/sbin/apk --initdb --no-progress --no-cache add $GUACD_PACKAGES dropbear && install_ok=yes
        else
            /usr/sbin/apk --no-progress --no-cache add $GUACD_PACKAGES dropbear && install_ok=yes
        fi
    fi
    # Static apk is only present when the image was built with it.
    if [ "$install_ok" != yes ] && [ -x /sbin/apk.static ]; then
        log "retrying with apk.static"
        /sbin/apk.static --root / --initdb --arch x86_64 --keys-dir /etc/apk/keys \
            --repositories-file /etc/apk/repositories --no-progress \
            add $GUACD_PACKAGES dropbear && install_ok=yes
    fi
    if [ "$install_ok" != yes ]; then
        fail "could not install guacamole-server (check the network and the Alpine mirror)"
    fi
    log "guacamole-server installed"
fi

[ -x /usr/sbin/guacd ] || fail "guacd binary is still missing after installation"
ensure_protocol_plugins || true
link_protocol_plugins
ensure_terminal_font || true
if [ -n "$(find /usr/share/fonts -name '*.ttf' -print -quit 2>/dev/null)" ]; then
    log "terminal fonts available (SSH / Telnet / Kubernetes)"
else
    log "WARNING: no font is installed; SSH / Telnet / Kubernetes connections will fail"
fi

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

plugins="$(protocols_present)"
if [ -n "$plugins" ]; then
    log "guacd protocols available:$plugins"
else
    log "WARNING: guacd has no protocol plug-ins; every RDP/SSH/VNC connection will fail (run \"guacwin vm prepare --force\")"
fi
log "starting guacd on 0.0.0.0:$GUACD_PORT (log level $GUACD_LOGLEVEL)"
exec /usr/sbin/guacd -f -b 0.0.0.0 -l "$GUACD_PORT" -L "$GUACD_LOGLEVEL"
