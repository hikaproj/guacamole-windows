#!/usr/bin/env python3
"""GuacWin development smoke test (Linux/macOS).

Starts a GuacWin console build against a throw-away data directory, exercises the
HTTP surface and the two Guacamole configuration files, and reports what passed.
It never starts QEMU or Tomcat, so it is safe to run on a build machine.

    python3 scripts/dev-smoke-test.py --binary ./dist/guacwin-linux

Exit code 0 means every check passed.
"""

from __future__ import annotations

import argparse
import http.client
import json
import os
import re
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import time
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET

FAILS: list[str] = []
PASSES: list[str] = []


def check(name: str, ok: bool, detail: str = "") -> bool:
    if ok:
        PASSES.append(name)
        print("  [OK]   %s %s" % (name, detail))
    else:
        FAILS.append(name + (": " + detail if detail else ""))
        print("  [FAIL] %s %s" % (name, detail))
    return ok


def get(url: str, timeout: float = 10.0, host: str = "127.0.0.1", headers: dict | None = None):
    hdrs = {"Host": host}
    if headers:
        hdrs.update(headers)
    req = urllib.request.Request(url, headers=hdrs)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as res:
            return res.status, res.read()
    except urllib.error.HTTPError as err:
        # A refusal (403 etc.) is an answer too, and the bind mode checks are
        # exactly about those.
        return err.code, err.read()


def post(url: str, data: dict, token: str | None = None, content_type: str = "application/x-www-form-urlencoded",
         host: str = "127.0.0.1", headers: dict | None = None):
    body = urllib.parse.urlencode(data).encode() if content_type.startswith("application/x-www") else json.dumps(data).encode()
    req = urllib.request.Request(url, data=body, method="POST")
    req.add_header("Content-Type", content_type)
    req.add_header("Host", host)
    if token is not None:
        req.add_header("X-GuacWin-Token", token)
    for k, v in (headers or {}).items():
        req.add_header(k, v)

    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *a, **kw):
            return None

    opener = urllib.request.build_opener(NoRedirect)
    try:
        with opener.open(req, timeout=10) as res:
            return res.status, res.read(), dict(res.headers)
    except urllib.error.HTTPError as err:
        return err.code, err.read(), dict(err.headers)


def free_port() -> int:
    """Ask the kernel for a free loopback port."""
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    port = s.getsockname()[1]
    s.close()
    return port


def wait_port(host: str, port: int, timeout: float = 15.0) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            conn = http.client.HTTPConnection(host, port, timeout=1)
            conn.request("GET", "/api/status")
            conn.getresponse().read()
            conn.close()
            return True
        except Exception:
            time.sleep(0.2)
    return False


