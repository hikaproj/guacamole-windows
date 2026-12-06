//go:build windows

package platform

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

const (
	// SEE_MASK_NOCLOSEPROCESS keeps the child's handle open so we can wait for
	// it and read its exit code.
	seeMaskNoCloseProcess = 0x00000040
	// SEE_MASK_FLAG_NO_UI suppresses the shell's own error boxes: GuacWin
	// reports the result in the management console instead.
	seeMaskFlagNoUI = 0x00000400
	// errorCancelled is what ShellExecuteEx reports when the user answers the
	// UAC prompt with "No" (ERROR_CANCELLED, 1223).
	errorCancelled = 1223
	waitTimeout    = 0x00000102
	infiniteWait   = 0xFFFFFFFF
	swShowNormal   = 1
)

// shellExecuteInfo mirrors SHELLEXECUTEINFOW from shellapi.h. The field order
// and the padding matter: Windows writes into this memory.
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     uintptr
}

var (
	procShellExecuteEx   = shell32.NewProc("ShellExecuteExW")
	procWaitForSingleObj = kernel32.NewProc("WaitForSingleObject")
	procGetExitCode      = kernel32.NewProc("GetExitCodeProcess")
)

// OpenElevated starts exe through the "runas" verb and returns as soon as
// Windows has launched it. It is used for programs the user should see and use:
// the auto-start and service settings app, which asks for administrator rights
// in its own manifest, so answering the UAC prompt is all that is needed.
//
// When the user dismisses the UAC prompt ErrUACCancelled is returned and nothing
// is started.
func OpenElevated(exe string, args ...string) error {
	verb, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	var params *uint16
	if len(args) > 0 {
		params, err = syscall.UTF16PtrFromString(QuoteWindowsArgs(args))
		if err != nil {
			return err
		}
	}
	info := shellExecuteInfo{
		fMask:        seeMaskFlagNoUI,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		nShow:        swShowNormal,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	ret, _, callErr := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if ret == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == errorCancelled {
			return ErrUACCancelled
		}
		return fmt.Errorf("管理者権限で起動できません: %v", callErr)
	}
	return nil
}

// StartDetached starts exe as the current user and returns at once. The child
// keeps running after GuacWin exits, which is what opening the management
// console from the tray or the settings app needs.
func StartDetached(exe string, args ...string) error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	var params *uint16
	if len(args) > 0 {
		params, err = syscall.UTF16PtrFromString(QuoteWindowsArgs(args))
		if err != nil {
			return err
		}
	}
	info := shellExecuteInfo{
		fMask:        seeMaskFlagNoUI,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		nShow:        swShowNormal,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	ret, _, callErr := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if ret == 0 {
		return fmt.Errorf("起動できません: %v", callErr)
	}
	return nil
}

// RunElevated starts exe with the arguments through the "runas" verb, which is
// what shows the UAC prompt, and waits until the helper exits. The helper's
// window stays hidden: the result comes back through its exit code and the
// result file the console passes in --result.
//
// When the user dismisses the UAC prompt nothing is started and ErrUACCancelled
// is returned, so the caller can offer the button again instead of reporting a
// broken installation.
func RunElevated(exe string, args []string, timeout time.Duration) (int, error) {
	verb, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return -1, err
	}
	file, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return -1, err
	}
	var params *uint16
	if len(args) > 0 {
		params, err = syscall.UTF16PtrFromString(QuoteWindowsArgs(args))
		if err != nil {
			return -1, err
		}
	}
	info := shellExecuteInfo{
		fMask:        seeMaskNoCloseProcess | seeMaskFlagNoUI,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		nShow:        swHide,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))

	ret, _, callErr := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if ret == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == errorCancelled {
			return -1, ErrUACCancelled
		}
		return -1, fmt.Errorf("管理者権限で起動できません: %v", callErr)
	}
	if info.hProcess == 0 {
		// The helper was started but the shell did not hand over a handle; the
		// caller falls back to the result file.
		return 0, nil
	}
	defer func() { procCloseHandle.Call(info.hProcess) }()

	millis := uint32(timeout / time.Millisecond)
	if timeout <= 0 {
		millis = infiniteWait
	}
	wait, _, _ := procWaitForSingleObj.Call(info.hProcess, uintptr(millis))
	if wait == waitTimeout {
		return -1, fmt.Errorf("管理者権限の処理が %s 以内に終わりませんでした (画面の UAC の確認を確認してください)", timeout)
	}
	var code uint32
	procGetExitCode.Call(info.hProcess, uintptr(unsafe.Pointer(&code)))
	return int(code), nil
}
