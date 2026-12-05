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
          say(isOpen ? "ブラウザを起動しました" : "要求を受け付けました", false);
        } else {
          say(data.error || "失敗しました", true);
        }
      })
      .catch(function (err) {
        say(String(err), true);
      })
      .then(function () {
        setTimeout(function () { btn.disabled = false; }, 1200);
        refreshStatus();
      });
  });

  /* -------------------------------------------------------------- status */
  var stateLabels = {
    running: "稼働中",
    starting: "起動中",
    stopping: "停止中",
    error: "エラー",
    stopped: "停止"
  };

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
      })
      .catch(function () { /* console is shutting down */ });
  }

  function stateClass(state) {
    if (state === "running") { return "ok"; }
    if (state === "error") { return "bad"; }
    if (state === "starting" || state === "stopping") { return "busy"; }
    return "idle";
  }

  if (document.querySelector("[data-state-for]")) {
    setInterval(refreshStatus, 4000);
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
    var time = document.createElement("span");
    time.className = "log-time";
    time.textContent = line.t || "";
    var row = document.createElement("span");
    row.className = "log-line";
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

  var source = new EventSource("/api/logs?tail=0");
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
