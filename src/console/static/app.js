/* GuacWin management console script.
 *
 * Responsibilities:
 *   - send start/stop/restart/open requests with the per-run CSRF token
 *   - keep the state pills and the log panel live (status polling + SSE)
 *   - client side log filtering, wrapping, clearing and saving
 *
 * Everything is progressive: with JavaScript disabled the forms still work.
 */
(function () {
  "use strict";

  var meta = document.querySelector('meta[name="guacwin-token"]');
  var TOKEN = meta ? meta.getAttribute("content") : "";

  function postJSON(url, body) {
    return fetch(url, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-GuacWin-Token": TOKEN
      },
      body: JSON.stringify(body || {})
    }).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (data) {
        data.ok = res.ok && data.ok !== false;
        return data;
      });
    });
  }

  /* ------------------------------------------------------------- actions */
  var result = document.getElementById("action-result");

  function say(text, isError) {
    if (!result) { return; }
    result.textContent = text;
    result.style.color = isError ? "var(--bad)" : "var(--muted)";
  }

  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("[data-action]");
    if (!btn || btn.disabled) { return; }
    ev.preventDefault();
    var action = btn.getAttribute("data-action");
    var isOpen = btn.hasAttribute("data-open");
    say("実行中...", false);
    btn.disabled = true;
    postJSON(isOpen ? "/api/open" : "/api/action", isOpen ? {} : { action: action })
      .then(function (data) {
        if (data.ok) {
          // When the console runs inside the Windows service it cannot start a
          // browser on the user's desktop; it returns the URL and the page
          // opens it in the user's own session.
          if (data.external && data.url) {
            window.open(data.url, "_blank", "noopener");
            say("Guacamole を新しいタブで開きました", false);
          } else {
            say(isOpen ? "ブラウザを起動しました" : "要求を受け付けました", false);
          }
        } else {
          say(data.error || "失敗しました", true);
        }
      })
      .catch(function (err) {
        say(String(err), true);
      })
      .then(function () {
        // The buttons are re-enabled by the next status poll according to the
        // real state, never blindly: a "start" must not become clickable again
        // while the stack is still starting.
        refreshStatus();
        setTimeout(refreshStatus, 1200);
      });
  });

  /* -------------------------------------------------------------- status */
  var stateLabels = {
    running: "稼働中",
    starting: "起動中",
    restarting: "再起動中",
    stopping: "停止中",
    error: "エラー",
    stopped: "停止"
  };

  function setActionDisabled(action, disabled) {
    document.querySelectorAll('[data-action-btn="' + action + '"]').forEach(function (btn) {
      btn.disabled = disabled;
    });
  }

  // syncActions keeps the operation buttons consistent with the state the
  // server reports, so a stopped stack offers only "起動" and a running one
  // offers "停止" / "再起動" / "ブラウザで開く". While an operation is in flight
  // (starting, restarting, stopping) every button stays disabled against a
  // double click.
  function syncActions(st) {
    if (!document.querySelector("[data-action-btn]")) { return; }
    var busy = !!st.busy || st.state === "starting" || st.state === "restarting" || st.state === "stopping";
    var running = st.state === "running" && !busy;
    var idle = !busy && (st.state === "stopped" || st.state === "error");
    setActionDisabled("start", !idle);
    setActionDisabled("stop", !running);
    setActionDisabled("restart", !running);
    setActionDisabled("open", !running);

    var stack = document.getElementById("stack-state");
    if (stack) {
      var label = stateLabels[st.state] || st.state;
      if (busy) {
        label = st.busy === "restart" ? "再起動中" : (st.state === "stopping" ? "停止中" : "起動中");
      }
      stack.textContent = label;
      stack.className = "pill " + stateClass(busy ? "starting" : st.state);
    }
  }

  function netText(st) {
    var net = st.network || {};
    var ip = net.address ? net.address + (net.prefix ? "/" + net.prefix : "") : "";
    return { ip: ip, gateway: net.gateway || "", dns: (net.dns || []).join(", "), updated: net.updated || "", mode: net.mode || "", err: net.error || "" };
  }

  function setLiveText(id, text, fallback, code) {
    var el = document.getElementById(id);
    if (!el) { return; }
    if (text) {
      el.textContent = "";
      if (code) {
        var c = document.createElement("code");
        c.textContent = text;
        el.appendChild(c);
      } else {
        el.appendChild(document.createTextNode(text));
      }
    } else {
      el.textContent = fallback;
    }
  }

  function syncNetwork(st) {
    var net = netText(st);
    setLiveText("vm-ip", net.ip, "取得中...", true);
    setLiveText("vm-gateway", net.gateway, "-", true);
    setLiveText("vm-dns", net.dns, "-", true);
    setLiveText("net-live-ip", net.ip, "取得中...", true);
    setLiveText("net-live-gateway", net.gateway, "-", true);
    setLiveText("net-live-dns", net.dns, "-", true);
    setLiveText("net-live-guacd", st.guacdAddr || "", "-", true);
    setLiveText("guacd-addr", st.guacdAddr || "", "-", false);
    setLiveText("net-live-ssh", st.sshEndpoint || "", "-", true);
    var updated = document.getElementById("vm-updated");
    if (updated) {
      if (net.updated) {
        var at = new Date(net.updated);
        var clock = isNaN(at.getTime()) ? "" : at.toLocaleTimeString();
        updated.textContent = (clock ? clock + " に" : "") + "VM から取得" + (net.err ? " (" + net.err + ")" : "");
      } else {
        updated.textContent = net.err ? net.err : "まだ取得していません";
      }
    }
    var updatedPage = document.getElementById("net-live-updated");
    if (updatedPage) {
      if (net.updated) {
        var at2 = new Date(net.updated);
        var clock2 = isNaN(at2.getTime()) ? "" : at2.toLocaleTimeString();
        updatedPage.textContent = (clock2 ? clock2 + " に取得" : "取得済み") + (net.mode ? " (" + net.mode + ")" : "") + (net.err ? " / " + net.err : "");
      } else {
        updatedPage.textContent = net.err ? net.err : "まだ取得していません。起動すると自動で取得します";
      }
    }
    var sshHost = document.getElementById("debug-ssh-host");
    if (sshHost && st.sshEndpoint) { sshHost.textContent = st.sshEndpoint; }
  }

  function refreshStatus() {
    fetch("/api/status", { cache: "no-store" })
      .then(function (r) { return r.json(); })
      .then(function (st) {
        document.querySelectorAll("[data-state-for]").forEach(function (el) {
          var key = el.getAttribute("data-state-for");
          var state = st[key] ? st[key].state : st.state;
          el.textContent = stateLabels[state] || state;
          el.className = "pill " + stateClass(state);
        });
        var foot = document.querySelector(".state-pill");
        if (foot) {
          foot.className = "state-pill " + stateClass(st.state);
          foot.innerHTML = '<span class="dot"></span>' + (stateLabels[st.state] || st.state);
        }
        syncNetwork(st);
        syncActions(st);
      })
      .catch(function () { /* console is shutting down */ });
  }

  function stateClass(state) {
    if (state === "running") { return "ok"; }
    if (state === "error") { return "bad"; }
    if (state === "starting" || state === "restarting" || state === "stopping") { return "busy"; }
    return "idle";
  }

  if (document.querySelector("[data-state-for], [data-live-net]")) {
    setInterval(refreshStatus, 2000);
  }

  /* ---------------------------------------------------------------- logs */
  var log = document.getElementById("log");
  if (!log) { return; }

  var filter = document.getElementById("log-filter");
  var follow = document.getElementById("log-follow");
  var wrap = document.getElementById("log-wrap");
  var streamState = document.getElementById("stream-state");
  var clr = document.getElementById("log-clear");
  var download = document.getElementById("log-download");

  var lastSeq = 0;
  Array.prototype.forEach.call(log.querySelectorAll(".log-line[data-seq]"), function (el) {
    var seq = parseInt(el.getAttribute("data-seq"), 10);
    if (!isNaN(seq) && seq > lastSeq) { lastSeq = seq; }
  });

  function matches(text) {
    if (!filter || !filter.value) { return true; }
    return text.toLowerCase().indexOf(filter.value.toLowerCase()) !== -1;
  }

  function applyFilter() {
    Array.prototype.forEach.call(log.querySelectorAll(".log-line"), function (line) {
      line.style.display = matches(line.textContent) ? "" : "none";
    });
  }

  function append(line) {
    // lastSeq is seeded from the lines the page already contains. Anything at or
    // below it was rendered before this stream started, so showing it again
    // would duplicate the log (the page HTML carries the tail, the stream only
    // carries what happens next).
    if (line.seq) {
      if (line.seq <= lastSeq) { return; }
      lastSeq = line.seq;
    }
    var time = document.createElement("span");
    time.className = "log-time";
    time.textContent = line.t || "";
    var row = document.createElement("span");
    row.className = "log-line";
    if (line.seq) { row.setAttribute("data-seq", String(line.seq)); }
    if (/\b(ERROR|FATAL|Exception)\b/.test(line.text)) { row.className += " err"; }
    else if (/\b(WARN|warning)\b/.test(line.text)) { row.className += " warn"; }
    row.appendChild(time);
    row.appendChild(document.createTextNode(" " + line.text));
    if (!matches(row.textContent)) { row.style.display = "none"; }
    log.appendChild(row);
    while (log.childElementCount > 4000) {
      log.removeChild(log.firstElementChild);
    }
    if (!follow || follow.checked) {
      log.scrollTop = log.scrollHeight;
    }
  }

  if (filter) { filter.addEventListener("input", applyFilter); }
  if (wrap) {
    wrap.addEventListener("change", function () {
      log.classList.toggle("nowrap", !wrap.checked);
      log.style.whiteSpace = wrap.checked ? "pre-wrap" : "pre";
    });
  }
  if (clr) {
    clr.addEventListener("click", function () {
      log.innerHTML = "";
    });
  }
  if (download) {
    download.addEventListener("click", function () {
      var text = Array.prototype.map.call(log.querySelectorAll(".log-line"), function (l) {
        return l.textContent;
      }).join("\r\n");
      var blob = new Blob([text], { type: "text/plain;charset=utf-8" });
      var a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = "guacwin-" + new Date().toISOString().replace(/[:.]/g, "-") + ".log";
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      setTimeout(function () { URL.revokeObjectURL(a.href); }, 1000);
    });
  }

  log.scrollTop = log.scrollHeight;

  if (!window.EventSource) {
    if (streamState) { streamState.textContent = "非対応ブラウザ"; }
    return;
  }

  // Ask for the lines after the ones the page already shows. Without this the
  // stream would either replay the whole buffer (every line twice) or lose a
  // line that arrives between rendering and connecting.
  var streamURL = "/api/logs?tail=0";
  if (lastSeq > 0) { streamURL += "&since=" + lastSeq; }
  var source = new EventSource(streamURL);
  source.onopen = function () {
    if (streamState) {
      streamState.textContent = "接続中";
      streamState.className = "pill ok";
    }
  };
  source.onerror = function () {
    if (streamState) {
      streamState.textContent = "再接続待ち";
      streamState.className = "pill bad";
    }
  };
  source.onmessage = function (ev) {
    try {
      append(JSON.parse(ev.data));
    } catch (e) { /* ignore malformed frame */ }
  };
})();

