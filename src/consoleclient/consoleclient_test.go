package consoleclient

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// serveStatus answers /api/status like the console does.
func serveStatus(t *testing.T, product string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Info{
			Product:      product,
			Version:      "1.1.1",
			Service:      true,
			State:        "running",
			ConsoleURL:   "http://127.0.0.1:38180/",
			GuacamoleURL: "http://127.0.0.1:38080/guacamole/",
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func hostOf(t *testing.T, server *httptest.Server) string {
	t.Helper()
	return strings.TrimPrefix(server.URL, "http://")
}

func TestProbeRecognisesConsole(t *testing.T) {
	srv := serveStatus(t, Product)
	info, err := Probe(hostOf(t, srv), 2e9)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if info.Version != "1.1.1" || !info.Service || info.State != "running" {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func TestProbeRejectsOtherProgram(t *testing.T) {
	srv := serveStatus(t, "something-else")
	if _, err := Probe(hostOf(t, srv), 2e9); err != ErrNotGuacWin {
		t.Fatalf("want ErrNotGuacWin, got %v", err)
	}
}

func TestProbeFailsWhenNothingListens(t *testing.T) {
	srv := serveStatus(t, Product)
	addr := hostOf(t, srv)
	srv.Close()
	if _, err := Probe(addr, 500e6); err == nil {
		t.Fatal("expected an error after the server stopped")
	}
	if PortInUse(addr, 300e6) {
		t.Fatal("PortInUse reported a closed port as busy")
	}
}

func TestActionSendsTokenAndAction(t *testing.T) {
	var gotToken, gotAction string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/action", func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("X-GuacWin-Token")
		var body struct {
			Action string `json:"action"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotAction = body.Action
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	if err := Action(hostOf(t, srv), "secret-token", "restart"); err != nil {
		t.Fatalf("Action: %v", err)
	}
	if gotToken != "secret-token" || gotAction != "restart" {
		t.Fatalf("console got token=%q action=%q", gotToken, gotAction)
	}
}

func TestActionReportsConsoleError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/action", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "別の起動・停止処理を実行中です"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	err := Action(hostOf(t, srv), "t", "start")
	if err == nil || !strings.Contains(err.Error(), "実行中") {
		t.Fatalf("want the console error, got %v", err)
	}
}

func TestTokenFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := TokenPath(dir)
	if filepath.Base(path) != TokenFile {
		t.Fatalf("unexpected token file name: %s", path)
	}
	if _, err := ReadToken(dir); err == nil {
		t.Fatal("a missing token file must be an error")
	}
	if err := os.WriteFile(path, []byte("abc123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	token, err := ReadToken(dir)
	if err != nil || token != "abc123" {
		t.Fatalf("ReadToken = %q, %v", token, err)
	}
}
