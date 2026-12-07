package vm

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guacwin/src/config"
)

// writeAppliance lays out a fake appliance the size checks accept and records
// the given marker text next to the initramfs.
func writeAppliance(t *testing.T, cfg *config.Config, marker string) {
	t.Helper()
	dir := cfg.VMDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	blob := make([]byte, 1<<20+1)
	if err := os.WriteFile(filepath.Join(dir, "vmlinuz-virt"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "guacd-initramfs.cpio.gz"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, fileMarker), []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInspectMarksAnOlderApplianceStale(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	writeAppliance(t, cfg, "version=1.0.2 built=2026-01-01T00:00:00Z alpine=3.25.0 guacamole=1.6.0\n")

	st := Inspect(cfg)
	if !st.Ready {
		t.Fatal("appliance should count as ready")
	}
	if st.Version != "1.0.2" {
		t.Fatalf("version = %q", st.Version)
	}
	if !st.Stale {
		t.Fatalf("an appliance from another version must be stale (want %s)", st.WantVersion)
	}
	if st.WantVersion != ApplianceVersion() {
		t.Fatalf("WantVersion = %q", st.WantVersion)
	}
}

func TestInspectAcceptsTheCurrentAppliance(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	writeAppliance(t, cfg, "version="+ApplianceVersion()+" built=2026-12-07T00:00:00Z\n")

	st := Inspect(cfg)
	if st.Stale {
		t.Fatalf("current appliance reported stale: %+v", st)
	}
}

func TestInspectTreatsAMissingMarkerAsStale(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	writeAppliance(t, cfg, "")
	// An appliance prepared before versions were recorded has no version line.
	if err := os.WriteFile(filepath.Join(cfg.VMDir(), fileMarker), []byte("built=2026-01-01\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !Inspect(cfg).Stale {
		t.Fatal("an unversioned appliance must be rebuilt")
	}
}

func TestParseMarkerAcceptsOldAndNewFormat(t *testing.T) {
	old := parseMarker("built=2026-01-01T00:00:00Z alpine=3.25.0 guacamole=1.6.0 initrd_bytes=1234\n")
	if old["alpine"] != "3.25.0" || old["initrd_bytes"] != "1234" {
		t.Fatalf("old marker parsed as %v", old)
	}
	lines := parseMarker("version=1.1.3\nguacd=1.6.0\nmode=offline\n")
	if lines["version"] != "1.1.3" || lines["mode"] != "offline" {
		t.Fatalf("line marker parsed as %v", lines)
	}
}

func TestArgsPublishSSHAndControlChannelOnLoopback(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	args := strings.Join(ArgsWithToken(cfg, "tcg", "abc123"), " ")

	wantSSH := "hostfwd=tcp:127.0.0.1:34823-:22"
	if !strings.Contains(args, wantSSH) {
		t.Fatalf("args must forward the temporary SSH port %q: %s", wantSSH, args)
	}
	wantGuacd := "hostfwd=tcp:127.0.0.1:34822-:4822"
	if !strings.Contains(args, wantGuacd) {
		t.Fatalf("args must keep the guacd forward %q: %s", wantGuacd, args)
	}
	if !strings.Contains(args, "tcp:127.0.0.1:34824,server=on") {
		t.Fatalf("args must open the control channel on loopback: %s", args)
	}
	if !strings.Contains(args, "guacwin.ctrl=abc123") {
		t.Fatalf("args must pass the control token: %s", args)
	}
	if strings.Contains(args, "0.0.0.0:34823") || strings.Contains(args, "0.0.0.0:34824") {
		t.Fatalf("the debug ports must never listen on every interface: %s", args)
	}
}

func TestControlAddressAndSSHAddressFollowTheConfig(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	if got := ControlAddress(cfg); got != "127.0.0.1:34824" {
		t.Fatalf("ControlAddress = %q", got)
	}
	if got := SSHAddress(cfg); got != "127.0.0.1:34823" {
		t.Fatalf("SSHAddress = %q", got)
	}
	cfg.VM.SSHPort = 30022
	cfg.VM.ControlPort = 30023
	if got := SSHAddress(cfg); got != "127.0.0.1:30022" {
		t.Fatalf("SSHAddress = %q", got)
	}
	if got := ControlAddress(cfg); got != "127.0.0.1:30023" {
		t.Fatalf("ControlAddress = %q", got)
	}
}

func TestControlTokenIsRandom(t *testing.T) {
	a := NewControlToken()
	b := NewControlToken()
	if len(a) != 32 || a == b {
		t.Fatalf("tokens must be random 32 character strings: %q %q", a, b)
	}
}

// TestArchiveContainsSeparatesOfflineFromNetinstall covers the check that keeps
// an offline appliance offline when it is rebuilt: the prebuilt image contains
// guacd, the stock Alpine initramfs does not.
func TestArchiveContainsSeparatesOfflineFromNetinstall(t *testing.T) {
	// "070701" header + a name, enough for the name search.
	body := []byte("070701" + "0000000000000000" + "\x00\x00\x00\x00" + "usr/sbin/guacd\x00")
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if !archiveContains(buf.Bytes(), "usr/sbin/guacd") {
		t.Fatal("guacd was not found in the archive")
	}
	if archiveContains(buf.Bytes(), "usr/sbin/dropbear") {
		t.Fatal("dropbear must not be reported for an image without it")
	}
}