/* ------------------------------------------------ protocol field switching */
(function () {
  "use strict";
  var forms = document.querySelectorAll("form");
  Array.prototype.forEach.call(forms, function (form) {
    var select = form.querySelector("select.proto-select");
    if (!select) { return; }
    var sets = form.querySelectorAll("fieldset.proto-set");
    function apply() {
      var protocol = select.value;
      Array.prototype.forEach.call(sets, function (set) {
        var on = set.getAttribute("data-protocol") === protocol;
        set.hidden = !on;
        set.disabled = !on;
      });
    }
    select.addEventListener("change", apply);
    apply();
  });
})();

/* ----------------------------------------------------------- Monaco editor */
(function () {
  "use strict";
  var host = document.getElementById("xml-editor");
  if (!host || !window.require) { return; }

  var stateEl = document.getElementById("xml-state");
  var detailEl = document.getElementById("xml-detail");
  var saveBtn = document.getElementById("xml-save");
  var reloadBtn = document.getElementById("xml-reload");
  var formatBtn = document.getElementById("xml-format");
  var dirty = false;

  function setState(text, kind, detail) {
    if (stateEl) {
      stateEl.textContent = text;
      stateEl.className = "pill " + (kind || "idle");
    }
    if (detailEl) { detailEl.textContent = detail || ""; }
  }

  window.require.config({ paths: { vs: "/static/monaco/vs" } });
  window.MonacoEnvironment = {
    getWorkerUrl: function () { return "/static/monaco/vs/base/worker/workerMain.js"; }
  };

  window.require(["vs/editor/editor.main"], function (monaco) {
    var editor = monaco.editor.create(host, {
      value: "",
      language: "xml",
      theme: "vs-dark",
      automaticLayout: true,
      fontSize: 13,
      fontFamily: "Cascadia Mono, Consolas, Yu Gothic UI, monospace",
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      tabSize: 2,
      insertSpaces: true,
      renderWhitespace: "selection",
      wordWrap: "off"
    });

    function setValue(text) {
      var model = editor.getModel();
      if (model) { model.setValue(text); }
      dirty = false;
    }

    function load() {
      setState("読み込み中", "busy");
      fetch("/api/user-mapping-xml", { cache: "no-store" })
        .then(function (r) { return r.json(); })
        .then(function (data) {
          if (!data.ok) { throw new Error(data.error || "読み込めませんでした"); }
          setValue(data.xml || "");
          setState("読み込み済み", "ok", data.path || "");
        })
        .catch(function (err) { setState("読み込み失敗", "bad", String(err.message || err)); });
    }

    function save() {
      var text = editor.getValue();
      setState("保存中", "busy");
      fetch("/api/user-mapping-xml", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-GuacWin-Token": TOKEN },
        body: JSON.stringify({ xml: text })
      }).then(function (r) {
        return r.json().catch(function () { return {}; }).then(function (data) {
          data.ok = r.ok && data.ok !== false;
          return data;
        });
      }).then(function (data) {
        if (!data.ok) { throw new Error(data.error || "保存できませんでした"); }
        dirty = false;
        if (data.warning) {
          setState("保存しました (要確認)", "busy", data.warning);
        } else {
          setState("保存しました", "ok", data.path || "");
        }
      }).catch(function (err) {
        setState("保存できません", "bad", String(err.message || err));
      });
    }

    function formatXML(text) {
      var doc = new DOMParser().parseFromString(text, "application/xml");
      if (doc.getElementsByTagName("parsererror").length > 0) {
        throw new Error("XML を解析できません。括弧や閉じタグを確認してください");
      }
      var serialized = new XMLSerializer().serializeToString(doc);
      var withBreaks = serialized.replace(/(>)(<)(\/*)/g, "$1\n$2$3");
      var pad = 0;
      var out = [];
      withBreaks.split("\n").forEach(function (node) {
        node = node.trim();
        if (!node) { return; }
        var closes = /^<\//.test(node);
        if (closes) { pad = Math.max(pad - 1, 0); }
        out.push(new Array(pad + 1).join("  ") + node);
        var opens = /^<[^!?\/][^>]*[^\/]>$/.test(node) && !/^<[^>]+\/>$/.test(node);
        if (opens) { pad += 1; }
      });
      return out.join("\n") + "\n";
    }

    editor.onDidChangeModelContent(function () {
      if (!dirty) {
        dirty = true;
        setState("未保存の変更", "busy");
      }
    });

    if (saveBtn) { saveBtn.addEventListener("click", save); }
    if (reloadBtn) {
      reloadBtn.addEventListener("click", function () {
        if (dirty && !window.confirm("保存していない変更を破棄して再読み込みしますか？")) { return; }
        load();
      });
    }
    if (formatBtn) {
      formatBtn.addEventListener("click", function () {
        try {
          editor.setValue(formatXML(editor.getValue()));
          dirty = true;
          setState("整形しました (未保存)", "busy");
        } catch (err) {
          setState("整形できません", "bad", String(err.message || err));
        }
      });
    }
    editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, save);
    window.addEventListener("beforeunload", function (ev) {
      if (dirty) {
        ev.preventDefault();
        ev.returnValue = "";
      }
    });

    load();
  });
})();

/* ------------------------------------------------- ASCII connection names */
/* The Guacamole 1.6.0 client Base64-encodes the connection name with btoa(),
 * which throws for anything above U+00FF. Catching it here gives the user an
 * explanation before the form is sent; the server validates again. */
(function () {
  "use strict";
  var inputs = document.querySelectorAll("input[data-ascii-name]");
  Array.prototype.forEach.call(inputs, function (input) {
    function validate() {
      var bad = /[^\x20-\x7E]/.test(input.value);
      input.setCustomValidity(bad
        ? "接続名には半角英数字と記号だけを使えます (日本語は Guacamole の制約で使えません)"
        : "");
    }
    input.addEventListener("input", validate);
    validate();
  });
})();

/* --------------------------------------------------- temporary guest SSH */
/* The appliance runs dropbear only while the console asks for it. The password
 * is generated by the server for every request, never reused, and the guest
 * stops the server again when the lifetime ends. */
(function () {
  "use strict";

  var meta = document.querySelector('meta[name="guacwin-token"]');
  var TOKEN = meta ? meta.getAttribute("content") : "";

  function postJSON(url, body) {
    return fetch(url, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-GuacWin-Token": TOKEN },
      body: JSON.stringify(body || {})
    }).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (data) {
        data.ok = res.ok && data.ok !== false;
        return data;
      });
    });
  }

  var state = document.getElementById("debug-ssh-state");
  var password = document.getElementById("debug-ssh-password");
  var detail = document.getElementById("debug-ssh-detail");
  var conn = document.getElementById("debug-ssh-conn");
  var sayBox = document.getElementById("debug-ssh-result");

  function say(text, isError) {
    if (!sayBox) { return; }
    sayBox.textContent = text;
    sayBox.style.color = isError ? "var(--bad)" : "var(--muted)";
  }

  function paint(st) {
    if (!st || !state) { return; }
    state.textContent = st.active ? "ON" : "OFF";
    state.className = "pill " + (st.active ? "ok" : "bad");
    if (password) {
      password.innerHTML = st.active && st.password
        ? "<code>" + st.password + "</code>"
        : "有効にすると自動で発行されます";
    }
    if (detail) { detail.textContent = st.detail || "停止しています"; }
    if (conn) {
      conn.innerHTML = st.connection
        ? "<code>" + st.connection + "</code> を追加済み (Guacamole にログインし直すと表示されます)"
        : "未追加";
    }
  }

  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("[data-debug-ssh]");
    if (!btn || btn.disabled) { return; }
    ev.preventDefault();
    var action = btn.getAttribute("data-debug-ssh");
    var ttl = document.getElementById("debug-ssh-ttl");
    var minutes = ttl ? parseInt(ttl.value, 10) : 30;
    say(action === "on" ? "有効にしています..." : "停止しています...", false);
    btn.disabled = true;
    var body = { action: action };
    if (action === "on") {
      // 0 is the "無期限" option: say so explicitly, because a missing minutes
      // field means "use the saved default".
      if (minutes === 0) {
        body.indefinite = true;
      } else {
        body.minutes = minutes;
      }
    }
    postJSON("/api/debug-ssh", body)
      .then(function (data) {
        paint(data.debugSsh);
        if (data.ok) {
          say(action === "on"
            ? "有効にしました。Guacamole からログインし直すと接続が現れます"
            : "停止しました", false);
        } else {
          say(data.error || "失敗しました", true);
        }
      })
      .catch(function (err) { say(String(err), true); })
      .then(function () {
        setTimeout(function () { window.location.reload(); }, 1200);
      });
  });
})();

