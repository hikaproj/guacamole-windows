package console

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestDebugSSHRefusesWithoutToken keeps the guest control channel behind the
// console's per-run token.
func TestDebugSSHRefusesWithoutToken(t *testing.T) {
	_, cfg, stop := testServer(t)
	defer stop()

	req, _ := http.NewRequest(http.MethodPost, cfg.ConsoleURL()+"api/debug-ssh",
		strings.NewReader(`{"action":"on"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}

// TestDebugSSHReportsTheStoppedAppliance covers the answer the page shows when
// the stack is not running: nothing is switched on silently.
func TestDebugSSHReportsTheStoppedAppliance(t *testing.T) {
	srv, cfg, stop := testServer(t)
	defer stop()

	req, _ := http.NewRequest(http.MethodPost, cfg.ConsoleURL()+"api/debug-ssh",
		strings.NewReader(`{"action":"on","minutes":15}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GuacWin-Token", srv.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("a stopped appliance must not report success (status %d)", resp.StatusCode)
	}
	var doc struct {
		OK       bool `json:"ok"`
		DebugSSH struct {
			Active bool `json:"active"`
		} `json:"debugSsh"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.OK || doc.DebugSSH.Active {
		t.Fatalf("unexpected answer: %+v", doc)
	}
}

// TestNetDiagNeedsTheAppliance makes the diagnostic honest: it reports that the
// guest cannot be reached instead of returning an empty report.
func TestNetDiagNeedsTheAppliance(t *testing.T) {
	srv, cfg, stop := testServer(t)
	defer stop()

	req, _ := http.NewRequest(http.MethodPost, cfg.ConsoleURL()+"api/net-diag",
		strings.NewReader(`{"host":"10.0.2.2","port":3389}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GuacWin-Token", srv.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if ok, _ := doc["ok"].(bool); ok {
		t.Fatalf("the diagnostic must fail without a running appliance: %+v", doc)
	}
	if msg, _ := doc["error"].(string); msg == "" {
		t.Fatalf("the diagnostic must explain the failure: %+v", doc)
	}
}

// TestDashboardShowsDebugSSHCard covers the rendered page: the toggle and the
// diagnostics live on the dashboard, and a stopped stack disables them.
func TestDashboardShowsDebugSSHCard(t *testing.T) {
	_, cfg, stop := testServer(t)
	defer stop()

	resp, err := http.Get(cfg.ConsoleURL())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	buf := make([]byte, 200000)
	n, _ := resp.Body.Read(buf)
	page := string(buf[:n])
	for _, want := range []string{"QEMU 内デバッグ SSH", "127.0.0.1:34823", "アプライアンス内のネットワーク診断", "net-diag-out"} {
		if !strings.Contains(page, want) {
			t.Fatalf("dashboard is missing %q", want)
		}
	}
	time.Sleep(10 * time.Millisecond)
}
