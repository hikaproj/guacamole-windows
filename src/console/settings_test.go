package console

import (
	"net/url"
	"strings"
	"testing"

	"guacwin/src/config"
)

// settingsForm posts the whole settings page. The hidden formVersion field is
// what tells the handler that the network and SSH fields are part of this
// submission.
func settingsForm(srv *Server) url.Values {
	return url.Values{
		"token":         {srv.Token()},
		"formVersion":   {"2"},
		"consoleBind":   {config.ConsoleBindLoopback},
		"tomcatPort":    {"38080"},
		"shutdownPort":  {"38005"},
		"guacdPort":     {"34822"},
		"sshPort":       {"34823"},
		"controlPort":   {"34824"},
		"heapMB":        {"768"},
		"memoryMB":      {"512"},
		"cpus":          {"2"},
		"autoStartMode": {"none"},
		"networkMode":   {"nat"},
		"ipMode":        {"dhcp"},
		"prefixLength":  {"24"},
	}
}

// TestSettingsPageOffersNetworkModeAndSSH covers the page the user asked for:
// the single IP settings and the SSH password/lifetime controls are on the
// settings page, and the saved password never appears in the HTML.
func TestSettingsPageOffersNetworkModeAndSSH(t *testing.T) {
	srv, cfg, stop := testServer(t)
	defer stop()
	_ = srv

	body := getPage(t, cfg.ConsoleURL()+"settings")
	for _, want := range []string{
		"アプライアンスのネットワーク",
		`name="networkMode"`,
		"単独 IP (ブリッジ / TAP アダプター)",
		`name="tapAdapter"`,
		`name="ipMode"`,
		`name="ipAddress"`,
		`name="netmask"`,
		`name="gateway"`,
		`name="dns"`,
		"QEMU 内 SSH",
		`name="sshPasswordMode"`,
		`name="sshLifetime"`,
		`name="sshPersist"`,
		"無期限",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("/settings に %q がありません", want)
		}
	}
}

// TestSettingsSaveStoresNetworkAndSSH keeps the console form and guacwin.json in
// step, and never empties a saved fixed password by accident.
func TestSettingsSaveStoresNetworkAndSSH(t *testing.T) {
	srv, cfg, stop := testServer(t)
	defer stop()

	form := settingsForm(srv)
	form.Set("networkMode", "bridged")
	form.Set("tapAdapter", "GuacWin TAP")
	form.Set("ipMode", "static")
	form.Set("ipAddress", "192.168.1.50")
	form.Set("netmask", "255.255.255.0")
	form.Set("gateway", "192.168.1.1")
	form.Set("dns", "192.168.1.1,8.8.8.8")
	form.Set("sshPasswordMode", "fixed")
	form.Set("sshPassword", "Secret-Pass-1")
	form.Set("sshLifetime", "indefinite")
	form.Set("sshPersist", "on")

	resp := consoleRequest(t, cfg, "POST", "/settings/save", cfg.ConsoleAddress(), nil, form)
	if resp.StatusCode != 303 {
		t.Fatalf("save = %d, want 303", resp.StatusCode)
	}
	closeBody(t, resp)

	reloaded, err := config.Load(cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Bridged() || reloaded.VM.TapAdapter != "GuacWin TAP" {
		t.Fatalf("network mode not saved: %+v", reloaded.VM)
	}
	if reloaded.VM.IPAddress != "192.168.1.50" || reloaded.VM.PrefixLength != 24 {
		t.Fatalf("static address not saved: %+v", reloaded.VM)
	}
	if reloaded.SSH.PasswordMode != config.SSHPasswordFixed || reloaded.SSH.FixedPassword != "Secret-Pass-1" {
		t.Fatalf("SSH password not saved: %+v", reloaded.SSH)
	}
	if reloaded.SSH.LifetimeMinutes != 0 || !reloaded.SSH.Persist {
		t.Fatalf("lifetime/persist not saved: %+v", reloaded.SSH)
	}

	// The page must not print the saved password.
	body := getPage(t, cfg.ConsoleURL()+"settings")
	if strings.Contains(body, "Secret-Pass-1") {
		t.Fatal("the saved SSH password must not be rendered into the page")
	}

	// Saving again with the password field empty keeps the saved password.
	form = settingsForm(srv)
	form.Set("networkMode", "bridged")
	form.Set("tapAdapter", "GuacWin TAP")
	form.Set("ipMode", "static")
	form.Set("ipAddress", "192.168.1.50")
	form.Set("prefixLength", "24")
	form.Set("gateway", "192.168.1.1")
	form.Set("dns", "192.168.1.1")
	form.Set("sshPasswordMode", "fixed")
	form.Set("sshLifetime", "30")
	resp = consoleRequest(t, cfg, "POST", "/settings/save", cfg.ConsoleAddress(), nil, form)
	if resp.StatusCode != 303 {
		t.Fatalf("second save = %d, want 303", resp.StatusCode)
	}
	closeBody(t, resp)
	reloaded, err = config.Load(cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.SSH.FixedPassword != "Secret-Pass-1" {
		t.Fatalf("an empty field must keep the saved password, got %q", reloaded.SSH.FixedPassword)
	}
	if reloaded.SSH.Persist {
		t.Fatal("an unchecked persist box must turn the setting off")
	}
}

// TestSettingsRejectsAnInvalidSingleIP keeps a typo out of guacwin.json.
func TestSettingsRejectsAnInvalidSingleIP(t *testing.T) {
	srv, cfg, stop := testServer(t)
	defer stop()

	form := settingsForm(srv)
	form.Set("networkMode", "bridged")
	form.Set("tapAdapter", "GuacWin TAP")
	form.Set("ipMode", "static")
	form.Set("ipAddress", "192.168.1.999")
	form.Set("prefixLength", "24")
	resp := consoleRequest(t, cfg, "POST", "/settings/save", cfg.ConsoleAddress(), nil, form)
	if resp.StatusCode != 303 {
		t.Fatalf("redirect expected, got %d", resp.StatusCode)
	}
	closeBody(t, resp)

	reloaded, err := config.Load(cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Bridged() {
		t.Fatal("an invalid address must not be saved")
	}
}
