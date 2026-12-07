package console

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"guacwin/src/supervisor"
)

// TestStatusCarriesTheLiveApplianceNetwork keeps /api/status the single source
// of the address the pages poll: the network report (address, gateway, DNS)
// travels with the rest of the status.
func TestStatusCarriesTheLiveApplianceNetwork(t *testing.T) {
	_, cfg, stop := testServer(t)
	defer stop()

	resp, err := http.Get(cfg.ConsoleURL() + "api/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc struct {
		NetworkMode  string                  `json:"networkMode"`
		SSHEndpoint  string                  `json:"sshEndpoint"`
		GuacdAddr    string                  `json:"guacdAddr"`
		Network      supervisor.NetworkState `json:"network"`
		GuestAddress string                  `json:"guestAddress"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.NetworkMode == "" {
		t.Fatal("networkMode must be present")
	}
	if doc.SSHEndpoint == "" || doc.SSHEndpoint == "-" {
		t.Fatalf("sshEndpoint = %q", doc.SSHEndpoint)
	}
	// Nothing is running, so the address is not known yet; the page must still
	// receive the field so it can show 取得中... instead of a stale value.
	if doc.Network.Address != "" {
		t.Fatalf("a stopped stack reported an address: %+v", doc.Network)
	}
}

// TestPagesShowTheCurrentVMIP covers the display the user asked for: the
// dashboard and the settings page both name the VM's current IP, gateway and
// DNS, and mark it as 取得中... until the guest answers.
func TestPagesShowTheCurrentVMIP(t *testing.T) {
	_, cfg, stop := testServer(t)
	defer stop()

	for _, page := range []string{"", "settings"} {
		body := getPage(t, cfg.ConsoleURL()+page)
		for _, want := range []string{"現在の VM IP", "取得中...", "data-live-net"} {
			if !strings.Contains(body, want) {
				t.Fatalf("/%s に %q がありません", page, want)
			}
		}
	}

	dashboard := getPage(t, cfg.ConsoleURL())
	for _, want := range []string{"ゲートウェイ (VM)", "DNS (VM)", `id="vm-ip"`} {
		if !strings.Contains(dashboard, want) {
			t.Fatalf("dashboard に %q がありません", want)
		}
	}
}

// TestSettingsOffersTAPInstall covers the single IP mode's missing half: the
// page detects TAP adapters and installs OpenVPN's driver without leaving the
// console.
func TestSettingsOffersTAPInstall(t *testing.T) {
	_, cfg, stop := testServer(t)
	defer stop()

	body := getPage(t, cfg.ConsoleURL()+"settings")
	for _, want := range []string{
		"TAP アダプターを検出",
		"TAP ドライバを導入",
		"data-tap-install",
		"data-tap-detect",
		"tap-windows",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("/settings に %q がありません", want)
		}
	}
}

// TestTapEndpointsAnswer checks the two endpoints the buttons use. On a Linux
// build machine the adapter list is empty with a clear message, and the driver
// version/URL/hash are always reported so a person can verify the download.
func TestTapEndpointsAnswer(t *testing.T) {
	srv, cfg, stop := testServer(t)
	defer stop()

	resp, err := http.Get(cfg.ConsoleURL() + "api/tap-adapters")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var answer struct {
		OK     bool `json:"ok"`
		Driver struct {
			Version string `json:"version"`
			URL     string `json:"url"`
			SHA256  string `json:"sha256"`
		} `json:"driver"`
		Names string `json:"names"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatal(err)
	}
	if answer.Driver.Version == "" || !strings.HasPrefix(answer.Driver.URL, "https://build.openvpn.net/") || len(answer.Driver.SHA256) != 64 {
		t.Fatalf("driver info = %+v", answer.Driver)
	}
	if answer.Names != "" {
		t.Fatalf("no adapters expected here, got %q", answer.Names)
	}

	// The install endpoint needs the per-run token, like every state changing
	// console call.
	resp2, err := http.Post(cfg.ConsoleURL()+"api/tap-install", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusForbidden {
		t.Fatalf("POST without token = %d, want 403", resp2.StatusCode)
	}
	_ = srv
}
