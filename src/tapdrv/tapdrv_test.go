package tapdrv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestParseAdaptersJSON covers the three shapes PowerShell can print.
func TestParseAdaptersJSON(t *testing.T) {
	one := []byte(`{"NetConnectionID":"Ethernet 3","Name":"TAP-Windows Adapter V9","DeviceID":"4"}`)
	adapters, err := ParseAdaptersJSON(one)
	if err != nil {
		t.Fatal(err)
	}
	if len(adapters) != 1 || adapters[0].Name != "Ethernet 3" || adapters[0].Description != "TAP-Windows Adapter V9" {
		t.Fatalf("single object = %+v", adapters)
	}

	many := []byte(`[{"NetConnectionID":"GuacWin TAP","Name":"TAP-Windows Adapter V9"},{"NetConnectionID":"","Name":"TAP-Windows Adapter V9"}]`)
	adapters, err = ParseAdaptersJSON(many)
	if err != nil {
		t.Fatal(err)
	}
	if len(adapters) != 1 || adapters[0].Name != "GuacWin TAP" {
		t.Fatalf("array = %+v", adapters)
	}
	if got := Names(adapters); got != "GuacWin TAP" {
		t.Fatalf("Names = %q", got)
	}

	for _, empty := range []string{"", "null", "[]"} {
		adapters, err := ParseAdaptersJSON([]byte(empty))
		if err != nil {
			t.Fatalf("%q: %v", empty, err)
		}
		if len(adapters) != 0 {
			t.Fatalf("%q produced %+v", empty, adapters)
		}
	}
}

// TestFetchFromVerifiesTheHash is the guarantee that nothing unsigned or
// truncated is ever executed: a download whose SHA-256 differs is deleted.
func TestFetchFromVerifiesTheHash(t *testing.T) {
	payload := []byte("fake tap installer payload")
	sum := sha256.Sum256(payload)
	good := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	path, err := FetchFrom(context.Background(), dir, srv.URL+"/tap-windows-test.exe", good, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(payload) {
		t.Fatalf("downloaded file = %q, %v", data, err)
	}
	if filepath.Base(path) != "tap-windows-test.exe" {
		t.Fatalf("file name = %q", filepath.Base(path))
	}

	// A second call reuses the verified file instead of downloading again.
	path2, err := FetchFrom(context.Background(), dir, srv.URL+"/tap-windows-test.exe", good, srv.Client())
	if err != nil || path2 != path {
		t.Fatalf("reuse = %q, %v", path2, err)
	}

	// A file whose hash does not match must not be kept.
	badDir := t.TempDir()
	badURL := srv.URL + "/tap-windows-bad.exe"
	_, err = FetchFrom(context.Background(), badDir, badURL, strings.Repeat("0", 64), srv.Client())
	if err == nil {
		t.Fatal("a mismatched SHA-256 must fail")
	}
	if _, statErr := os.Stat(filepath.Join(badDir, "tap-windows-bad.exe")); !os.IsNotExist(statErr) {
		t.Fatal("the unverified file must be removed")
	}
}

// TestFetchFromRejectsHTTPErrors keeps a 404 page from becoming an installer.
func TestFetchFromRejectsHTTPErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	if _, err := FetchFrom(context.Background(), t.TempDir(), srv.URL+"/x.exe", strings.Repeat("a", 64), srv.Client()); err == nil {
		t.Fatal("HTTP 404 must fail")
	}
}

// TestWaitForAdaptersIsBounded keeps the console button from hanging when no
// adapter ever appears (Linux has none).
func TestWaitForAdaptersIsBounded(t *testing.T) {
	start := time.Now()
	adapters, _ := WaitForAdapters(50 * time.Millisecond)
	if len(adapters) != 0 {
		t.Fatalf("adapters = %+v", adapters)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("WaitForAdapters took %v", elapsed)
	}
}

// TestMatchesTAP documents the names the filter must catch.
func TestMatchesTAP(t *testing.T) {
	for _, name := range []string{"TAP-Windows Adapter V9", "TAP-Win32 Adapter OAS", "OpenVPN Wintun", "Wintun Userspace Tunnel"} {
		if !MatchesTAP(name) {
			t.Fatalf("%q should match", name)
		}
	}
	for _, name := range []string{"Intel(R) Ethernet Connection", "Microsoft Wi-Fi Direct Virtual Adapter"} {
		if MatchesTAP(name) {
			t.Fatalf("%q should not match", name)
		}
	}
}

