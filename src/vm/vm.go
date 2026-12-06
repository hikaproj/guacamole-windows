// Package vm prepares and launches the portable Alpine appliance that runs the
// official guacd daemon.
//
// The appliance is a single initramfs image:
//
//	Alpine netboot kernel (vmlinuz-virt)
//	+ official Alpine initramfs-virt (already contains the virtio and squashfs
//	  modules, busybox and the Alpine signing keys)
//	+ a small overlay: /init (guacd-init.sh), /sbin/apk.static and the apk
//	  repository list
//
// QEMU boots it with a user-mode network that forwards the host's guacd port
// (34822 by default) to the guest's guacd on 4822. Nothing is written to the
// Windows registry, no driver is installed, no Hyper-V feature has to be enabled
// (WHPX is used only if it is already available, otherwise QEMU falls back to
// TCG).
package vm

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"guacwin/src/config"
	"guacwin/vm"
)

// Alpine release the appliance is built from. The guacamole-server package in
// community/v3.25 is 1.6.0, matching the guacamole.war GuacWin downloads.
const (
	AlpineBranch  = "v3.25"
	AlpineVersion = "3.25.0"
	// AlpineMirror can be overridden with GUACWIN_ALPINE_MIRROR.
	AlpineMirror = "https://dl-cdn.alpinelinux.org/alpine"
	GuacdVersion = "1.6.0"
)

// fileMarker records what the current initrd was built from, so `guacwin vm
// prepare` can tell whether it has to rebuild.
const fileMarker = ".appliance"

// URLs returns the mirror base, honouring GUACWIN_ALPINE_MIRROR.
func mirror() string {
	if v := strings.TrimSpace(os.Getenv("GUACWIN_ALPINE_MIRROR")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return AlpineMirror
}

func netbootURL(file string) string {
	return fmt.Sprintf("%s/%s/releases/x86_64/netboot/%s", mirror(), AlpineBranch, file)
}

// Preparer downloads the appliance inputs and assembles the initramfs.
type Preparer struct {
	Cfg   *config.Config
	Log   func(format string, args ...any)
	Force bool
	// Client is optional; a client with a 10 minute timeout is used by default.
	Client *http.Client
}

func (p Preparer) logf(format string, args ...any) {
	if p.Log != nil {
		p.Log(format, args...)
	}
}

func (p Preparer) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return &http.Client{Timeout: 15 * time.Minute}
}

// Ready reports whether the kernel and the assembled initramfs exist.
func Ready(cfg *config.Config) bool {
	for _, path := range []string{cfg.ResourcePath(cfg.VM.KernelPath), cfg.ResourcePath(cfg.VM.InitrdPath)} {
		st, err := os.Stat(path)
		if err != nil || st.Size() < 1<<20 {
			return false
		}
	}
	return true
}

// Status summarises the appliance files for the console.
type Status struct {
	Ready    bool
	Kernel   string
	Initrd   string
	KernelMB float64
	InitrdMB float64
	Built    string
}

// Inspect reports the appliance state without downloading anything.
func Inspect(cfg *config.Config) Status {
	st := Status{Kernel: cfg.ResourcePath(cfg.VM.KernelPath), Initrd: cfg.ResourcePath(cfg.VM.InitrdPath)}
	if fi, err := os.Stat(st.Kernel); err == nil {
		st.KernelMB = float64(fi.Size()) / (1 << 20)
	}
	if fi, err := os.Stat(st.Initrd); err == nil {
		st.InitrdMB = float64(fi.Size()) / (1 << 20)
	}
	if data, err := os.ReadFile(filepath.Join(cfg.VMDir(), fileMarker)); err == nil {
		st.Built = strings.TrimSpace(string(data))
	}
	st.Ready = Ready(cfg)
	return st
}

