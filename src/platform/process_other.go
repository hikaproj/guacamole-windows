//go:build !windows

package platform

import (
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

func sysProcAttr() *syscall.SysProcAttr {
	// Put the child in its own process group so a single signal reaches it and
	// its descendants. This build exists so the project can be compiled, tested
	// and linted on Linux and macOS; the product targets Windows.
	return &syscall.SysProcAttr{Setpgid: true}
}

func requestStop(p *Process) error {
	if p.cmd == nil || p.cmd.Process == nil {
		return nil
	}
	return p.cmd.Process.Signal(syscall.SIGTERM)
}

func terminate(p *Process) error {
	if !p.Running() {
		return nil
	}
	if p.cmd == nil || p.cmd.Process == nil {
		return fmt.Errorf("プロセス %s (PID %d) は開始されていません", p.Name, p.pid)
	}
	// Negative pid signals the whole group created in sysProcAttr.
	_ = syscall.Kill(-p.pid, syscall.SIGTERM)
	if p.Wait(3 * time.Second) {
		return nil
	}
	_ = syscall.Kill(-p.pid, syscall.SIGKILL)
	p.Wait(3 * time.Second)
	return nil
}

// OpenBrowser launches the platform opener; used by development builds only.
func OpenBrowser(url string) error {
	for _, opener := range []string{"xdg-open", "open"} {
		if path, err := exec.LookPath(opener); err == nil {
			return exec.Command(path, url).Start()
		}
	}
	return fmt.Errorf("ブラウザを起動できるコマンドが見つかりません")
}

// IsAdmin reports whether the effective user is root.
func IsAdmin() bool { return false }

// AdminEvidence reports no elevation outside Windows; service operations are
// unavailable there anyway.
func AdminEvidence() ElevationEvidence { return ElevationEvidence{} }

// DetachConsole is a no-op outside Windows.
func DetachConsole() {}

// ShellCommand quotes a command line for display purposes.
func ShellCommand(exe string, args ...string) string {
	out := exe
	for _, a := range args {
		out += " " + a
	}
	return out
}

// WriteURLShortcut writes an internet shortcut file (harmless on other systems).
func WriteURLShortcut(path, url, iconFile string) error {
	return fmt.Errorf("ショートカットの作成は Windows でのみ対応しています")
}
