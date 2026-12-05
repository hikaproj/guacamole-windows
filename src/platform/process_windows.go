//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	createNoWindow = 0x08000000
	createNewGroup = 0x00000200
	swHide         = 0
)

func sysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow | createNewGroup,
	}
}

// requestStop tries a graceful path first (taskkill without /F sends WM_CLOSE to
// windowed processes and CTRL_C style notifications to console processes).
func requestStop(p *Process) error {
	_, err := Run("taskkill.exe", "/PID", strconv.Itoa(p.pid), "/T")
	return err
}

// terminate kills the whole process tree. taskkill /T is used instead of
// Process.Kill so that no stray qemu-system-x86_64.exe or java.exe survives.
func terminate(p *Process) error {
	if !p.Running() {
		return nil
	}
	out, err := Run("taskkill.exe", "/PID", strconv.Itoa(p.pid), "/T", "/F")
	if err == nil {
		p.Wait(10 * time.Second)
		return nil
	}
	if p.cmd != nil && p.cmd.Process != nil {
		if kerr := p.cmd.Process.Kill(); kerr == nil {
			p.Wait(5 * time.Second)
			return nil
		}
	}
	return fmt.Errorf("プロセス %s (PID %d) を終了できません: %v %s", p.Name, p.pid, err, strings.TrimSpace(string(out)))
}

var (
	shell32          = syscall.NewLazyDLL("shell32.dll")
	advapi32         = syscall.NewLazyDLL("advapi32.dll")
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procShellExecute = shell32.NewProc("ShellExecuteW")
	procFreeConsole  = kernel32.NewProc("FreeConsole")
	procAllocSid     = advapi32.NewProc("AllocateAndInitializeSid")
	procFreeSid      = advapi32.NewProc("FreeSid")
	procTokenMember  = advapi32.NewProc("CheckTokenMembership")
)

// OpenBrowser opens url with the user's default browser. ShellExecute keeps
// URLs containing & or # intact (unlike "cmd /c start").
func OpenBrowser(url string) error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	ret, _, callErr := procShellExecute.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		0, 0, uintptr(swHide),
	)
	if ret <= 32 {
		return fmt.Errorf("ブラウザを起動できません (%d): %v", ret, callErr)
	}
	return nil
}

type securityIdentifierAuthority struct {
	Value [6]byte
}

// IsAdmin reports whether the current process holds the Administrators group in
// its token (the standard CheckTokenMembership test).
func IsAdmin() bool {
	nts := securityIdentifierAuthority{Value: [6]byte{0, 0, 0, 0, 0, 5}} // SECURITY_NT_AUTHORITY
	const (
		secBuiltinDomainRID = 32
		domainsAliasRID     = 544 // BUILTIN\Administrators
	)
	var sid uintptr
	ret, _, _ := procAllocSid.Call(
		uintptr(unsafe.Pointer(&nts)),
		2,
		uintptr(secBuiltinDomainRID),
		uintptr(domainsAliasRID),
		0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&sid)),
	)
	if ret == 0 || sid == 0 {
		return false
	}
	defer func() { procFreeSid.Call(sid) }()
	var member int32
	ok, _, _ := procTokenMember.Call(0, sid, uintptr(unsafe.Pointer(&member)))
	return ok != 0 && member != 0
}

// DetachConsole releases the console GuacWin may share with the shell that
// launched it, so the tray or console build keeps running in the background.
func DetachConsole() {
	procFreeConsole.Call()
}

// ShellCommand quotes a command line for a shortcut target.
func ShellCommand(exe string, args ...string) string {
	parts := append([]string{exe}, args...)
	for i, p := range parts {
		if strings.ContainsAny(p, " \t") {
			parts[i] = `"` + p + `"`
		}
	}
	return strings.Join(parts, " ")
}

// WriteShortcut is implemented without COM: it writes a .url file, which Windows
// treats as a browser shortcut, or an .lnk via the WScript.Shell helper found by
// the installer. For GuacWin's own shortcuts the installer uses NSIS and the
// portable build uses PowerShell, so nothing is needed here beyond a helper that
// writes a portable ".url" file.
func WriteURLShortcut(path, url, iconFile string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body := "[InternetShortcut]\r\nURL=" + url + "\r\n"
	if iconFile != "" {
		body += "IconFile=" + iconFile + "\r\nIconIndex=0\r\n"
	}
	return os.WriteFile(path, []byte(body), 0o644)
}