// Prepare downloads what is missing and assembles guacd-initramfs.cpio.gz.
func (p Preparer) Prepare(ctx context.Context) error {
	cfg := p.Cfg
	dir := cfg.VMDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	kernelDst := cfg.ResourcePath(cfg.VM.KernelPath)
	initrdDst := cfg.ResourcePath(cfg.VM.InitrdPath)

	baseDst := filepath.Join(dir, "initramfs-virt.base")

	// 1. Alpine kernel
	if p.Force || !fileExists(kernelDst, 1<<20) {
		p.logf("Alpine カーネルを取得しています (vmlinuz-virt, %s)", AlpineBranch)
		if err := p.download(ctx, netbootURL("vmlinuz-virt"), kernelDst); err != nil {
			return fmt.Errorf("カーネルの取得に失敗しました: %w", err)
		}
		p.logf("カーネル: %s", kernelDst)
	} else {
		p.logf("カーネルは取得済みです: %s", kernelDst)
	}

	// 2. Alpine initramfs (the base of our appliance)
	if p.Force || !fileExists(baseDst, 1<<20) {
		p.logf("Alpine 初期 RAM ディスクを取得しています (initramfs-virt)")
		if err := p.download(ctx, netbootURL("initramfs-virt"), baseDst); err != nil {
			return fmt.Errorf("initramfs-virt の取得に失敗しました: %w", err)
		}
	} else {
		p.logf("初期 RAM ディスクは取得済みです")
	}

	// 3. Assemble. Alpine's own initramfs already contains apk-tools (with its
	//    libraries and the Alpine signing keys), so nothing else has to be
	//    downloaded: the guest installs guacamole-server from the official
	//    repository at boot unless the image was pre-baked offline.
	base, err := os.ReadFile(baseDst)
	if err != nil {
		return err
	}

	entries := []cpioEntry{
		{Name: "init", Mode: 0o100755, Data: []byte(vmassets.InitScript)},
		{Name: "etc/apk/repositories", Mode: 0o100644, Data: []byte(fmt.Sprintf(
			"%s/%s/main\n%s/%s/community\n", mirror(), AlpineBranch, mirror(), AlpineBranch))},
		{Name: "etc/guacwin-release", Mode: 0o100644, Data: []byte(fmt.Sprintf(
			"guacwin appliance\nAlpine %s\nGuacamole %s\n", AlpineVersion, GuacdVersion))},
	}

	p.logf("initramfs を組み立てています (展開後 約 %d MB)", len(base)/(1<<20))
	merged, err := MergeInitrd(base, entries)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(initrdDst, merged, 0o644); err != nil {
		return err
	}
	p.logf("initramfs: %s (%.1f MB)", initrdDst, float64(len(merged))/(1<<20))

	marker := fmt.Sprintf("built=%s alpine=%s guacamole=%s initrd_bytes=%d\n",
		time.Now().Format(time.RFC3339), AlpineVersion, GuacdVersion, len(merged))
	if err := writeFileAtomic(filepath.Join(dir, fileMarker), []byte(marker), 0o644); err != nil {
		return err
	}
	return nil
}

// download fetches url into dst atomically with a few retries.
func (p Preparer) download(ctx context.Context, url, dst string) error {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		if attempt > 1 {
			p.logf("再試行 %d/3: %s", attempt, url)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(3 * time.Second):
			}
		}
		err := p.downloadOnce(ctx, url, dst)
		if err == nil {
			return nil
		}
		lastErr = err
	}
	return lastErr
}

func (p Preparer) downloadOnce(ctx context.Context, url, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "GuacWin/"+GuacdVersion)
	resp, err := p.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if n < 1<<20 {
		_ = os.Remove(tmp)
		return fmt.Errorf("%s: 応答が小さすぎます (%d バイト)", url, n)
	}
	p.logf("  %.1f MB 受信", float64(n)/(1<<20))
	return os.Rename(tmp, dst)
}

func (p Preparer) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GuacWin/"+GuacdVersion)
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

func fileExists(path string, minSize int64) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() >= minSize
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AccelArgs translates the configured accelerator into QEMU arguments.
func AccelArgs(accel string) []string {
	switch accel {
	case "whpx":
		return []string{"-accel", "whpx,kernel-irqchip=on"}
	case "tcg":
		return []string{"-accel", "tcg,thread=multi"}
	default:
		return nil
	}
}

// AccelPlan is the order in which accelerators are tried.
//
// Windows exposes the Windows Hypervisor Platform API on machines where it
// cannot actually be used (a virtual machine without nested virtualization, a
// Windows IoT or Embedded image with the feature removed, some older builds).
// DetectAccel only asks QEMU what it knows, so a failed start is what proves the
// accelerator unusable. The plan therefore always ends with TCG, which runs
// anywhere; GuacWin logs the retry instead of stopping at "QEMU exited".
//
//	configured "auto"  use the detected accelerator, then TCG
//	configured "whpx"  try WHPX, then TCG
//	configured "tcg"   TCG only
func AccelPlan(configured, detected string) []string {
	chosen := configured
	if chosen == "" || chosen == "auto" {
		chosen = detected
	}
	if chosen == "" || chosen == "tcg" {
		return []string{"tcg"}
	}
	return []string{chosen, "tcg"}
}

