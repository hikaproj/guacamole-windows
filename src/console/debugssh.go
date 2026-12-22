package console

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"guacwin/src/config"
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
		// Minutes is the lifetime the user picked. 0 keeps the saved default.
		Minutes int `json:"minutes"`
		// Indefinite opens the server without a lifetime (0 minutes is not
		// enough to say that: leaving the field out keeps the saved default).
		Indefinite bool `json:"indefinite"`
		// Password and PasswordMode override the saved settings for this one
		// request; empty means "use what is saved".
		Password     string `json:"password"`
		PasswordMode string `json:"passwordMode"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "リクエストが不正です"})
		return
	}
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "on":
		ttl := s.cfg.SSHDuration()
		if req.Indefinite {
			ttl = 0
		} else if req.Minutes > 0 {
			ttl = time.Duration(req.Minutes) * time.Minute
		}
		password := s.cfg.FixedSSHPassword()
		if strings.EqualFold(strings.TrimSpace(req.PasswordMode), config.SSHPasswordRandom) {
			password = ""
		} else if strings.TrimSpace(req.Password) != "" {
			password = strings.TrimSpace(req.Password)
		}
		st, err := s.sup.EnableDebugSSH(ttl, password)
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
			// The person usually means "this PC": NAT reaches it as 10.0.2.2,
			// and bridged mode has to use this PC's LAN address instead.
			if s.cfg.Bridged() {
				if lan := s.cfg.PrimaryLANIPv4(); lan != "" {
					host = lan
					answer["rewritten"] = host
				}
			} else {
				host = guacxml.GuestHostAlias
				answer["rewritten"] = host
			}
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