/* ------------------------------------------------- appliance network probe */
(function () {
  "use strict";

  var meta = document.querySelector('meta[name="guacwin-token"]');
  var TOKEN = meta ? meta.getAttribute("content") : "";

  function postJSON(url, body) {
    return fetch(url, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-GuacWin-Token": TOKEN },
      body: JSON.stringify(body || {})
    }).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (data) {
        data.ok = res.ok && data.ok !== false;
        return data;
      });
    });
  }

  var out = document.getElementById("net-diag-out");

  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("[data-net-diag]");
    if (!btn || btn.disabled) { return; }
    ev.preventDefault();
    var hostInput = document.getElementById("net-diag-host");
    var portInput = document.getElementById("net-diag-port");
    var host = hostInput ? hostInput.value.trim() : "";
    var port = portInput ? parseInt(portInput.value, 10) || 0 : 0;
    if (out) { out.textContent = "診断しています..."; }
    btn.disabled = true;
    postJSON("/api/net-diag", { host: host, port: port })
      .then(function (data) {
        var text = data.report || "";
        if (data.test) {
          text += "\n[接続テスト] " + (data.target ? data.target + " : " : "") + data.test;
        }
        if (data.error) {
          text = data.error + "\n" + text;
        }
        if (out) { out.textContent = text.trim() || "結果がありません"; }
      })
      .catch(function (err) {
        if (out) { out.textContent = "診断できませんでした: " + String(err); }
      })
      .then(function () { btn.disabled = false; });
  });
})();

