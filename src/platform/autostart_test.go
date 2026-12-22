package platform

import "testing"

func TestParseServiceStartMode(t *testing.T) {
	cases := map[string]string{
		"START_TYPE         : 2   AUTO_START":                                       "auto",
		"START_TYPE         : 2   AUTO_START  (DELAYED)":                            "delayed-auto",
		"START_TYPE         : 3   DEMAND_START":                                     "demand",
		"START_TYPE         : 4   DISABLED":                                         "disabled",
		"SERVICE_NAME: GuacWin\n        TYPE               : 10  WIN32_OWN_PROCESS": "",
	}
	for text, want := range cases {
		if got := parseServiceStartMode(text); got != want {
			t.Errorf("parseServiceStartMode(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestParseServiceState(t *testing.T) {
	cases := map[string]string{
		"SERVICE_NAME: GuacWin\n        STATE              : 4  RUNNING":       "RUNNING",
		"SERVICE_NAME: GuacWin\n        STATE              : 1  STOPPED":       "STOPPED",
		"SERVICE_NAME: GuacWin\n        STATE              : 2  START_PENDING": "START_PENDING",
		"": "",
	}
	for text, want := range cases {
		if got := parseServiceState(text); got != want {
			t.Errorf("parseServiceState(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestParseRunEntryOutput(t *testing.T) {
	out := "\r\nHKEY_CURRENT_USER\\Software\\Microsoft\\Windows\\CurrentVersion\\Run\r\n" +
		"    GuacWin    REG_SZ    \"C:\\Program Files\\GuacWin\\guacwin-tray.exe\" --autostart-delay 30\r\n\r\n"
	cmd, ok := parseRunEntryOutput(out)
	want := `"C:\Program Files\GuacWin\guacwin-tray.exe" --autostart-delay 30`
	if !ok || cmd != want {
		t.Fatalf("parseRunEntryOutput = %q, %v", cmd, ok)
	}
	if _, ok := parseRunEntryOutput("HKEY_CURRENT_USER\\...\\Run\r\n"); ok {
		t.Fatal("an entry without REG_SZ must not be reported")
	}
}
