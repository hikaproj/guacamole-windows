package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDefaultValues(t *testing.T) {
	c := Default(`C:\GuacWin`)
	if c.ConsolePort != DefaultConsolePort {
		t.Fatalf("console port = %d", c.ConsolePort)
	}
	if c.Tomcat.Port != DefaultGuacPort || c.Guac.Port != DefaultGuacPort {
		t.Fatalf("tomcat port = %d, guac port = %d", c.Tomcat.Port, c.Guac.Port)
	}
	if c.Tomcat.BindAddr != "127.0.0.1" {
		t.Fatalf("bind addr = %q, must default to loopback", c.Tomcat.BindAddr)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("default config must validate: %v", err)
	}
}

func TestDefaultPortsAreUncommon(t *testing.T) {
	got := map[string]int{
		"console":  DefaultConsolePort,
		"tomcat":   DefaultGuacPort,
		"shutdown": DefaultShutdownPort,
		"guacd":    DefaultGuacdPort,
	}
	want := map[string]int{
		"console":  38180,
		"tomcat":   38080,
		"shutdown": 38005,
		"guacd":    34822,
	}
	common := map[int]string{8080: "HTTP alternate", 8005: "Tomcat shutdown", 4822: "guacd", 18080: "development"}
	seen := map[int]string{}
	for name, p := range got {
		if p != want[name] {
			t.Fatalf("%s default = %d, want %d", name, p, want[name])
		}
		if p >= 49152 {
			t.Fatalf("%s default %d is in the Windows ephemeral range", name, p)
		}
		if why, bad := common[p]; bad {
			t.Fatalf("%s default %d is a common port (%s)", name, p, why)
		}
		if other, dup := seen[p]; dup {
			t.Fatalf("%s and %s share the default port %d", other, name, p)
		}
		seen[p] = name
	}
	if GuacdGuestPort != 4822 {
		t.Fatalf("guacd guest port = %d, want 4822", GuacdGuestPort)
	}
}

func TestAbsResolvesRelativePaths(t *testing.T) {
	c := Default("/opt/guacwin")
	got := c.Abs(filepath.Join("runtime", "tomcat"))
	want := filepath.Join("/opt/guacwin", "runtime", "tomcat")
	if got != want {
		t.Fatalf("Abs = %q, want %q", got, want)
	}
	if c.Abs("/absolute/path") != filepath.Clean("/absolute/path") {
		t.Fatalf("absolute paths must be kept")
	}
}

func TestValidateRejectsDuplicatePorts(t *testing.T) {
	c := Default("/tmp/x")
	c.Tomcat.Port = 9000
	c.Tomcat.ShutdownPort = 9000
	if err := c.Validate(); err == nil {
		t.Fatal("duplicate ports must be rejected")
	}
}

