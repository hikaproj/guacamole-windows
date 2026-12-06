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


def get(url: str, timeout: float = 10.0):
    req = urllib.request.Request(url, headers={"Host": "127.0.0.1"})
    with urllib.request.urlopen(req, timeout=timeout) as res:
        return res.status, res.read()


def post(url: str, data: dict, token: str | None = None, content_type: str = "application/x-www-form-urlencoded"):
    body = urllib.parse.urlencode(data).encode() if content_type.startswith("application/x-www") else json.dumps(data).encode()
    req = urllib.request.Request(url, data=body, method="POST")
    req.add_header("Content-Type", content_type)
    req.add_header("Host", "127.0.0.1")
    if token is not None:
        req.add_header("X-GuacWin-Token", token)

    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *a, **kw):
            return None

    opener = urllib.request.build_opener(NoRedirect)
    try:
        with opener.open(req, timeout=10) as res:
            return res.status, res.read(), dict(res.headers)
    except urllib.error.HTTPError as err:
        return err.code, err.read(), dict(err.headers)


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

        pages = {
            "/": ["ダッシュボード", "guacd (QEMU アプライアンス)", "実行環境の準備"],
            "/connections": ["接続を追加", "ログイン情報", "kubernetes"],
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

        # Settings round trip
        status, _, headers = post(
            base + "/settings/save",
            {"token": token, "tomcatPort": "38090", "shutdownPort": "38095", "guacdPort": "34823",
             "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg",
             "bindAddr": "127.0.0.1", "offlineGuacd": "on"},
        )
        check("設定の保存で 303", status == 303, str(status))
        with open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8") as fh:
            cfg = json.load(fh)
        check("設定が JSON に反映される",
              cfg["tomcat"]["port"] == 38090 and cfg["vm"]["guacdPort"] == 34823 and cfg["vm"]["accel"] == "tcg")

        # Duplicate ports must be rejected
        before = open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8").read()
        status, _, _ = post(
            base + "/settings/save",
            {"token": token, "tomcatPort": "38090", "shutdownPort": "38090", "guacdPort": "34823",
             "heapMB": "1024", "memoryMB": "768", "cpus": "4", "accel": "tcg", "bindAddr": "127.0.0.1"},
        )
        after = open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8").read()
        check("重複ポートは保存されない", status == 303 and before == after, "status %d" % status)

        # Connection round trip
        status, _, _ = post(
            base + "/connections/save",
            {"token": token, "index": "-1", "account": "guacadmin", "name": "テスト RDP",
             "protocol": "rdp", "param.hostname": "10.0.0.5", "param.port": "3389",
             "param.username": "alice", "param.password": "s3cret",
             "param.security": "nla", "param.ignore-cert": "true",
             "param.disable-copy": "true", "extra": "custom-param=hello"},
        )
        check("接続の追加で 303", status == 303, str(status))
        mapping = open(os.path.join(workdir, "data", "guacamole", "user-mapping.xml"), encoding="utf-8").read()
        check("user-mapping.xml に接続が入る", "テスト RDP" in mapping and "10.0.0.5" in mapping)
        check("user-mapping.xml は XML 宣言付き", mapping.startswith("<?xml"))
        check("チェックボックスが true で保存される", '<param name="disable-copy">true</param>' in mapping)
        check("独自パラメータが保持される", '<param name="custom-param">hello</param>' in mapping)

        # A parameter of another protocol must not leak into the connection.
        status, _, _ = post(
            base + "/connections/save",
            {"token": token, "index": "-1", "account": "guacadmin", "name": "SSH テスト",
             "protocol": "ssh", "param.hostname": "10.0.0.6", "param.port": "2222",
             "param.username": "bob", "param.rdp-unknown": "leak"},
        )
        mapping = open(os.path.join(workdir, "data", "guacamole", "user-mapping.xml"), encoding="utf-8").read()
        check("別プロトコルの項目は保存しない", status == 303 and "rdp-unknown" not in mapping)

        # guacamole.properties round trip
        status, _, _ = post(
            base + "/properties/save",
            {"token": token, "prop.guacd-hostname": "127.0.0.1", "prop.guacd-port": "34823",
             "prop.api-session-timeout": "90", "prop.log-level": "debug",
             "prop.case-sensitivity": "enabled", "extra": "my-extension: enabled"},
        )
        props = open(os.path.join(workdir, "data", "guacamole", "guacamole.properties"), encoding="utf-8").read()
        check("guacamole.properties を保存できる",
              status == 303 and "api-session-timeout: 90" in props and "my-extension: enabled" in props)
        check("guacd-port が JSON にも反映される",
              json.load(open(os.path.join(workdir, "config", "guacwin.json"), encoding="utf-8"))["vm"]["guacdPort"] == 34823)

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
        check("接続を削除できる", status == 303 and "サンプル Windows" not in mapping)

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

        # Host header protection
        try:
            conn = http.client.HTTPConnection("127.0.0.1", args.port, timeout=5)
            conn.request("GET", "/", headers={"Host": "evil.example.com"})
            res = conn.getresponse()
            check("外部 Host ヘッダーは 403", res.status == 403, str(res.status))
        except Exception as err:
            check("外部 Host ヘッダーは 403", False, str(err))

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