/* ------------------------------------------------------- guacd answer test */
/* A failed Guacamole connection is most often guacd not answering at all. The
 * button performs the Guacamole handshake against guacd from this PC, so the
 * dashboard shows the real cause instead of "connection refused" inside the
 * client. */
(function () {
  "use strict";

  var meta = document.querySelector('meta[name="guacwin-token"]');
  var TOKEN = meta ? meta.getAttribute("content") : "";
  var out = document.getElementById("guacd-probe-result");

  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("[data-guacd-probe]");
    if (!btn || btn.disabled) { return; }
    ev.preventDefault();
    btn.disabled = true;
    if (out) { out.textContent = "確認しています..."; }
    fetch("/api/guacd-probe", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-GuacWin-Token": TOKEN },
      body: "{}"
    }).then(function (res) {
      return res.json().catch(function () { return {}; });
    }).then(function (data) {
      var p = data.guacdProbe || {};
      var where = data.guacdAddr ? " (" + data.guacdAddr + ")" : "";
      if (out) {
        out.textContent = (p.ok ? "応答あり" : "応答なし") + where + ": " + (p.detail || "");
        out.style.color = p.ok ? "var(--muted)" : "var(--bad)";
      }
      var cell = document.getElementById("guacd-probe");
      if (cell) {
        cell.textContent = (p.ok ? "応答あり" : "応答なし") + where + " " + (p.detail || "");
      }
    }).catch(function (err) {
      if (out) { out.textContent = "確認できませんでした: " + String(err); }
    }).then(function () { btn.disabled = false; });
  });
})();

