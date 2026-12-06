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

  if (document.querySelector("[data-state-for]")) {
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
