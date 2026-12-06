package vm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guacwin/src/config"
)

func TestArgsDisableVGAAndPointAtFirmware(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	qemuDir := filepath.Join(root, "runtime", "qemu")
	if err := os.MkdirAll(qemuDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(qemuDir, "bios-256k.bin"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(Args(cfg, "tcg"), " ")
	if !strings.Contains(args, "-vga none") {
		t.Fatalf("args must disable the VGA adapter: %s", args)
	}
	if !strings.Contains(args, "-L "+qemuDir) {
		t.Fatalf("args must pass the firmware folder with -L: %s", args)
	}
	if !strings.Contains(args, "-display none") {
		t.Fatalf("args must keep -display none: %s", args)
	}
}

func TestAccelPlanAlwaysEndsWithTCG(t *testing.T) {
	cases := []struct {
		configured, detected string
		want                 []string
	}{
		{"auto", "whpx", []string{"whpx", "tcg"}},
		{"auto", "tcg", []string{"tcg"}},
		{"auto", "", []string{"tcg"}},
		{"whpx", "", []string{"whpx", "tcg"}},
		{"tcg", "whpx", []string{"tcg"}},
		{"", "whpx", []string{"whpx", "tcg"}},
	}
	for _, c := range cases {
		got := AccelPlan(c.configured, c.detected)
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Fatalf("AccelPlan(%q, %q) = %v, want %v", c.configured, c.detected, got, c.want)
		}
	}
}

func TestBiosDirFallsBackToShare(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	qemuDir := filepath.Join(root, "runtime", "qemu")
	share := filepath.Join(qemuDir, "share")
	if err := os.MkdirAll(share, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(share, "bios-256k.bin"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := BiosDir(cfg); got != share {
		t.Fatalf("BiosDir = %q, want %q", got, share)
	}
}
