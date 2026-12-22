package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQuoteWindowsArgs(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"autostart", "apply", "--mode", "before_logon"}, "autostart apply --mode before_logon"},
		{[]string{`C:\Program Files\GuacWin\guacwin.exe`}, `"C:\Program Files\GuacWin\guacwin.exe"`},
		{[]string{"--root", `C:\ProgramData\GuacWin`}, `--root C:\ProgramData\GuacWin`},
		{[]string{`C:\Program Files\GuacWin\`}, `"C:\Program Files\GuacWin\\"`},
		{[]string{`say "hi"`}, `"say \"hi\""`},
		{[]string{`a\"b`}, `"a\\\"b"`},
		{[]string{""}, `""`},
		{[]string{"a b", "c"}, `"a b" c`},
		// Japanese and spaces in one path: the quoting must keep it intact.
		{[]string{"--root", `C:\Users\山田 太郎\AppData\Local\GuacWin`},
			`--root "C:\Users\山田 太郎\AppData\Local\GuacWin"`},
		// A Japanese path without spaces needs no quotes: CommandLineToArgvW
		// only splits on spaces and tabs.
		{[]string{`C:\ツール\GuacWin\guacwin.exe`, "console"},
			`C:\ツール\GuacWin\guacwin.exe console`},
		{[]string{`C:\Users\山田\GuacWin\`}, `C:\Users\山田\GuacWin\`},
	}
	for _, c := range cases {
		if got := QuoteWindowsArgs(c.args); got != c.want {
			t.Errorf("QuoteWindowsArgs(%q) = %s, want %s", c.args, got, c.want)
		}
	}
}

func TestAutoStartApplyResultRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "autostart", "apply-1.json")
	want := AutoStartApplyResult{
		OK:            false,
		Mode:          AutoStartBeforeLogonDelayed,
		DelaySeconds:  30,
		Scope:         "machine",
		Administrator: true,
		Log:           "既存のサービス GuacWin を使います",
		Error:         "サービスの開始タイミングを delayed-auto に変更できません",
	}
	if err := WriteAutoStartApplyResult(path, want); err != nil {
		t.Fatalf("WriteAutoStartApplyResult: %v", err)
	}
	got, err := ReadAutoStartApplyResult(path)
	if err != nil {
		t.Fatalf("ReadAutoStartApplyResult: %v", err)
	}
	if got.OK != want.OK || got.Mode != want.Mode || got.DelaySeconds != want.DelaySeconds ||
		got.Scope != want.Scope || got.Administrator != want.Administrator ||
		got.Log != want.Log || got.Error != want.Error {
		t.Fatalf("round trip = %+v, want %+v", got, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("result file missing: %v", err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary file was left behind")
	}
}

func TestWriteAutoStartApplyResultWithoutPath(t *testing.T) {
	if err := WriteAutoStartApplyResult("", AutoStartApplyResult{OK: true}); err != nil {
		t.Fatalf("an empty path must be accepted: %v", err)
	}
}

func TestDetectAutoStartMode(t *testing.T) {
	cases := []struct {
		name string
		st   AutoStartState
		want string
	}{
		{"nothing", AutoStartState{}, AutoStartNone},
		{"service", AutoStartState{ServiceRegistered: true, ServiceStartMode: "auto"}, AutoStartBeforeLogon},
		{"delayed service", AutoStartState{ServiceRegistered: true, ServiceStartMode: "delayed-auto"}, AutoStartBeforeLogonDelayed},
		{"run value", AutoStartState{RunEntryExists: true, RunEntryScope: "HKCU"}, AutoStartAfterLogon},
		{"startup shortcut", AutoStartState{StartupShortcutExists: true}, AutoStartAfterLogon},
		{"all users shortcut", AutoStartState{AllUsersShortcutExists: true}, AutoStartAfterLogon},
		{"service wins over a leftover run value",
			AutoStartState{ServiceRegistered: true, ServiceStartMode: "auto", RunEntryExists: true}, AutoStartBeforeLogon},
	}
	for _, c := range cases {
		if got := DetectAutoStartMode(c.st); got != c.want {
			t.Errorf("%s: DetectAutoStartMode = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRunEntryDelay(t *testing.T) {
	cases := []struct {
		command string
		want    int
		ok      bool
	}{
		{`"C:\Program Files\GuacWin\guacwin-tray.exe" --autostart-delay 30`, 30, true},
		{`"C:\GuacWin\guacwin-tray.exe" --autostart-delay 0`, 0, true},
		{`"C:\GuacWin\guacwin-tray.exe" --autostart-delay=45`, 45, true},
		{`"C:\GuacWin\guacwin.exe" tray --autostart-delay 120`, 120, true},
		{`"C:\GuacWin\guacwin-tray.exe"`, 0, false},
		{`"C:\GuacWin\guacwin-tray.exe" --autostart-delay`, 0, false},
		{`"C:\GuacWin\guacwin-tray.exe" --autostart-delay abc`, 0, false},
	}
	for _, c := range cases {
		got, ok := RunEntryDelay(c.command)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("RunEntryDelay(%q) = %d, %v; want %d, %v", c.command, got, ok, c.want, c.ok)
		}
	}
}
