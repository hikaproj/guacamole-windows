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
	if got := c.GuacamoleURL(); got != "http://127.0.0.1:8080/guacamole/" {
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