// TestQEMUSafeName covers the rule QEMU imposes: its Windows TAP backend reads
// the connection name in the ANSI code page and compares it with strcmp against
// a UTF-8 command line, so only printable ASCII can ever match.
func TestQEMUSafeName(t *testing.T) {
	safe := []string{"GuacWin-TAP", "Ethernet 3", "Local Area Connection", "tap0"}
	for _, name := range safe {
		if !QEMUSafeName(name) {
			t.Fatalf("%q should be usable by QEMU", name)
		}
	}
	unsafe := []string{"", "   ", "イーサネット 2", "ローカル エリア接続", "TAP,1", "TAPé", "TAP\t1"}
	for _, name := range unsafe {
		if QEMUSafeName(name) {
			t.Fatalf("%q must not be treated as a name QEMU can open", name)
		}
	}
}

// TestChooseAdapterAndSuggestedName covers what the installer and the settings
// page do when Windows created the adapter with a Japanese name.
func TestChooseAdapterAndSuggestedName(t *testing.T) {
	adapters := []Adapter{{Name: "イーサネット 2", Description: "TAP-Windows Adapter V9"}}
	name, rename := ChooseAdapter(adapters)
	if name != "イーサネット 2" || !rename {
		t.Fatalf("ChooseAdapter = %q, %v; want the adapter with rename", name, rename)
	}
	if got := SuggestedAdapterName(adapters); got != DefaultAdapterName {
		t.Fatalf("suggested = %q, want %q", got, DefaultAdapterName)
	}

	// An adapter QEMU can open wins over a Japanese one, so an existing
	// working setup is never renamed for no reason.
	mixed := []Adapter{{Name: "イーサネット 2"}, {Name: "GuacWin-TAP"}}
	name, rename = ChooseAdapter(mixed)
	if name != "GuacWin-TAP" || rename {
		t.Fatalf("ChooseAdapter(mixed) = %q, %v", name, rename)
	}

	// A name that is taken gets a suffix.
	taken := []Adapter{{Name: "イーサネット 2"}, {Name: DefaultAdapterName}}
	if got := SuggestedAdapterName(taken); got != DefaultAdapterName+"-2" {
		t.Fatalf("suggested = %q", got)
	}

	if name, _ := ChooseAdapter(nil); name != "" {
		t.Fatalf("ChooseAdapter(nil) = %q", name)
	}
}

// TestParseNetworkReportJSON covers the bridges and bridge members the single
// IP mode needs, in both the array and the single object shapes PowerShell
// prints.
func TestParseNetworkReportJSON(t *testing.T) {
	report, err := ParseNetworkReportJSON([]byte(`{
		"adapters": [{"NetConnectionID":"GuacWin-TAP","Name":"TAP-Windows Adapter V9","Status":"Up"}],
		"bridges": "Network Bridge",
		"bridgeMembers": ["GuacWin-TAP","Ethernet"]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Adapters) != 1 || report.Adapters[0].Name != "GuacWin-TAP" {
		t.Fatalf("adapters = %+v", report.Adapters)
	}
	if len(report.Bridges) != 1 || report.Bridges[0] != "Network Bridge" {
		t.Fatalf("bridges = %+v", report.Bridges)
	}
	if !report.Bridged("GuacWin-TAP") {
		t.Fatal("GuacWin-TAP should be reported as bridged")
	}
	if report.Bridged("Wi-Fi") {
		t.Fatal("Wi-Fi is not a bridge member")
	}

	// A plain adapter array (the older Get-CimInstance fallback) still parses.
	plain, err := ParseNetworkReportJSON([]byte(`[{"NetConnectionID":"GuacWin-TAP","Name":"TAP-Windows Adapter V9"}]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(plain.Adapters) != 1 || plain.Bridged("GuacWin-TAP") {
		t.Fatalf("plain = %+v", plain)
	}
	if plain.BridgeKnown {
		t.Fatal("a plain adapter array says nothing about bridges")
	}
	if !report.BridgeKnown {
		t.Fatal("the report script answered about bridges, so BridgeKnown must be true")
	}

	empty, err := ParseNetworkReportJSON([]byte(""))
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Adapters) != 0 || len(empty.Bridges) != 0 {
		t.Fatalf("empty = %+v", empty)
	}
}
