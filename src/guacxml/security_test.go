package guacxml

import "testing"

// TestReleasePinnedNLA covers the v1.1.8 upgrade: a security=nla written by an
// older GuacWin is removed so FreeRDP negotiates again, while any other
// explicit choice and every non-RDP connection is untouched.
func TestReleasePinnedNLA(t *testing.T) {
	m := &Mapping{Users: []User{{
		Username: "guacadmin",
		Password: "pw",
		Connections: []Connection{
			{Name: "Windows", Protocol: "rdp", Params: []Param{
				{Name: "hostname", Value: "192.168.1.10"},
				{Name: "security", Value: "nla"},
			}},
			{Name: "Xrdp", Protocol: "rdp", Params: []Param{
				{Name: "hostname", Value: "192.168.1.11"},
				{Name: "security", Value: "NLA"},
			}},
			{Name: "Pinned", Protocol: "rdp", Params: []Param{
				{Name: "hostname", Value: "192.168.1.12"},
				{Name: "security", Value: "nla-ext"},
			}},
			{Name: "Desk", Protocol: "vnc", Params: []Param{
				{Name: "hostname", Value: "192.168.1.13"},
				{Name: "security", Value: "nla"},
			}},
		},
	}}}

	changed := m.ReleasePinnedNLA()
	if len(changed) != 2 || changed[0] != "Windows" || changed[1] != "Xrdp" {
		t.Fatalf("変更された接続 = %v, 期待 [Windows Xrdp]", changed)
	}
	if got := m.Users[0].Connections[0].Get("security"); got != "" {
		t.Fatalf("Windows の security が残っています: %q", got)
	}
	if got := m.Users[0].Connections[1].Get("security"); got != "" {
		t.Fatalf("Xrdp の security が残っています: %q", got)
	}
	if got := m.Users[0].Connections[2].Get("security"); got != "nla-ext" {
		t.Fatalf("明示された nla-ext が消えました: %q", got)
	}
	if got := m.Users[0].Connections[3].Get("security"); got != "nla" {
		t.Fatalf("VNC のパラメータが書き換えられました: %q", got)
	}

	// A second pass must be a no-op: the file is not rewritten on every start.
	if again := m.ReleasePinnedNLA(); len(again) != 0 {
		t.Fatalf("2 回目に変更されました: %v", again)
	}
}

// TestNewRDPConnectionDoesNotPinNLA makes sure the console's new-connection
// defaults no longer carry the v1.1.7 NLA pin.
func TestNewRDPConnectionDoesNotPinNLA(t *testing.T) {
	for _, p := range DefaultParams("rdp") {
		if p.Name == "security" && p.Value != "" {
			t.Fatalf("新しい RDP 接続に security=%q が入っています", p.Value)
		}
	}
	if got := Default().Users[0].Connections[0].Get("security"); got != "" {
		t.Fatalf("既定のサンプル接続に security=%q が入っています", got)
	}
}