/* ------------------------------------------------------- TAP adapters */
/* The single IP mode needs a TAP adapter. The buttons find the ones Windows
 * already has and install OpenVPN's signed driver when there is none, so the
 * person does not have to download an installer and retype a connection name. */
(function () {
  "use strict";

  var meta = document.querySelector('meta[name="guacwin-token"]');
  var TOKEN = meta ? meta.getAttribute("content") : "";
  var box = document.getElementById("tap-result");
  var list = document.getElementById("tap-adapters");
  var input = document.querySelector('input[name="tapAdapter"]');
  var tools = document.querySelector("[data-tap-tools]");
  if (!tools) { return; }

  function postJSON(url, body) {
    return fetch(url, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-GuacWin-Token": TOKEN },
      body: JSON.stringify(body || {})
    }).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (data) {
        data.ok = res.ok && data.ok !== false;
        return data;
      });
    });
  }

  function say(text, bad) {
    if (!box) { return; }
    box.textContent = text;
    box.style.color = bad ? "var(--bad)" : "";
  }

  var renameBtn = document.querySelector("[data-tap-rename]");
  var lastDetected = "";

  function fill(data) {
    var adapters = data.adapters || [];
    var names = data.names || "";
    if (list) {
      list.textContent = "";
      adapters.forEach(function (a) {
        var opt = document.createElement("option");
        opt.value = a.name;
        if (a.description) { opt.label = a.description; }
        list.appendChild(opt);
      });
    }
    var chosen = data.first || (adapters.length > 0 ? adapters[0].name : "");
    lastDetected = chosen;
    /* A name QEMU cannot open, or an adapter outside the bridge, are the two
     * reasons the single IP mode ends with no address. Put the name that works
     * into the field instead of the first one Windows happened to list. */
    if (input && chosen && (!input.value.trim() || data.qemuSafe === false && input.value.trim() === chosen)) {
      input.value = chosen;
    }
    if (renameBtn) {
      renameBtn.hidden = !(data.qemuSafe === false && chosen);
    }
    if (adapters.length > 0) {
      var text = "検出: " + (names || chosen);
      if (adapters[0].description) { text += " (" + adapters[0].description + ")"; }
      say(text, false);
      if (data.warning) { say(text + " / " + data.warning, true); }
      else if (data.bridged === false && data.bridgeKnown) {
        say(text + " / この TAP はネットワーク ブリッジに入っていません。TAP と物理 NIC を「ブリッジ接続」でつないでください", true);
      }
    } else {
      say("TAP アダプターが見つかりません。「TAP ドライバを導入」で公式ドライバを入れられます", true);
    }
  }

  function detect(announce) {
    if (announce) { say("TAP アダプターを探しています...", false); }
    return fetch("/api/tap-adapters", { cache: "no-store" })
      .then(function (r) { return r.json(); })
      .then(function (data) {
        if (data.error && (!data.adapters || data.adapters.length === 0)) {
          if (announce) { say(data.error, true); }
          return;
        }
        fill(data);
      })
      .catch(function (err) { if (announce) { say("検出できませんでした: " + String(err), true); } });
  }

  document.addEventListener("click", function (ev) {
    var renameTap = ev.target.closest("[data-tap-rename]");
    if (renameTap && !renameTap.disabled) {
      ev.preventDefault();
      renameTap.disabled = true;
      say("TAP アダプター名を半角に変更しています。UAC の確認が表示されたら「はい」を押してください...", false);
      postJSON("/api/tap-rename", { name: lastDetected })
        .then(function (data) {
          if (!data.ok) {
            say(data.error || "TAP アダプター名を変更できませんでした", true);
            return;
          }
          if (data.renamed) {
            say("TAP アダプター名を「" + data.renamed.new + "」に変更しました。TAP アダプター名の欄も確認して保存してください", false);
          }
          fill(data);
        })
        .catch(function (err) { say("変更できませんでした: " + String(err), true); })
        .then(function () { renameTap.disabled = false; });
      return;
    }
    var detectBtn = ev.target.closest("[data-tap-detect]");
    if (detectBtn) {
      ev.preventDefault();
      detect(true);
      return;
    }
    var installBtn = ev.target.closest("[data-tap-install]");
    if (!installBtn || installBtn.disabled) { return; }
    ev.preventDefault();
    installBtn.disabled = true;
    say("OpenVPN 公式の TAP-Windows ドライバを取得しています。UAC の確認が表示されたら「はい」を押してください...", false);
    postJSON("/api/tap-install", {})
      .then(function (data) {
        if (!data.ok) {
          say(data.error || "TAP ドライバを導入できませんでした", true);
          return;
        }
        fill(data);
        if (data.warning) { say(data.warning, true); }
        else { say("TAP ドライバを導入しました。検出したアダプター名を TAP アダプター名に入力して保存してください", false); }
      })
      .catch(function (err) { say("導入できませんでした: " + String(err), true); })
      .then(function () { installBtn.disabled = false; });
  });

  // The page opens with the saved mode; if it is already 単独 IP, show the
  // adapters that exist without waiting for a click.
  var bridged = document.querySelector('input[name="networkMode"][value="bridged"]');
  if (bridged && bridged.checked) { detect(false); }
})();

