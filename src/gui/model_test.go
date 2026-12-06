package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guacwin/src/config"
	"guacwin/src/platform"
)

func TestParseArgs(t *testing.T) {
	o, err := ParseArgs([]string{"--root", `C:\Program Files\GuacWin`})
	if err != nil {
		t.Fatal(err)
	}
	if o.Root != `C:\Program Files\GuacWin` {
		t.Fatalf("root = %q", o.Root)
	}
	o, err = ParseArgs([]string{"--config=C:\\Data\\GuacWin\\config\\guacwin.json"})
	if err != nil {
		t.Fatal(err)
	}
	if o.ConfigPath == "" {
		t.Fatal("config path was not read")
	}
	if _, err := ParseArgs([]string{"--nonsense"}); err == nil {
		t.Fatal("unknown options must be rejected")
	}
	if _, err := ParseArgs([]string{"--root"}); err == nil {
		t.Fatal("a missing value must be rejected")
	}
}

func TestResolveRootFromConfigFile(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "GuacWin")
	file := filepath.Join(root, "config", "guacwin.json")
	got, err := ResolveRoot(Options{ConfigPath: file}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(got, root) {
		t.Fatalf("ResolveRoot = %q, want %q", got, root)
	}
	// A folder passed to --config is the root itself.
	got, err = ResolveRoot(Options{ConfigPath: root}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(got, root) {
		t.Fatalf("ResolveRoot(folder) = %q, want %q", got, root)
	}
}

func TestParseDelay(t *testing.T) {
	for _, good := range []string{"0", "15", "120", " 45 "} {
		if _, err := ParseDelay(good); err != nil {
			t.Fatalf("ParseDelay(%q): %v", good, err)
		}
	}
	n, err := ParseDelay("")
	if err != nil || n != 0 {
		t.Fatalf("an empty delay must become 0, got %d, %v", n, err)
	}
	for _, bad := range []string{"abc", "-1", "86401"} {
		if _, err := ParseDelay(bad); err == nil {
			t.Fatalf("ParseDelay(%q) must fail", bad)
		}
	}
}

func TestModeIndexAndLabel(t *testing.T) {
	for i := 0; i < 4; i++ {
		if got := ModeIndex(ModeAt(i)); got != i {
			t.Fatalf("ModeIndex(ModeAt(%d)) = %d", i, got)
		}
	}
	if got := ModeIndex("unknown"); got != 0 {
		t.Fatalf("an unknown mode must select the first button, got %d", got)
	}
	if !ModeNeedsService(config.AutoStartBeforeLogonDelayed) {
		t.Fatal("delayed service mode must need the service")
	}
	if ModeNeedsService(config.AutoStartAfterLogon) {
		t.Fatal("the logon mode does not use the service")
	}
	if ModeLabel(config.AutoStartAfterLogon) == config.AutoStartAfterLogon {
		t.Fatal("the label must be human readable")
	}
}

func TestFormatStatusShowsMissingService(t *testing.T) {
	cfg := config.Default(t.TempDir())
	text := FormatStatus(cfg, `C:\Program Files\GuacWin\guacwin.exe`, platform.AutoStartState{})
	for _, want := range []string{"サービス", "未登録", "自動起動 (OS)", "管理者権限"} {
		if !strings.Contains(text, want) {
			t.Fatalf("status text must contain %q:\n%s", want, text)
		}
	}
}

func TestLauncherPathPrefersGuacwinExe(t *testing.T) {
	dir := t.TempDir()
	autostart := filepath.Join(dir, "guacwin-autostart.exe")
	launcher := filepath.Join(dir, "guacwin.exe")
	if err := os.WriteFile(launcher, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LauncherPath(autostart); got != launcher {
		t.Fatalf("LauncherPath = %q, want %q", got, launcher)
	}
	empty := t.TempDir()
	if got := LauncherPath(filepath.Join(empty, "guacwin-autostart.exe")); got != filepath.Join(empty, "guacwin-autostart.exe") {
		t.Fatalf("LauncherPath without guacwin.exe = %q", got)
	}
}