// VerifyQemu starts qemu-system-x86_64.exe with --version and reports the
// first output line. It turns "the appliance never answers" into a clear
// message when a DLL or a firmware file is missing.
func VerifyQemu(qemuExe string) (string, error) {
	out, err := runQemu(qemuExe, "--version")
	text := strings.TrimSpace(string(out))
	first := text
	if i := strings.IndexAny(first, "\r\n"); i >= 0 {
		first = first[:i]
	}
	if err != nil {
		detail := first
		if detail == "" {
			detail = err.Error()
		}
		return detail, fmt.Errorf("QEMU を起動できません: %s", detail)
	}
	if !strings.Contains(strings.ToLower(text), "qemu") {
		return first, fmt.Errorf("QEMU の応答が想定と異なります: %s", first)
	}
	return first, nil
}

// DetectAccel asks QEMU which accelerators it can use on this machine.
func DetectAccel(qemuExe string) string {
	out, err := runQemu(qemuExe, "-accel", "help")
	if err != nil {
		return "tcg"
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "whpx") {
			return "whpx"
		}
	}
	return "tcg"
}

// BiosDir returns the folder that holds the QEMU firmware (bios-256k.bin and
// friends). The official QEMU for Windows package keeps them either next to
// qemu-system-x86_64.exe or in its share\ subfolder; older GuacWin versions
// looked nowhere, so QEMU refused to start with "Could not find firmware".
func BiosDir(cfg *config.Config) string {
	qemu := cfg.ResourcePath(cfg.VM.QemuExe)
	dir := filepath.Dir(qemu)
	for _, candidate := range []string{
		dir,
		filepath.Join(dir, "share"),
		cfg.VMDir(),
	} {
		if fileExists(filepath.Join(candidate, "bios-256k.bin"), 1024) {
			return candidate
		}
	}
	return ""
}

// Args builds the QEMU command line for the appliance.
func Args(cfg *config.Config, accel string) []string {
	args := []string{
		"-name", "GuacWin-guacd",
		"-machine", "q35",
		"-m", fmt.Sprintf("%d", cfg.VM.MemoryMB),
		"-smp", fmt.Sprintf("%d", cfg.VM.CPUs),
		// No graphics card at all: the appliance is a serial console only.
		// "-vga none" also removes the need for vgabios-stdvga.bin.
		"-vga", "none",
		"-display", "none",
		"-monitor", "none",
		"-no-reboot",
		"-rtc", "base=utc",
		"-kernel", cfg.ResourcePath(cfg.VM.KernelPath),
		"-initrd", cfg.ResourcePath(cfg.VM.InitrdPath),
		"-append", "console=ttyS0,115200 quiet loglevel=4",
		// QEMU user-mode networking. restrict is explicitly off: guacd must be
		// able to reach every address the host can reach (LAN 192.168/16,
		// 10/8, 172.16/12, 169.254/16), and 10.0.2.2 must keep pointing at the
		// host's loopback so a connection to "this PC" works.
		"-netdev", fmt.Sprintf("user,id=net0,restrict=off,hostfwd=tcp:127.0.0.1:%d-:%d", cfg.VM.GuacdPort, config.GuacdGuestPort),
		"-device", "virtio-net-pci,netdev=net0,romfile=",
		"-serial", "stdio",
	}
	if dir := BiosDir(cfg); dir != "" {
		args = append(args, "-L", dir)
	}
	args = append(AccelArgs(accel), args...)
	if len(cfg.VM.ExtraArgs) > 0 {
		args = append(args, cfg.VM.ExtraArgs...)
	}
	return args
}

// Summary is a one line description used in the console and in the CLI.
func Summary(cfg *config.Config) string {
	return fmt.Sprintf("QEMU アプライアンス (Alpine %s / guacd %s) 127.0.0.1:%d",
		AlpineVersion, GuacdVersion, cfg.VM.GuacdPort)
}