// Connection cards: each connection is a <details class="conn-card">. The
// whole header bar is the <summary>, so one click folds the card away without
// touching the form inside it. The fold state is remembered per account and
// connection name, and the two toolbar buttons fold or unfold every card.
(function () {
  var cards = Array.prototype.slice.call(document.querySelectorAll("details.conn-card"));
  if (!cards.length) { return; }
  var KEY = "guacwin-conn-collapsed";
  function load() {
    try {
      var v = JSON.parse(window.localStorage.getItem(KEY) || "[]");
      return Array.isArray(v) ? v : [];
    } catch (err) { return []; }
  }
  function save(list) {
    try { window.localStorage.setItem(KEY, JSON.stringify(list)); } catch (err) { /* private mode */ }
  }
  function keyOf(card) { return card.getAttribute("data-conn-key") || ""; }
  var collapsed = load();
  cards.forEach(function (card) {
    if (collapsed.indexOf(keyOf(card)) >= 0) { card.removeAttribute("open"); }
    card.addEventListener("toggle", function () {
      var key = keyOf(card);
      if (!key) { return; }
      var list = load();
      var at = list.indexOf(key);
      if (card.open && at >= 0) { list.splice(at, 1); }
      else if (!card.open && at < 0) { list.push(key); }
      save(list);
    });
  });
  Array.prototype.forEach.call(document.querySelectorAll("[data-conn-action]"), function (btn) {
    btn.addEventListener("click", function () {
      var unfold = btn.getAttribute("data-conn-action") === "open";
      var list = [];
      cards.forEach(function (card) {
        card.open = unfold;
        if (!unfold) { list.push(keyOf(card)); }
      });
      save(list);
    });
  });
})();