func TestValidateRejectsBadAccel(t *testing.T) {
	c := Default("/tmp/x")
	c.VM.Accel = "haxm"
	if err := c.Validate(); err == nil {
		t.Fatal("unknown accelerator must be rejected")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := Default(dir)
	c.Tomcat.Port = 9123
	c.Guac.Port = 9123
	c.VM.MemoryMB = 1024
	if err := c.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Tomcat.Port != 9123 || loaded.VM.MemoryMB != 1024 {
		t.Fatalf("round trip lost values: %+v", loaded)
	}
	if loaded.Root != dir {
		t.Fatalf("root = %q", loaded.Root)
	}
}

func TestPortableRootDetection(t *testing.T) {
	dir := t.TempDir()
	if PortableRoot(dir) {
		t.Fatal("empty directory must not look portable")
	}
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !PortableRoot(dir) {
		t.Fatal("directory with data/ must look portable")
	}
	if got := DefaultRoot(dir); got != dir {
		t.Fatalf("DefaultRoot = %q, want %q", got, dir)
	}
}

func TestDefaultRootOutsidePortable(t *testing.T) {
	dir := t.TempDir()
	got := DefaultRoot(dir)
	if got == dir {
		t.Fatalf("non portable directory should not be used as root")
	}
	if runtime.GOOS == "windows" && os.Getenv("ProgramData") != "" {
		want := filepath.Join(os.Getenv("ProgramData"), "GuacWin")
		if got != want {
			t.Fatalf("DefaultRoot = %q, want %q", got, want)
		}
	}
}

func TestGuacamoleURL(t *testing.T) {
	c := Default("/tmp/x")
	if got := c.GuacamoleURL(); got != "http://127.0.0.1:38080/guacamole/" {
		t.Fatalf("GuacamoleURL = %q", got)
	}
	c.Guac.ContextPath = "/guac/"
	c.Guac.Port = 0
	c.Tomcat.Port = 9090
	c.normalise()
	if got := c.GuacamoleURL(); got != "http://127.0.0.1:9090/guac/" {
		t.Fatalf("GuacamoleURL after normalise = %q", got)
	}
}

func TestAttachExeRebasesRuntime(t *testing.T) {
	exe := t.TempDir()
	root := filepath.Join(t.TempDir(), "ProgramData", "GuacWin")
	if err := os.MkdirAll(filepath.Join(exe, "runtime", "qemu"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := Default(root)
	if !c.AttachExe(exe) {
		t.Fatal("AttachExe should report a change")
	}
	wantRuntime := filepath.Join(exe, "runtime")
	if c.RuntimeBase() != wantRuntime {
		t.Fatalf("RuntimeBase = %q, want %q", c.RuntimeBase(), wantRuntime)
	}
	if got, want := c.ResourcePath(c.VM.QemuExe), filepath.Join(wantRuntime, "qemu", "qemu-system-x86_64.exe"); got != want {
		t.Fatalf("ResourcePath(QemuExe) = %q, want %q", got, want)
	}
	if got, want := c.VMDir(), filepath.Join(wantRuntime, "vm"); got != want {
		t.Fatalf("VMDir = %q, want %q", got, want)
	}
}

func TestResourcePathWithoutRuntimeFolder(t *testing.T) {
	root := t.TempDir()
	c := Default(root)
	if got, want := c.ResourcePath(c.Tomcat.Home), filepath.Join(root, "runtime", "tomcat"); got != want {
		t.Fatalf("ResourcePath = %q, want %q", got, want)
	}
	abs := filepath.Join(t.TempDir(), "custom", "tomcat")
	c.Tomcat.Home = abs
	if c.ResourcePath(c.Tomcat.Home) != abs {
		t.Fatalf("absolute path must be kept")
	}
}

func TestInstalledMarkerOverridesPortable(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".installed"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := DefaultRoot(dir); got == dir {
		t.Fatalf("an installed copy must not keep user data next to the executable")
	}
}

func TestAutoStartModeValidation(t *testing.T) {
	c := Default(t.TempDir())
	for _, mode := range []string{"", AutoStartNone, AutoStartBeforeLogon, AutoStartBeforeLogonDelayed, AutoStartAfterLogon} {
		c.AutoStartMode = mode
		if err := c.Validate(); err != nil {
			t.Errorf("mode %q must be accepted: %v", mode, err)
		}
	}
	c.AutoStartMode = "sometimes"
	if err := c.Validate(); err == nil {
		t.Fatal("unknown autostart mode must be rejected")
	}
	c.AutoStartMode = AutoStartAfterLogon
	c.AutoStartDelaySeconds = -1
	if err := c.Validate(); err == nil {
		t.Fatal("negative delay must be rejected")
	}
	c.AutoStartDelaySeconds = 86401
	if err := c.Validate(); err == nil {
		t.Fatal("delay above one day must be rejected")
	}
	for _, delay := range []int{0, 15, 30, 60, 120, 86400} {
		c.AutoStartDelaySeconds = delay
		if err := c.Validate(); err != nil {
			t.Errorf("delay %d must be accepted: %v", delay, err)
		}
	}
}

func TestConsoleBindModeDefaultsToLoopback(t *testing.T) {
	c := Default(`C:\GuacWin`)
	if got := c.ConsoleBindModeValue(); got != ConsoleBindLoopback {
		t.Fatalf("default mode = %q, want %q", got, ConsoleBindLoopback)
	}
	if got := c.ConsoleListenAddress(); got != "127.0.0.1:38180" {
		t.Fatalf("listen address = %q", got)
	}
	if got := c.ConsoleAddress(); got != "127.0.0.1:38180" {
		t.Fatalf("client address = %q", got)
	}
	if got := c.ConsoleURL(); got != "http://127.0.0.1:38180/" {
		t.Fatalf("console url = %q", got)
	}
	if urls := c.ConsoleLANURLs(); len(urls) != 0 {
		t.Fatalf("loopback mode must not advertise LAN urls: %v", urls)
	}
}

// An upgraded guacwin.json only has consoleAddr. The mode is derived from it so
// the previous reach is kept instead of silently narrowing or widening it.
func TestConsoleBindModeDerivedFromLegacyConsoleAddr(t *testing.T) {
	cases := []struct {
		addr string
		want string
	}{
		{"127.0.0.1", ConsoleBindLoopback},
		{"localhost", ConsoleBindLoopback},
		{"", ConsoleBindLoopback},
		{"0.0.0.0", ConsoleBindAll},
		{"::", ConsoleBindAll},
	}
	for _, tc := range cases {
		c := Default(`C:\GuacWin`)
		c.ConsoleBindMode = ""
		c.ConsoleAddr = tc.addr
		if got := c.ConsoleBindModeValue(); got != tc.want {
			t.Errorf("consoleAddr %q -> mode %q, want %q", tc.addr, got, tc.want)
		}
		c.normalise()
		if c.ConsoleAddr != consoleAddrForBindMode(tc.want) {
			t.Errorf("consoleAddr %q was not normalised: %q", tc.addr, c.ConsoleAddr)
		}
	}
}

func TestSetConsoleBindModeKeepsAddressInStep(t *testing.T) {
	c := Default(t.TempDir())
	if err := c.SetConsoleBindMode(ConsoleBindAll); err != nil {
		t.Fatal(err)
	}
	if c.ConsoleAddr != "0.0.0.0" {
		t.Fatalf("consoleAddr = %q", c.ConsoleAddr)
	}
	if got := c.ConsoleListenAddress(); got != "0.0.0.0:38180" {
		t.Fatalf("listen address = %q", got)
	}
	// 0.0.0.0 is a listen address, never a destination: every client (tray,
	// second console, service probe, browser URL) keeps using loopback.
	if got := c.ConsoleAddress(); got != "127.0.0.1:38180" {
		t.Fatalf("client address must stay loopback, got %q", got)
	}
	if got := c.ConsoleURL(); got != "http://127.0.0.1:38180/" {
		t.Fatalf("console url must stay loopback, got %q", got)
	}

	if err := c.SetConsoleBindMode(ConsoleBindLoopbackProxy); err != nil {
		t.Fatal(err)
	}
	if c.ConsoleAddr != "127.0.0.1" || !c.ConsoleAllowsProxy() {
		t.Fatalf("proxy mode: addr = %q, allowsProxy = %v", c.ConsoleAddr, c.ConsoleAllowsProxy())
	}
	if got := c.ConsoleListenAddress(); got != "127.0.0.1:38180" {
		t.Fatalf("proxy mode listens on %q", got)
	}

	before := *c
	if err := c.SetConsoleBindMode("everywhere"); err == nil {
		t.Fatal("an unknown mode must be rejected")
	}
	if c.ConsoleBindMode != before.ConsoleBindMode {
		t.Fatal("a refused mode must not change the configuration")
	}
}

func TestConsoleBindModeSurvivesSaveAndLoad(t *testing.T) {
	root := t.TempDir()
	c := Default(root)
	if err := c.SetConsoleBindMode(ConsoleBindAll); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.ConsoleBindModeValue(); got != ConsoleBindAll {
		t.Fatalf("loaded mode = %q", got)
	}
	if loaded.ConsoleAddr != "0.0.0.0" {
		t.Fatalf("loaded consoleAddr = %q", loaded.ConsoleAddr)
	}
	if got := loaded.ConsoleURL(); got != "http://127.0.0.1:38180/" {
		t.Fatalf("loaded url = %q", got)
	}
}

func TestConsoleBindModeLegacyFileKeepsAll(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := `{
  "consoleAddr": "0.0.0.0",
  "consolePort": 38180
}
`
	if err := os.WriteFile(FilePath(root), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.ConsoleBindModeValue(); got != ConsoleBindAll {
		t.Fatalf("legacy 0.0.0.0 must stay reachable, got %q", got)
	}
	if got := loaded.ConsoleListenAddress(); got != "0.0.0.0:38180" {
		t.Fatalf("listen address = %q", got)
	}
	if got := loaded.ConsoleAddress(); got != "127.0.0.1:38180" {
		t.Fatalf("client address = %q", got)
	}
}

func writeSettingsFile(t *testing.T, root, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(FilePath(root)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(FilePath(root), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultMemoryProfile(t *testing.T) {
	c := Default("/tmp/x")
	if c.VM.MemoryMB != DefaultVMMemoryMB || c.Tomcat.HeapMB != DefaultHeapMB {
		t.Fatalf("defaults = %d / %d, want %d / %d", c.VM.MemoryMB, c.Tomcat.HeapMB, DefaultVMMemoryMB, DefaultHeapMB)
	}
	if c.MemoryProfile != MemoryProfileCurrent {
		t.Fatalf("memory profile = %d", c.MemoryProfile)
	}
}

func TestLoadMigratesLegacyMemoryDefaultsOnce(t *testing.T) {
	root := t.TempDir()
	writeSettingsFile(t, root, `{
  "vm": {"memoryMB": 512},
  "tomcat": {"heapMB": 768}
}`)
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.VM.MemoryMB != DefaultVMMemoryMB || loaded.Tomcat.HeapMB != DefaultHeapMB {
		t.Fatalf("legacy defaults not migrated: vm=%d heap=%d", loaded.VM.MemoryMB, loaded.Tomcat.HeapMB)
	}
	if loaded.MemoryProfile != MemoryProfileCurrent {
		t.Fatalf("memory profile = %d", loaded.MemoryProfile)
	}
	// After the file is written back, choosing 512 / 768 again is respected.
	loaded.VM.MemoryMB = LegacyVMMemoryMB
	loaded.Tomcat.HeapMB = LegacyHeapMB
	if err := loaded.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if again.VM.MemoryMB != LegacyVMMemoryMB || again.Tomcat.HeapMB != LegacyHeapMB {
		t.Fatalf("an explicit choice was migrated again: vm=%d heap=%d", again.VM.MemoryMB, again.Tomcat.HeapMB)
	}
}

func TestLoadKeepsRaisedMemoryValues(t *testing.T) {
	root := t.TempDir()
	writeSettingsFile(t, root, `{
  "vm": {"memoryMB": 1024},
  "tomcat": {"heapMB": 2048}
}`)
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.VM.MemoryMB != 1024 || loaded.Tomcat.HeapMB != 2048 {
		t.Fatalf("raised values changed: vm=%d heap=%d", loaded.VM.MemoryMB, loaded.Tomcat.HeapMB)
	}
	if loaded.MemoryProfile != MemoryProfileCurrent {
		t.Fatalf("memory profile = %d", loaded.MemoryProfile)
	}
}

func TestLoadMigratesOnlyUntouchedLegacyDefault(t *testing.T) {
	root := t.TempDir()
	writeSettingsFile(t, root, `{
  "vm": {"memoryMB": 512},
  "tomcat": {"heapMB": 1024}
}`)
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.VM.MemoryMB != DefaultVMMemoryMB || loaded.Tomcat.HeapMB != 1024 {
		t.Fatalf("mixed values = vm:%d heap:%d", loaded.VM.MemoryMB, loaded.Tomcat.HeapMB)
	}
}

func TestLoadTolerantMigratesLegacyMemoryDefaults(t *testing.T) {
	root := t.TempDir()
	writeSettingsFile(t, root, `{
  "vm": {"memoryMB": 512},
  "tomcat": {"heapMB": 768}
}`)
	loaded, problems, err := LoadTolerantForExe(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	if loaded.VM.MemoryMB != DefaultVMMemoryMB || loaded.Tomcat.HeapMB != DefaultHeapMB {
		t.Fatalf("tolerant load did not migrate: vm=%d heap=%d", loaded.VM.MemoryMB, loaded.Tomcat.HeapMB)
	}
}