def sse_text(url: str, wait: float = 1.5, last_event_id: str = "") -> str:
    """Read an SSE stream for `wait` seconds and return what arrived."""
    parsed = urllib.parse.urlparse(url)
    conn = http.client.HTTPConnection(parsed.hostname, parsed.port, timeout=wait)
    headers = {"Host": "127.0.0.1", "Accept": "text/event-stream"}
    if last_event_id:
        headers["Last-Event-ID"] = last_event_id
    try:
        conn.request("GET", parsed.path + ("?" + parsed.query if parsed.query else ""), headers=headers)
        res = conn.getresponse()
        chunks = []
        while True:
            data = res.read1(4096)
            if not data:
                break
            chunks.append(data)
    except (socket.timeout, TimeoutError):
        pass
    except Exception:
        pass
    finally:
        conn.close()
    return b"".join(chunks).decode("utf-8", "replace")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--binary", required=True, help="path to a guacwin binary built for this OS")
    ap.add_argument("--port", type=int, default=18093)
    args = ap.parse_args()

    workdir = tempfile.mkdtemp(prefix="guacwin-smoke-")
    os.makedirs(os.path.join(workdir, "data"), exist_ok=True)
    base = "http://127.0.0.1:%d" % args.port

    proc = subprocess.Popen(
        [args.binary, "--root", workdir, "--no-autostart", "--no-browser", "--port", str(args.port)],
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
    )
    try:
        if not check("console が起動する", wait_port("127.0.0.1", args.port), base):
            out = proc.stdout.read(4000).decode("utf-8", "replace") if proc.stdout else ""
            print(out)
            return 1

        status, body = get(base + "/api/status")
        status_obj = json.loads(body)
        check("GET /api/status", status == 200 and status_obj["state"] == "stopped", status_obj["state"])
        check("既定ポートの JSON", status_obj["guacamoleUrl"].endswith(":38080/guacamole/"), status_obj["guacamoleUrl"])
        check("status に現在の VM ネットワーク情報がある",
              isinstance(status_obj.get("network"), dict)
              and status_obj["network"].get("address", "") == ""
              and status_obj.get("sshEndpoint", "") != "",
              str(status_obj.get("network"))[:120])

        pages = {
            "/": ["ダッシュボード", "guacd (QEMU アプライアンス)", "実行環境の準備",
                  "QEMU 内デバッグ SSH", "アプライアンス内のネットワーク診断", "127.0.0.1:34823"],
            "/connections": ["接続を追加", "アカウント", "kubernetes"],
            "/properties": ["guacamole.properties", "guacd-hostname", "api-session-timeout"],
            "/xml": ["xml-editor", "user-mapping.xml", "XML の書き方"],
            "/settings": ["ネットワーク", "guacd アプライアンス", "アクセラレータ"],
            "/logs": ["ライブログ", "ログの読み方"],
            "/about": ["構成コンポーネント", "セキュリティの前提"],
        }
        for path, needles in pages.items():
            status, body = get(base + path)
            text = body.decode("utf-8")
            ok = status == 200 and all(n in text for n in needles) and "{{" not in text
            check("GET %s" % path, ok, "%d bytes" % len(body))

        status, css = get(base + "/static/app.css")
        check("CSS が配信される", status == 200 and b"--accent" in css, "%d bytes" % len(css))
        status, js = get(base + "/static/app.js")
        check("JavaScript が配信される", status == 200 and b"EventSource" in js, "%d bytes" % len(js))
        status, svg = get(base + "/icons/app.svg")
        check("SVG アイコンが配信される", status == 200 and b"<svg" in svg)
        status, chev = get(base + "/icons/chevron.svg")
        check("折りたたみ用の chevron アイコンが配信される",
              status == 200 and b"M6 9l6 6 6-6" in chev, str(status))
        status, conn_html = get(base + "/connections")
        conn_text = conn_html.decode("utf-8")
        check("接続カードが details/summary で折りたためる",
              status == 200 and '<details class="card conn-card"' in conn_text
              and 'data-conn-key=' in conn_text and 'class="conn-chev"' in conn_text
              and 'data-conn-action="close"' in conn_text and "すべて閉じる" in conn_text,
              "%d bytes" % len(conn_html))
        check("折りたたみの CSS / JS が配信される",
              b".conn-card[open] .conn-chev" in css and b"guacwin-conn-collapsed" in js
              and b"data-conn-action" in js)
        status, monaco_loader = get(base + "/static/monaco/vs/loader.js")
        check("Monaco loader が同梱される", status == 200 and b"AMDLoader" in monaco_loader, "%d bytes" % len(monaco_loader))
        status, monaco_main = get(base + "/static/monaco/vs/editor/editor.main.js")
        check("Monaco 本体が同梱される", status == 200 and len(monaco_main) > 1000000, "%d bytes" % len(monaco_main))
        status, monaco_xml = get(base + "/static/monaco/vs/basic-languages/xml/xml.js")
        check("XML の構文定義が同梱される", status == 200 and b"xml" in monaco_xml.lower())

        status, body = get(base + "/")
        html = body.decode("utf-8")
        m = re.search(r'name="guacwin-token" content="([0-9a-f]+)"', html)
        check("CSRF トークンが埋め込まれる", m is not None)
        token = m.group(1) if m else ""

        status, _, _ = post(base + "/api/action", {"action": "start"}, token="deadbeef")
        check("不正なトークンは拒否される", status == 403, str(status))

        status, body, _ = post(base + "/api/action", {"action": "start"}, token=token, content_type="application/json")
        payload = json.loads(body)
        check("起動要求は実行環境不足を報告する",
              status == 409 and "実行環境" in payload.get("error", "") + "実行環境" or "アプライアンス" in payload.get("error", ""),
              payload.get("error", "")[:70])

        status, _, headers = post(base + "/api/action", {"action": "bogus"}, token=token, content_type="application/json")
        check("不明な操作は 409", status == 409, str(status))

        # Temporary guest SSH and the appliance network diagnostic: both talk to
        # the running appliance over its control channel, so without QEMU they
        # must report the failure instead of pretending to work.
        status, _, _ = post(base + "/api/debug-ssh", {"action": "on"}, content_type="application/json")
        check("一時 SSH はトークンなしでは拒否される", status == 403, str(status))
        status, body, _ = post(base + "/api/debug-ssh", {"action": "on", "minutes": 15},
                               token=token, content_type="application/json")
        payload = json.loads(body)
        check("一時 SSH はアプライアンス未起動を報告する",
              status == 409 and payload.get("ok") is False and payload.get("debugSsh", {}).get("active") is False,
              payload.get("error", "")[:70])
        status, body, _ = post(base + "/api/net-diag", {"host": "10.0.2.2", "port": 3389},
                               token=token, content_type="application/json")
        payload = json.loads(body)
        check("ネットワーク診断はアプライアンス未起動を報告する",
              status == 409 and payload.get("ok") is False
              and ("制御チャネル" in payload.get("error", "") or "起動していません" in payload.get("error", "")),
              payload.get("error", "")[:70])

        # Settings round trip
        status, _, headers = post(
            base + "/settings/save",
            {"token": token, "tomcatPort": "38090", "shutdownPort": "38095", "guacdPort": "34833",
             "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg",
             "bindAddr": "127.0.0.1", "offlineGuacd": "on"},
        )
        check("設定の保存で 303", status == 303, str(status))
        with open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8") as fh:
            cfg = json.load(fh)
        check("設定が JSON に反映される",
              cfg["tomcat"]["port"] == 38090 and cfg["vm"]["guacdPort"] == 34833 and cfg["vm"]["accel"] == "tcg")

        # Single IP (bridged) settings and the SSH password/lifetime settings.
        status, body = get(base + "/settings")
        html = body.decode("utf-8")
        check("設定画面にネットワークモードの選択がある",
              'name="networkMode"' in html and 'value="bridged"' in html
              and 'name="tapAdapter"' in html and 'name="ipMode"' in html)
        check("設定画面に SSH のパスワードと有効期限がある",
              'name="sshPasswordMode"' in html and 'name="sshLifetime"' in html
              and 'name="sshPersist"' in html and "無期限" in html)
        check("設定画面に現在の VM IP と TAP 導入ボタンがある",
              "現在の VM IP" in html and "取得中..." in html
              and "data-tap-install" in html and "data-tap-detect" in html
              and "TAP アダプターを検出" in html)
        status, body = get(base + "/api/tap-adapters")
        tap_doc = json.loads(body)
        check("TAP アダプターの API が公式ドライバの情報を返す",
              status == 200 and tap_doc.get("driver", {}).get("version")
              and tap_doc.get("driver", {}).get("url", "").startswith("https://build.openvpn.net/")
              and len(tap_doc.get("driver", {}).get("sha256", "")) == 64,
              str(tap_doc.get("driver"))[:120])
        status, _, _ = post(
            base + "/settings/save",
            {"token": token, "formVersion": "2", "tomcatPort": "38090", "shutdownPort": "38095",
             "guacdPort": "34833", "sshPort": "34843", "controlPort": "34844",
             "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg",
             "bindAddr": "127.0.0.1", "networkMode": "bridged", "tapAdapter": "GuacWin TAP",
             "ipMode": "static", "ipAddress": "192.168.1.50", "netmask": "255.255.255.0",
             "gateway": "192.168.1.1", "dns": "192.168.1.1,8.8.8.8",
             "sshPasswordMode": "fixed", "sshPassword": "Example-Pass-1234",
             "sshLifetime": "indefinite", "sshPersist": "on"},
        )
        net_cfg = json.load(open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8"))
        check("ネットワークの設定が保存される",
              status == 303 and net_cfg["vm"].get("networkMode") == "bridged"
              and net_cfg["vm"].get("tapAdapter") == "GuacWin TAP"
              and net_cfg["vm"].get("ipAddress") == "192.168.1.50"
              and net_cfg["vm"].get("prefixLength") == 24,
              str({k: net_cfg["vm"].get(k) for k in ("networkMode", "tapAdapter", "ipAddress", "prefixLength")}))
        check("SSH の固定パスワードと無期限が保存される",
              net_cfg.get("ssh", {}).get("passwordMode") == "fixed"
              and net_cfg.get("ssh", {}).get("fixedPassword") == "Example-Pass-1234"
              and net_cfg.get("ssh", {}).get("lifetimeMinutes") == 0
              and net_cfg.get("ssh", {}).get("persist") is True,
              str(net_cfg.get("ssh", {})))
        status, body = get(base + "/settings")
        check("保存した SSH パスワードは画面に出ない", b"Example-Pass-1234" not in body)
        # A typo must not be saved.
        status, _, _ = post(
            base + "/settings/save",
            {"token": token, "formVersion": "2", "tomcatPort": "38090", "shutdownPort": "38095",
             "guacdPort": "34833", "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg",
             "bindAddr": "127.0.0.1", "networkMode": "bridged", "tapAdapter": "GuacWin TAP",
             "ipMode": "static", "ipAddress": "192.168.1.999", "prefixLength": "24"},
        )
        after_cfg = json.load(open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8"))
        check("不正な単独 IP は保存されない", after_cfg["vm"].get("ipAddress") == "192.168.1.50",
              str(after_cfg["vm"].get("ipAddress")))
        # Back to NAT so the rest of the test starts the same stack as before.
        status, _, _ = post(
            base + "/settings/save",
            {"token": token, "formVersion": "2", "tomcatPort": "38090", "shutdownPort": "38095",
             "guacdPort": "34833", "sshPort": "34843", "controlPort": "34844",
             "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg",
             "bindAddr": "127.0.0.1", "networkMode": "nat", "ipMode": "dhcp",
             "sshPasswordMode": "random", "sshLifetime": "30"},
        )
        status, body, _ = post(base + "/api/guacd-probe", {}, token=token, content_type="application/json")
        probe = json.loads(body)
        check("guacd 応答テストはトークン付きで動く",
              status == 200 and probe.get("ok") is False and "guacdProbe" in probe,
              str(probe.get("guacdProbe", {}))[:100])
        status, _, _ = post(base + "/api/guacd-probe", {}, content_type="application/json")
        check("guacd 応答テストはトークンなしで 403", status == 403, str(status))

        # Duplicate ports must be rejected
        before = open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8").read()
        status, _, _ = post(
            base + "/settings/save",
            {"token": token, "tomcatPort": "38090", "shutdownPort": "38090", "guacdPort": "34833",
             "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg", "bindAddr": "127.0.0.1"},
        )
        after = open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8").read()
        check("重複ポートは保存されない", status == 303 and before == after, "status %d" % status)

        # Autostart settings: the mode and the after-logon delay are persisted,
        # and the settings page shows the saved choice. Outside Windows the OS
        # registration is skipped with a notice instead of failing the save.
        status, _, headers = post(
            base + "/settings/save",
            {"token": token, "tomcatPort": "38090", "shutdownPort": "38095", "guacdPort": "34833",
             "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg",
             "bindAddr": "127.0.0.1", "offlineGuacd": "on",
             "autoStartMode": "after_logon", "autoStartDelaySeconds": "15"},
        )
        autostart_cfg = json.load(open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8"))
        check("自動起動の設定が保存される",
              status == 303 and autostart_cfg.get("autoStartMode") == "after_logon"
              and autostart_cfg.get("autoStartDelaySeconds") == 15 and autostart_cfg.get("autoStart") is True,
              str({k: autostart_cfg.get(k) for k in ("autoStart", "autoStartMode", "autoStartDelaySeconds")}))
        check("自動起動の案内が表示される", "notice=" in headers.get("Location", ""), headers.get("Location", ""))
        status, body = get(base + "/settings")
        html = body.decode("utf-8")
        check("設定画面に自動起動の選択が反映される",
              'name="autoStartMode"' in html and 'value="after_logon" selected' in html
              and 'name="autoStartDelaySeconds"' in html and 'value="15"' in html)
        status, _, _ = post(
            base + "/settings/save",
            {"token": token, "tomcatPort": "38090", "shutdownPort": "38095", "guacdPort": "34833",
             "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg",
             "bindAddr": "127.0.0.1", "offlineGuacd": "on",
             "autoStartMode": "before_logon_delayed", "autoStartDelaySeconds": "30"},
        )
        autostart_cfg = json.load(open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8"))
        check("自動起動の種類を切り替えられる",
              autostart_cfg.get("autoStartMode") == "before_logon_delayed"
              and autostart_cfg.get("autoStartDelaySeconds") == 30)
        status, _, _ = post(
            base + "/settings/save",
            {"token": token, "tomcatPort": "38090", "shutdownPort": "38095", "guacdPort": "34833",
             "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg",
             "bindAddr": "127.0.0.1", "offlineGuacd": "on",
             "autoStartMode": "after_logon", "autoStartDelaySeconds": "15"},
        )

        # ---- applying the autostart from the management console -----------
        # The saved mode is not what this machine runs, so the settings page
        # must report the mismatch and offer the one-click apply button. Posting
        # that button must answer with a notice instead of crashing, and must
        # still check the CSRF token.
        status, body = get(base + "/settings")
        html = body.decode("utf-8")
        check("設定と OS の状態の不一致が表示される", "設定との一致" in html and "不一致" in html)
        check("管理者権限で適用のボタンがある",
              'action="/settings/autostart/apply"' in html and "管理者権限で適用" in html,
              "%d bytes" % len(body))
        status, _, headers = post(base + "/settings/autostart/apply",
                                  {"token": token, "mode": "after_logon", "delay": "15"})
        check("管理者権限で適用は案内を返す",
              status == 303 and ("notice=" in headers.get("Location", "") or "problem=" in headers.get("Location", "")),
              headers.get("Location", ""))
        status, _, headers = post(base + "/settings/autostart/apply",
                                  {"token": "bad", "mode": "after_logon", "delay": "15"})
        check("適用の操作もトークンが必要", status == 403, str(status))
        status, _, headers = post(base + "/settings/autostart/apply",
                                  {"token": token, "mode": "bogus", "delay": "15"})
        check("不正なモードの適用は拒否される",
              status == 303 and "problem=" in headers.get("Location", ""), headers.get("Location", ""))

        # Connection round trip
        status, _, _ = post(
            base + "/connections/save",
            {"token": token, "index": "-1", "account": "guacadmin", "name": "Test RDP",
             "protocol": "rdp", "param.hostname": "10.0.0.5", "param.port": "3389",
             "param.username": "alice", "param.password": "s3cret",
             "param.security": "nla", "param.ignore-cert": "true",
             "param.disable-copy": "true", "extra": "custom-param=hello"},
        )
        check("接続の追加で 303", status == 303, str(status))
        mapping = open(os.path.join(workdir, "data", "guacamole", "user-mapping.xml"), encoding="utf-8").read()
        check("user-mapping.xml に接続が入る", "Test RDP" in mapping and "10.0.0.5" in mapping)
        check("user-mapping.xml は XML 宣言付き", mapping.startswith("<?xml"))
        check("チェックボックスが true で保存される", '<param name="disable-copy">true</param>' in mapping)
        check("独自パラメータが保持される", '<param name="custom-param">hello</param>' in mapping)

        # A parameter of another protocol must not leak into the connection.
        status, _, _ = post(
            base + "/connections/save",
            {"token": token, "index": "-1", "account": "guacadmin", "name": "SSH Test",
             "protocol": "ssh", "param.hostname": "10.0.0.6", "param.port": "2222",
             "param.username": "bob", "param.rdp-unknown": "leak"},
        )
        mapping = open(os.path.join(workdir, "data", "guacamole", "user-mapping.xml"), encoding="utf-8").read()
        check("別プロトコルの項目は保存しない", status == 303 and "rdp-unknown" not in mapping)

        # ---- multiple accounts -------------------------------------------
        def read_accounts():
            tree = ET.parse(os.path.join(workdir, "data", "guacamole", "user-mapping.xml"))
            out = {}
            for auth in tree.getroot().findall("authorize"):
                out[auth.get("username")] = [c.get("name") for c in auth.findall("connection")]
            return out

        mapping_path = os.path.join(workdir, "data", "guacamole", "user-mapping.xml")

        status, body = get(base + "/connections")
        html = body.decode("utf-8")
        check("アカウント一覧が表示される", "guacadmin" in html and "アカウントを追加" in html)

        status, _, headers = post(base + "/accounts/add",
                                  {"token": token, "username": "viewer", "password": "viewer-pass-123", "encoding": "sha256"})
        loc = headers.get("Location", "")
        check("2 つ目のアカウントを追加できる", status == 303 and "account=viewer" in loc, "%d %s" % (status, loc))

        status, body = get(base + "/connections?account=viewer")
        html = body.decode("utf-8")
        check("アカウントを切り替えると接続が空になる", "アカウント <strong>viewer</strong> の接続 (0 件)" in html)

        status, _, headers = post(base + "/connections/save",
                                  {"token": token, "index": "-1", "account": "viewer", "name": "Viewer-Desktop",
                                   "protocol": "rdp", "param.hostname": "10.0.0.7", "param.port": "3389",
                                   "param.username": "carol", "param.security": "nla"})
        check("アカウントごとに接続を追加できる",
              status == 303 and "account=viewer" in headers.get("Location", ""), str(status))
        accounts = read_accounts()
        check("追加先アカウントにだけ接続が入る",
              accounts.get("viewer") == ["Viewer-Desktop"] and len(accounts.get("guacadmin", [])) == 3,
              str(accounts))

        status, _, headers = post(base + "/connections/rename",
                                  {"token": token, "account": "viewer", "index": "0", "name": "Viewer-Desktop-2"})
        accounts = read_accounts()
        check("接続名だけを変更できる",
              status == 303 and accounts.get("viewer") == ["Viewer-Desktop-2"], str(accounts))

        status, _, headers = post(base + "/account/save",
                                  {"token": token, "account": "viewer", "username": "viewer",
                                   "password": "Viewer-Pass-456", "encoding": "sha256"})
        tree = ET.parse(mapping_path)
        viewer = [a for a in tree.getroot().findall("authorize") if a.get("username") == "viewer"][0]
        admin = [a for a in tree.getroot().findall("authorize") if a.get("username") == "guacadmin"][0]
        raw = open(mapping_path, encoding="utf-8").read()
        check("アカウントごとにパスワードを変えられる",
              status == 303 and viewer.get("encoding") == "sha256" and "Viewer-Pass-456" not in raw
              and admin.get("encoding") != "sha256")

        status, _, headers = post(base + "/account/save",
                                  {"token": token, "account": "viewer", "username": "viewer",
                                   "password": "", "encoding": "plain"})
        check("ハッシュから平文へは戻せない",
              status == 303 and "problem=" in headers.get("Location", "")
              and 'encoding="sha256"' in open(mapping_path, encoding="utf-8").read())

        status, _, headers = post(base + "/accounts/add",
                                  {"token": token, "username": "GUACADMIN",
                                   "password": "another-pass", "encoding": "plain"})
        check("重複したユーザー名は追加できない",
              status == 303 and "problem=" in headers.get("Location", "") and len(read_accounts()) == 2,
              headers.get("Location", ""))

        status, _, headers = post(base + "/account/save",
                                  {"token": token, "account": "viewer", "username": "viewer2",
                                   "password": "", "encoding": "sha256"})
        accounts = read_accounts()
        check("アカウント名を変更しても接続が残る",
              status == 303 and accounts.get("viewer2") == ["Viewer-Desktop-2"] and "viewer" not in accounts,
              str(accounts))

        status, _, headers = post(base + "/connections/delete",
                                  {"token": token, "account": "viewer2", "index": "0"})
        accounts = read_accounts()
        check("他アカウントの接続は消えない",
              status == 303 and accounts.get("viewer2") == [] and len(accounts.get("guacadmin", [])) == 3,
              str(accounts))

        status, _, headers = post(base + "/accounts/delete", {"token": token, "account": "viewer2"})
        accounts = read_accounts()
        check("アカウントを削除できる",
              status == 303 and "viewer2" not in accounts and len(accounts.get("guacadmin", [])) == 3,
              str(accounts))

        # A Japanese connection name is refused by the form ...
        status, _, headers = post(base + "/connections/save",
                                  {"token": token, "index": "-1", "account": "guacadmin",
                                   "name": "日本語の接続", "protocol": "rdp", "param.hostname": "10.0.0.8"})
        check("日本語の接続名はフォームで拒否される",
              status == 303 and "problem=" in headers.get("Location", "")
              and "日本語の接続" not in open(mapping_path, encoding="utf-8").read())

        # ... and one written through the XML editor is reported for the
        # account that owns it, then repaired by the one-click rename.
        tree = ET.parse(mapping_path)
        root = tree.getroot()
        auth = [a for a in root.findall("authorize") if a.get("username") == "guacadmin"][0]
        conn = ET.SubElement(auth, "connection")
        conn.set("name", "日本語の接続")
        ET.SubElement(conn, "protocol").text = "rdp"
        param = ET.SubElement(conn, "param")
        param.set("name", "hostname")
        param.text = "10.0.0.9"
        status, _, _ = post(base + "/api/user-mapping-xml",
                            {"xml": ET.tostring(root, encoding="unicode")},
                            token=token, content_type="application/json")
        status, body = get(base + "/connections")
        html = body.decode("utf-8")
        check("全アカウントの接続名が警告される",
              "接続名を半角にしてください" in html and "日本語の接続" in html)

        bad_index = read_accounts()["guacadmin"].index("日本語の接続")
        status, _, headers = post(base + "/connections/rename",
                                  {"token": token, "account": "guacadmin",
                                   "index": str(bad_index), "name": "Japanese-Connection"})
        tree = ET.parse(mapping_path)
        auth = [a for a in tree.getroot().findall("authorize") if a.get("username") == "guacadmin"][0]
        renamed = [c for c in auth.findall("connection") if c.get("name") == "Japanese-Connection"]
        check("警告から接続名を修正できる",
              status == 303 and len(renamed) == 1 and renamed[0].find("param").text == "10.0.0.9")
        status, body = get(base + "/connections")
        check("修正後は警告が消える", "接続名を半角にしてください" not in body.decode("utf-8"))

        # guacamole.properties round trip
        status, _, _ = post(
            base + "/properties/save",
            {"token": token, "prop.guacd-hostname": "127.0.0.1", "prop.guacd-port": "34833",
             "prop.api-session-timeout": "90", "prop.log-level": "debug",
             "prop.case-sensitivity": "enabled", "extra": "my-extension: enabled"},
        )
        props = open(os.path.join(workdir, "data", "guacamole", "guacamole.properties"), encoding="utf-8").read()
        check("guacamole.properties を保存できる",
              status == 303 and "api-session-timeout: 90" in props and "my-extension: enabled" in props)
        check("guacd-port が JSON にも反映される",
              json.load(open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8"))["vm"]["guacdPort"] == 34833)

        # XML editor API
        status, body = get(base + "/api/user-mapping-xml")
        payload = json.loads(body)
        check("XML API で user-mapping.xml を取得できる", status == 200 and payload.get("ok") and "user-mapping" in payload.get("xml", ""))
        new_xml = ('<?xml version="1.0" encoding="UTF-8"?>\n<user-mapping>\n'
                   '  <authorize username="guacadmin" password="plain-pass">\n'
                   '    <connection name="K8s"><protocol>kubernetes</protocol>'
                   '<param name="hostname">cluster.local</param><param name="pod">web-0</param></connection>\n'
                   '  </authorize>\n</user-mapping>\n')
        status, body, _ = post(base + "/api/user-mapping-xml", {"xml": new_xml}, token=token,
                               content_type="application/json")
        payload = json.loads(body)
        saved = open(os.path.join(workdir, "data", "guacamole", "user-mapping.xml"), encoding="utf-8").read()
        check("XML API で保存できる", status == 200 and payload.get("ok") and "cluster.local" in saved)
        check("保存前の XML が .bak に残る",
              os.path.exists(os.path.join(workdir, "data", "guacamole", "user-mapping.xml.bak")))
        status, body, _ = post(base + "/api/user-mapping-xml", {"xml": "<user-mapping><authorize"}, token=token,
                               content_type="application/json")
        check("壊れた XML は拒否される", status == 400)
        status, body, _ = post(base + "/api/user-mapping-xml", {"xml": "<user-mapping></user-mapping>"}, token=token,
                               content_type="application/json")
        check("ユーザーのない XML は拒否される", status == 400)

        # Password hashing
        status, _, _ = post(base + "/account/save",
                            {"token": token, "username": "guacadmin", "password": "P@ssw0rd-1234", "encoding": "sha256"})
        mapping = open(os.path.join(workdir, "data", "guacamole", "user-mapping.xml"), encoding="utf-8").read()
        check("パスワードを SHA-256 で保存できる", 'encoding="sha256"' in mapping and "P@ssw0rd" not in mapping)

        # Delete
        status, _, _ = post(base + "/connections/delete", {"token": token, "account": "guacadmin", "index": "0"})
        mapping = open(os.path.join(workdir, "data", "guacamole", "user-mapping.xml"), encoding="utf-8").read()
        check("接続を削除できる", status == 303 and "Sample Windows Desktop" not in mapping)

        # SSE
        try:
            req = urllib.request.Request(base + "/api/logs?tail=5")
            req.add_header("Host", "127.0.0.1")
            with urllib.request.urlopen(req, timeout=3) as res:
                ctype = res.headers.get("Content-Type", "")
                chunk = res.read1(600)
            check("SSE が text/event-stream を返す", "text/event-stream" in ctype and b"data:" in chunk, ctype)
        except Exception as err:  # timeout is expected: the stream stays open
            check("SSE が text/event-stream を返す", False, str(err))

        # The page is rendered with the log tail it shows, so the stream must not
        # replay history: that made every line appear twice in 1.0.4.
        stream = sse_text(base + "/api/logs?tail=0", wait=1.5)
        check("tail=0 では履歴を再送しない", "data:" not in stream, repr(stream[:80]))

        stream = sse_text(base + "/api/logs?tail=2", wait=1.5)
        frames = [line for line in stream.splitlines() if line.startswith("data:")]
        check("tail=2 で 2 行だけ送る", len(frames) == 2, "%d frames" % len(frames))
        check("SSE の各行に id が付く", stream.count("id: ") == len(frames) and len(frames) > 0)

        last_id = ""
        for line in stream.splitlines():
            if line.startswith("id: "):
                last_id = line[4:].strip()
        stream = sse_text(base + "/api/logs?tail=0", wait=1.5, last_event_id=last_id)
        check("Last-Event-ID の続きだけを送る", "data:" not in stream, repr(stream[:80]))

        stream = sse_text(base + "/api/logs?tail=0&since=" + last_id, wait=1.5)
        check("since 指定では再送しない", "data:" not in stream, repr(stream[:80]))

        status, body = get(base + "/logs")
        html = body.decode("utf-8")
        check("ログ行に data-seq が付く", 'data-seq="' in html and "log-line" in html)

        # v1.1.7: the Host header is not compared any more, so a page reached
        # through another name still renders (the token protects writes).
        try:
            conn = http.client.HTTPConnection("127.0.0.1", args.port, timeout=5)
            conn.request("GET", "/", headers={"Host": "evil.example.com"})
            res = conn.getresponse()
            check("外部 Host ヘッダーでも 200 (Host は照合しない)", res.status == 200, str(res.status))
            res.read()
        except Exception as err:
            check("外部 Host ヘッダーでも 200 (Host は照合しない)", False, str(err))

        # ---- console bind modes (real HTTP against each listener) ---------
        # Each mode gets its own process, data folder and port, so the checks
        # see the listener the mode actually opens.
        def start_mode(console_mode: str):
            wd = tempfile.mkdtemp(prefix="guacwin-mode-" + console_mode + "-")
            os.makedirs(os.path.join(wd, "data"), exist_ok=True)
            port = free_port()
            p = subprocess.Popen(
                [args.binary, "--root", wd, "--no-autostart", "--no-browser",
                 "--port", str(port), "--console-bind", console_mode],
                stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
            return wd, port, p

        def stop_mode(p):
            p.send_signal(signal.SIGINT)
            try:
                p.wait(timeout=10)
            except subprocess.TimeoutExpired:
                p.kill()

        def page_token(port: int) -> str:
            _st, html = get("http://127.0.0.1:%d/" % port)
            m = re.search(r'name="guacwin-token" content="([0-9a-f]+)"', html.decode("utf-8"))
            return m.group(1) if m else ""

        # --- mode 1: loopback (local browser only, headers not filtered) ---
        wd1, port1, proc1 = start_mode("loopback")
        try:
            if check("loopback モードでコンソールが起動する", wait_port("127.0.0.1", port1), str(port1)):
                st, body = get("http://127.0.0.1:%d/api/status" % port1)
                doc = json.loads(body)
                check("loopback: /api/status がモードを返す",
                      doc.get("consoleBind") == "loopback"
                      and doc.get("consoleListen") == "127.0.0.1:%d" % port1
                      and doc.get("consoleUrl") == "http://127.0.0.1:%d/" % port1,
                      str({k: doc.get(k) for k in ("consoleBind", "consoleListen", "consoleUrl")}))
                # v1.1.7 removed the Origin / Referer / Sec-Fetch-Site and
                # Host checks: none of these headers can refuse a request any
                # more, in any mode.
                st, _ = get("http://127.0.0.1:%d/" % port1, host="evil.example.com")
                check("loopback: 外部 Host でも 200 (Host は照合しない)", st == 200, str(st))
                st, _ = get("http://127.0.0.1:%d/" % port1, headers={"X-Forwarded-Host": "guac.example.com"})
                check("loopback: X-Forwarded-Host でも 200 (ヘッダーは無視)", st == 200, str(st))
                tok = page_token(port1)
                full = {"token": tok, "consoleBind": "all", "tomcatPort": "38080",
                        "shutdownPort": "38005", "guacdPort": "34822", "heapMB": "768",
                        "memoryMB": "512", "cpus": "2", "autoStartMode": "none"}
                st, _, headers = post("http://127.0.0.1:%d/settings/save" % port1, full,
                                      host="127.0.0.1:%d" % port1,
                                      headers={"Origin": "http://evil.example", "Sec-Fetch-Site": "cross-site"})
                check("loopback: 別サイトの Origin でも保存できる", st == 303,
                      "%d %s" % (st, headers.get("Location", "")))
                st, _, _ = post("http://127.0.0.1:%d/settings/save" % port1, full,
                                host="127.0.0.1:%d" % port1,
                                headers={"Origin": "null", "Referer": "", "Sec-Fetch-Site": "cross-site"})
                check("loopback: Origin null のフォーム送信も通る", st == 303, str(st))
                st, _ = get("http://127.0.0.1:%d/api/status" % port1, host="localhost:%d" % port1)
                check("loopback: localhost の Host も通る", st == 200, str(st))
                st, _ = get("http://127.0.0.1:%d/api/status" % port1,
                            headers={"X-Forwarded-For": "127.0.0.1"})
                check("loopback: X-Forwarded-For だけでも 200", st == 200, str(st))
                st, _, _ = post("http://127.0.0.1:%d/session/save" % port1,
                                {"token": "bad", "standardMinutes": "15"},
                                host="127.0.0.1:%d" % port1)
                check("loopback: トークンなしは 403", st == 403, str(st))
                saved = json.load(open(os.path.join(wd1, "config", "guacwin.json"), encoding="utf-8"))
                check("loopback: 保存したモードが JSON に入る",
                      saved.get("consoleBindMode") == "all" and saved.get("consoleAddr") == "0.0.0.0",
                      str({k: saved.get(k) for k in ("consoleBindMode", "consoleAddr")}))
                check("loopback: 実行中のモードは再起動まで変わらない",
                      json.loads(get("http://127.0.0.1:%d/api/status" % port1)[1]).get("consoleBind") == "loopback")
        finally:
            stop_mode(proc1)
            shutil.rmtree(wd1, ignore_errors=True)

        # --- mode 2: loopback + local reverse proxy ------------------------
        wd2, port2, proc2 = start_mode("loopback_proxy")
        try:
            if check("loopback_proxy モードでコンソールが起動する", wait_port("127.0.0.1", port2), str(port2)):
                proxy = {"X-Forwarded-Host": "guac.example.com", "X-Forwarded-Proto": "https",
                         "X-Forwarded-For": "203.0.113.7"}
                st, body = get("http://127.0.0.1:%d/api/status" % port2, headers=proxy)
                doc = json.loads(body)
                check("loopback_proxy: プロキシヘッダー付きで 200",
                      st == 200 and doc.get("consoleBind") == "loopback_proxy", str(st))
                check("loopback_proxy: 待ち受けは 127.0.0.1 のまま",
                      doc.get("consoleListen") == "127.0.0.1:%d" % port2 and
                      doc.get("consoleUrl") == "http://127.0.0.1:%d/" % port2,
                      str({k: doc.get(k) for k in ("consoleListen", "consoleUrl")}))
                tok = page_token(port2)
                st, _, headers = post("http://127.0.0.1:%d/session/save" % port2,
                                      {"token": tok, "standardMinutes": "45"},
                                      host="127.0.0.1:%d" % port2,
                                      headers={**proxy, "Origin": "https://guac.example.com"})
                rules = os.path.join(wd2, "data", "guacamole", "guacwin-session-timeouts.json")
                rules_text = open(rules, encoding="utf-8").read() if os.path.exists(rules) else ""
                check("loopback_proxy: HTTPS 終端プロキシ越しの POST が通る",
                      st == 303 and '"minutes": 45' in rules_text, "%d %s" % (st, rules_text[:80]))
                st, _, _ = post("http://127.0.0.1:%d/session/save" % port2,
                                {"token": tok, "standardMinutes": "25"},
                                host="127.0.0.1:%d" % port2,
                                headers={**proxy, "Origin": "https://evil.example"})
                rules_text = open(rules, encoding="utf-8").read() if os.path.exists(rules) else ""
                check("loopback_proxy: 別サイトの Origin でも保存できる",
                      st == 303 and '"minutes": 25' in rules_text, "%d %s" % (st, rules_text[:80]))
                st, _, _ = post("http://127.0.0.1:%d/session/save" % port2,
                                {"token": tok, "standardMinutes": "20"},
                                host="127.0.0.1:%d" % port2,
                                headers={"Forwarded": "for=203.0.113.7;proto=https;host=guac.example.com",
                                         "Origin": "https://guac.example.com"})
                check("loopback_proxy: Forwarded ヘッダーも使える", st == 303, str(st))
                st, _ = get("http://127.0.0.1:%d/" % port2, host="guac.example.com")
                check("loopback_proxy: ヘッダーなしの外部 Host でも 200", st == 200, str(st))
                st, _, _ = post("http://127.0.0.1:%d/session/save" % port2,
                                {"token": "bad", "standardMinutes": "15"},
                                host="127.0.0.1:%d" % port2)
                check("loopback_proxy: トークンなしは 403", st == 403, str(st))
                conn = http.client.HTTPConnection("127.0.0.1", port2, timeout=5)
                conn.request("GET", "/api/logs", headers={**proxy, "Accept": "text/event-stream"})
                res = conn.getresponse()
                check("loopback_proxy: SSE にプロキシ用ヘッダーが付く",
                      res.getheader("X-Accel-Buffering") == "no"
                      and "no-cache" in (res.getheader("Cache-Control") or "")
                      and "text/event-stream" in (res.getheader("Content-Type") or ""),
                      str(res.getheader("X-Accel-Buffering")))
                res.close()
                conn.close()
        finally:
            stop_mode(proc2)
            shutil.rmtree(wd2, ignore_errors=True)

        # --- mode 3: 0.0.0.0 (LAN) -----------------------------------------
        wd3, port3, proc3 = start_mode("all")
        try:
            if check("all モードでコンソールが起動する", wait_port("127.0.0.1", port3), str(port3)):
                lan_host = "192.168.1.50:%d" % port3
                st, body = get("http://127.0.0.1:%d/api/status" % port3, host=lan_host)
                doc = json.loads(body)
                check("all: LAN の Host で 200", st == 200 and doc.get("consoleBind") == "all", str(st))
                check("all: 0.0.0.0 で待ち受け、URL は 127.0.0.1",
                      doc.get("consoleListen") == "0.0.0.0:%d" % port3
                      and doc.get("consoleUrl") == "http://127.0.0.1:%d/" % port3,
                      str({k: doc.get(k) for k in ("consoleListen", "consoleUrl")}))
                tok = page_token(port3)
                st, _, _ = post("http://127.0.0.1:%d/session/save" % port3,
                                {"token": tok, "standardMinutes": "35"},
                                host=lan_host, headers={"Origin": "http://" + lan_host})
                check("all: LAN の Host と一致する Origin で保存できる", st == 303, str(st))
                st, _, _ = post("http://127.0.0.1:%d/session/save" % port3,
                                {"token": tok, "standardMinutes": "15"},
                                host=lan_host, headers={"Origin": "http://192.168.1.99:%d" % port3,
                                                        "Sec-Fetch-Site": "cross-site"})
                check("all: 別の Origin でも保存できる", st == 303, str(st))
                st, _, _ = post("http://127.0.0.1:%d/session/save" % port3,
                                {"token": "bad", "standardMinutes": "15"}, host=lan_host)
                check("all: トークンなしは 403", st == 403, str(st))
        finally:
            stop_mode(proc3)
            shutil.rmtree(wd3, ignore_errors=True)

        # ---- console-bind command line ------------------------------------
        cli_root = tempfile.mkdtemp(prefix="guacwin-bind-")
        try:
            os.makedirs(os.path.join(cli_root, "data"), exist_ok=True)
            show = subprocess.run([args.binary, "console-bind", "--root", cli_root, "--json"],
                                  stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
            show_doc = {}
            try:
                show_doc = json.loads(show.stdout.decode("utf-8", "replace"))
            except Exception:
                pass
            check("console-bind は現在のモードを JSON で返す",
                  show.returncode == 0 and show_doc.get("mode") == "loopback"
                  and show_doc.get("listen", "").startswith("127.0.0.1:"),
                  str(show_doc)[:120])
            setm = subprocess.run([args.binary, "console-bind", "all", "--root", cli_root],
                                  stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
            cfg_after = json.load(open(os.path.join(cli_root, "config", "guacwin.json"), encoding="utf-8"))
            check("console-bind でモードを保存できる",
                  setm.returncode == 0 and cfg_after.get("consoleBindMode") == "all"
                  and cfg_after.get("consoleAddr") == "0.0.0.0"
                  and "再起動" in setm.stdout.decode("utf-8", "replace"),
                  str({k: cfg_after.get(k) for k in ("consoleBindMode", "consoleAddr")}))
            bad = subprocess.run([args.binary, "console-bind", "everywhere", "--root", cli_root],
                                 stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
            check("console-bind は不正なモードを拒否する", bad.returncode == 2,
                  bad.stdout.decode("utf-8", "replace")[-80:])
            silent = subprocess.run([args.binary, "console-bind", "loopback_proxy", "--root", cli_root, "--json"],
                                    stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
            proxy_doc = {}
            try:
                proxy_doc = json.loads(silent.stdout.decode("utf-8", "replace"))
            except Exception:
                pass
            check("console-bind loopback_proxy は 127.0.0.1 で待ち受ける",
                  silent.returncode == 0 and proxy_doc.get("mode") == "loopback_proxy"
                  and proxy_doc.get("listen", "").startswith("127.0.0.1:"),
                  str(proxy_doc)[:120])
        finally:
            shutil.rmtree(cli_root, ignore_errors=True)

        # ---- dashboard state and Tomcat MIME -----------------------------
        def button(html_text, action):
            m = re.search(r'<button[^>]*data-action-btn="%s"[^>]*>' % action, html_text)
            return m.group(0) if m else ""

        status, body = get(base + "/")
        html = body.decode("utf-8")
        check("停止時の起動ボタンは有効", "disabled" not in button(html, "start"), button(html, "start"))
        check("停止時の停止ボタンは無効", "disabled" in button(html, "stop"))
        check("停止時のブラウザボタンは無効", "disabled" in button(html, "open"), button(html, "open"))
        status, js = get(base + "/static/app.js")
        js_text = js.decode("utf-8")
        check("状態に応じてボタンを切り替える JS がある",
              "syncActions" in js_text and "data-action-btn" in js_text and "restarting" in js_text)

        # A fake runtime is enough to reach the failure path: the qemu stub
        # exits immediately, so the supervisor reports error instead of
        # staying in "starting" forever.
        runtime = os.path.join(workdir, "runtime")
        for sub in ("tomcat/bin", "tomcat/conf", "tomcat/webapps", "jre/bin", "jre/lib", "vm", "qemu"):
            os.makedirs(os.path.join(runtime, *sub.split("/")), exist_ok=True)
        open(os.path.join(runtime, "tomcat", "bin", "bootstrap.jar"), "wb").write(b"x")
        open(os.path.join(runtime, "tomcat", "webapps", "guacamole.war"), "wb").write(b"war")
        open(os.path.join(runtime, "jre", "lib", "jvm.cfg"), "wb").write(b"-client KNOWN\n")
        java = os.path.join(runtime, "jre", "bin", "java.exe")
        open(java, "w", encoding="utf-8").write("#!/bin/sh\nexit 0\n")
        os.chmod(java, 0o755)
        qemu = os.path.join(runtime, "qemu", "qemu-system-x86_64.exe")
        open(qemu, "w", encoding="utf-8").write("#!/bin/sh\necho broken qemu\nexit 1\n")
        os.chmod(qemu, 0o755)
        for name in ("vmlinuz-virt", "guacd-initramfs.cpio.gz"):
            open(os.path.join(runtime, "vm", name), "wb").write(b"x" * (1024 * 1024 + 1))
        open(os.path.join(runtime, "tomcat", "conf", "web.xml"), "w", encoding="utf-8").write(
            '<?xml version="1.0" encoding="UTF-8"?>\n'
            '<web-app xmlns="http://xmlns.jcp.org/xml/ns/javaee" version="4.0">\n'
            '  <servlet><servlet-name>default</servlet-name>'
            '<servlet-class>org.apache.catalina.servlets.DefaultServlet</servlet-class></servlet>\n'
            '  <servlet-mapping><servlet-name>default</servlet-name><url-pattern>/</url-pattern></servlet-mapping>\n'
            '</web-app>\n')

        setup = subprocess.run([args.binary, "setup", "--root", workdir],
                               stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
        check("guacwin setup が成功する", setup.returncode == 0,
              setup.stdout.decode("utf-8", "replace")[-160:])
        webxml = open(os.path.join(workdir, "data", "tomcat", "conf", "web.xml"), encoding="utf-8").read()
        check("Tomcat の web.xml に text/css が入る",
              "<extension>css</extension>" in webxml and "text/css" in webxml)
        check("Tomcat の web.xml に application/javascript が入る",
              "<extension>js</extension>" in webxml and "application/javascript" in webxml)

        status, body, _ = post(base + "/api/action", {"action": "start"}, token=token,
                               content_type="application/json")
        check("起動要求を受け付ける", status == 200, "%d %s" % (status, body[:80]))
        state = ""
        deadline = time.time() + 20
        while time.time() < deadline:
            st = json.loads(get(base + "/api/status")[1])
            state = st["state"]
            if state == "error":
                break
            time.sleep(0.2)
        check("起動失敗が状態に反映される", state == "error", state)
        status, body = get(base + "/")
        html = body.decode("utf-8")
        check("失敗時は起動ボタンが有効", "disabled" not in button(html, "start"), button(html, "start"))
        check("失敗時は停止ボタンが無効", "disabled" in button(html, "stop"))
        check("失敗時は開くボタンが無効", "disabled" in button(html, "open"))
        st = json.loads(get(base + "/api/status")[1])
        check("status に全体の状態と操作中フラグがある",
              st.get("state") == "error" and st.get("busy") == "")

        # ---- autostart command line ---------------------------------------
        # The management console starts "autostart apply --scope machine"
        # through UAC and reads the result file. Outside Windows the machine
        # half is unavailable, but the command must still fail cleanly and
        # leave a result the console can show.
        result_path = os.path.join(workdir, "data", "autostart", "apply-test.json")
        apply = subprocess.run([args.binary, "autostart", "apply", "--mode", "before_logon",
                                "--delay", "30", "--root", workdir, "--result", result_path],
                               stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
        check("autostart apply は Windows 以外で失敗する",
              apply.returncode != 0, str(apply.returncode))
        apply_result = json.load(open(result_path, encoding="utf-8")) if os.path.exists(result_path) else {}
        check("autostart apply は結果ファイルを残す",
              apply_result.get("ok") is False and apply_result.get("mode") == "before_logon"
              and apply_result.get("scope") == "machine", str(apply_result)[:120])
        apply = subprocess.run([args.binary, "autostart", "apply", "--mode", "sometimes"],
                               stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
        check("autostart apply は不正なモードを拒否する",
              apply.returncode == 2, apply.stdout.decode("utf-8", "replace")[-80:])
        status_run = subprocess.run([args.binary, "autostart", "status", "--json"],
                                    stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
        status_json = {}
        try:
            status_json = json.loads(status_run.stdout.decode("utf-8", "replace"))
        except Exception:
            pass
        check("autostart status は JSON を返す",
              status_run.returncode == 0 and status_json.get("supported") is False
              and status_json.get("mode") == "none"
              and "needsElevation" in status_json, str(status_json)[:120])

        # ---- portable edition --------------------------------------------
        # The smoke test runs the binary against a plain folder, which is the
        # portable layout: data\, runtime\ and logs\ must all appear there and
        # nothing may be written to ProgramData or the user profile.
        for name in ("data", "runtime", "logs"):
            check("ポータブル: %s が展開先にできる" % name,
                  os.path.isdir(os.path.join(workdir, name)), os.path.join(workdir, name))
        check("ポータブル: 設定が展開先にある",
              os.path.isfile(os.path.join(workdir, "config", "guacwin.json")))
        with open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8") as fh:
            portable_cfg = json.load(fh)
        check("ポータブル: パスが展開先を指す",
              portable_cfg.get("logDir") in ("logs", "data/logs")
              and portable_cfg.get("dataDir") == "data"
              and portable_cfg.get("runtimeDir") == "runtime",
              str({k: portable_cfg.get(k) for k in ("dataDir", "runtimeDir", "logDir")}))
        doctor = subprocess.run([args.binary, "doctor", "--root", workdir],
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=120)
        doctor_text = doctor.stdout.decode("utf-8", "replace")
        check("ポータブル: doctor がポータブルのパスで動く",
              doctor.returncode == 0 and "環境チェック" in doctor_text
              and os.path.join(workdir, "runtime") in doctor_text,
              "exit %d" % doctor.returncode)
        status, body = get(base + "/about")
        about = body.decode("utf-8")
        check("このアプリについて: 制作元と MIT を表示",
              "Hikaproj" in about and "MIT" in about, "%d bytes" % len(body))

    finally:
        proc.send_signal(signal.SIGINT)
        try:
            proc.wait(timeout=10)
        except subprocess.TimeoutExpired:
            proc.kill()
        shutil.rmtree(workdir, ignore_errors=True)

    print()
    print("成功: %d / 失敗: %d" % (len(PASSES), len(FAILS)))
    for f in FAILS:
        print("  - " + f)
    return 0 if not FAILS else 1


if __name__ == "__main__":
    sys.exit(main())
