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
	// tokenQuery is TOKEN_QUERY, needed to read the token of this process.
	tokenQuery = 0x0008
	// tokenElevationClass is TOKEN_INFORMATION_CLASS.TokenElevation: whether
	// the token is an elevated (UAC approved) one.
	tokenElevationClass = 20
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
	procGetTokenInfo = advapi32.NewProc("GetTokenInformation")
	procCurrentProc  = kernel32.NewProc("GetCurrentProcess")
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

// IsAdmin reports whether the current process is running with administrator
// rights.
//
// It used to answer with CheckTokenMembership alone, and the AllocateAndInitializeSid
// call that builds the Administrators SID was missing one of its eleven
// arguments. On amd64 the outgoing SID pointer then landed in the wrong stack
// slot: the SID was written somewhere else, the local variable stayed nil, and
// the function answered "not an administrator" for a process that was in fact
// elevated. It only happened sometimes, because it depended on what happened to
// be on the stack - the sporadic "administrator rights are missing" report while
// the settings app had clearly been started as administrator.
//
// Now both facts are read with the correct call signatures, an elevated token is
// accepted on its own, and a check that could not run is reported as such rather
// than as "no rights" (see ElevationEvidence.Explain).
func IsAdmin() bool {
	return currentElevation().IsAdministrator()
}

// AdminEvidence returns what Windows reported about this process's rights, so a
// caller can log the reason instead of only the conclusion.
func AdminEvidence() ElevationEvidence { return currentElevation() }

// currentElevation collects the evidence IsAdmin judges.
func currentElevation() ElevationEvidence {
	var ev ElevationEvidence

	hProcess, _, _ := procCurrentProc.Call()
	var token syscall.Token
	if err := syscall.OpenProcessToken(syscall.Handle(hProcess), tokenQuery, &token); err != nil {
		ev.TokenError = err
	} else {
		var info struct{ TokenIsElevated uint32 }
		var size uint32
		ret, _, callErr := procGetTokenInfo.Call(
			uintptr(token),
			uintptr(tokenElevationClass),
			uintptr(unsafe.Pointer(&info)),
			unsafe.Sizeof(info),
			uintptr(unsafe.Pointer(&size)),
		)
		if ret == 0 {
			ev.TokenError = callErr
		} else {
			ev.ElevatedKnown = true
			ev.Elevated = info.TokenIsElevated != 0
		}
		syscall.CloseHandle(syscall.Handle(token))
	}

	sid, err := administratorsSID()
	if err != nil {
		ev.MembershipError = err
		return ev
	}
	defer func() { procFreeSid.Call(sid) }()
	var member int32
	ok, _, callErr := procTokenMember.Call(0, sid, uintptr(unsafe.Pointer(&member)))
	if ok == 0 {
		ev.MembershipError = callErr
		return ev
	}
	ev.MembershipKnown = true
	ev.InAdministrators = member != 0
	return ev
}

// administratorsSID builds SID S-1-5-32-544 (BUILTIN\Administrators).
// AllocateAndInitializeSid takes eleven arguments: the authority, the
// sub-authority count, eight sub-authority slots and the output pointer. All
// eleven must be passed even though only two slots are used; a missing argument
// shifts the output pointer into a sub-authority slot.
func administratorsSID() (uintptr, error) {
	nts := securityIdentifierAuthority{Value: [6]byte{0, 0, 0, 0, 0, 5}} // SECURITY_NT_AUTHORITY
	const (
		secBuiltinDomainRID = 32
		domainsAliasRID     = 544 // BUILTIN\Administrators
	)
	var sid uintptr
	ret, _, callErr := procAllocSid.Call(
		uintptr(unsafe.Pointer(&nts)),
		2,
		uintptr(secBuiltinDomainRID),
		uintptr(domainsAliasRID),
		0, 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&sid)),
	)
	if ret == 0 || sid == 0 {
		return 0, fmt.Errorf("Administrators の SID を作成できません: %v", callErr)
	}
	return sid, nil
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
