package console

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"guacwin/src/guacxml"
)

// handleDebugSSH switches the temporary SSH server inside the QEMU appliance on
// or off, and reports its state.
//
// The server is dropbear, it only exists while the console says so, it is
// published on 127.0.0.1 (never on the LAN) and it closes itself when the
// requested lifetime ends.
func (s *Server) handleDebugSSH(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}
	var req struct {
		Action string `json:"action"`
		// Minutes is the lifetime the user picked. 0 keeps the default.
		Minutes int `json:"minutes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "リクエストが不正です"})
		return
	}
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "on":
		ttl := time.Duration(req.Minutes) * time.Minute
		if ttl <= 0 {
			ttl = 30 * time.Minute
		}
		st, err := s.sup.EnableDebugSSH(ttl)
		if err != nil {
			writeJSONStatus(w, http.StatusConflict, map[string]any{
				"ok": false, "error": err.Error(), "debugSsh": st,
			})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "debugSsh": st, "guacamoleUrl": s.cfg.GuacamoleURL()})
	case "off":
		if err := s.sup.DisableDebugSSH(); err != nil {
			writeJSONStatus(w, http.StatusConflict, map[string]any{
				"ok": false, "error": err.Error(), "debugSsh": s.sup.DebugSSHStatus(),
			})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "debugSsh": s.sup.DebugSSHStatus()})
	case "status":
		writeJSON(w, map[string]any{"ok": true, "debugSsh": s.sup.RefreshDebugSSHStatus()})
	default:
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "不明な操作です"})
	}
}

// handleNetDiag answers with the guest's own network state and optionally tests
// one target the way guacd would connect to it.
//
// This is the answer to "why does 10.0.2.2 / 192.168.x.x not connect": the
// report comes from inside the appliance, so it shows whether the interface,
// the route and DNS are up there, and whether a TCP connection to the target
// succeeds from the guest.
func (s *Server) handleNetDiag(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}
	var req struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)

	report, err := s.sup.NetworkReport(r.Context())
	answer := map[string]any{"ok": err == nil, "report": report}
	if err != nil {
		answer["error"] = err.Error()
		writeJSONStatus(w, http.StatusConflict, answer)
		return
	}

	host := strings.TrimSpace(req.Host)
	port := req.Port
	if host != "" && port > 0 {
		if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && ip.IsLoopback() {
			// From inside the appliance, 127.0.0.1 is the appliance itself.
			host = guacxml.GuestHostAlias
			answer["rewritten"] = host
		}
		result, testErr := s.sup.TestTarget(r.Context(), host, port)
		if testErr != nil {
			answer["test"] = "テストできませんでした: " + testErr.Error()
			answer["testOk"] = false
		} else {
			answer["test"] = result
			answer["testOk"] = strings.Contains(result, "reachable")
			answer["target"] = fmt.Sprintf("%s:%d", host, port)
		}
	}
	writeJSON(w, answer)
}
