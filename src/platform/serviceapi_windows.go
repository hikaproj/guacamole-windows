//go:build windows

package platform

import (
	"fmt"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// The Windows service installation talks to the Service Control Manager through
// its own API instead of driving sc.exe.
//
// Going through sc.exe broke in ways that were hard to see from the installer:
// the command line of the service had to be quoted twice (once for sc.exe and
// once for the SCM), a 32-bit installer reached the WOW64 copy of sc.exe, and
// every error came back as a translated sentence rather than a number. The API
// takes the path as one string with no re-parsing, reports a real Win32 error,
// and behaves the same from a 32-bit and a 64-bit process.
const (
	scManagerConnect       = 0x0001
	scManagerCreateService = 0x0002
	scManagerAllAccess     = 0xF003F

	svcQueryStatus  = 0x0004
	svcStart        = 0x0010
	svcStop         = 0x0020
	svcChangeConfig = 0x0002

	svcAutoStart   = 0x00000002
	svcDemandStart = 0x00000003
	svcDisabled    = 0x00000004
	svcErrorNormal = 0x00000001

	svcConfigDescription      = 1
	svcConfigDelayedAutoStart = 3

	svcStatusStopped = 0x00000001
	svcStatusRunning = 0x00000004

	errorServiceMarkedForDelete = 1072
	errorServiceExists          = 1073
	errorServiceDoesNotExist    = 1060
	errorServiceAlreadyRunning  = 1056
	errorServiceNotActive       = 1062
	errorAccessDenied           = 5
)

var (
	procOpenSCManagerW       = advapi32.NewProc("OpenSCManagerW")
	procCreateServiceW       = advapi32.NewProc("CreateServiceW")
	procOpenServiceW         = advapi32.NewProc("OpenServiceW")
	procDeleteServiceW       = advapi32.NewProc("DeleteService")
	procStartServiceW        = advapi32.NewProc("StartServiceW")
	procControlServiceW      = advapi32.NewProc("ControlService")
	procQueryServiceStatusW  = advapi32.NewProc("QueryServiceStatus")
	procChangeServiceConfigW = advapi32.NewProc("ChangeServiceConfigW")
	procChangeServiceCfg2W   = advapi32.NewProc("ChangeServiceConfig2W")
	procCloseServiceHandleW  = advapi32.NewProc("CloseServiceHandle")
)

type scmStatus struct {
	ServiceType             uint32
	CurrentState            uint32
	ControlsAccepted        uint32
	Win32ExitCode           uint32
	ServiceSpecificExitCode uint32
	CheckPoint              uint32
	WaitHint                uint32
}

func lastErr(err error) error {
	if err == nil || err == syscall.Errno(0) {
		return fmt.Errorf("Windows がエラー番号を返しませんでした")
	}
	return err
}

func openSCManager(access uint32) (syscall.Handle, error) {
	h, _, callErr := procOpenSCManagerW.Call(0, 0, uintptr(access))
	if h == 0 {
		return 0, lastErr(callErr)
	}
	return syscall.Handle(h), nil
}

// scmError turns the last Win32 error into a ServiceError with its kind.
func scmError(what string, err error) error {
	out := fmt.Sprintf("%s: %v", what, err)
	code := errnoOf(err)
	fail := ServiceFailureUnknown
	switch code {
	case errorAccessDenied:
		fail = ServiceFailureElevation
	case errorServiceMarkedForDelete, errorServiceExists:
		fail = ServiceFailureLocked
	case errorServiceDoesNotExist:
		fail = ServiceFailureNotRegistered
	case errorServiceAlreadyRunning:
		fail = ServiceFailureAlreadyRunning
	case errorServiceNotActive:
		fail = ServiceFailureNotRunning
	}
	return &ServiceError{Fail: fail, Out: out, Err: err}
}

func errnoOf(err error) int {
	if e, ok := err.(syscall.Errno); ok {
		return int(e)
	}
	return 0
}

// installServiceAPI registers the service and returns once the SCM accepts it.
func installServiceAPI(binPath string, log *strings.Builder) error {
	scm, err := openSCManager(scManagerConnect | scManagerCreateService)
	if err != nil {
		return scmError("サービス マネージャーを開けません", err)
	}
	defer procCloseServiceHandleW.Call(uintptr(scm))

	name, _ := syscall.UTF16PtrFromString(ServiceName)
	display, _ := syscall.UTF16PtrFromString(ServiceDisplayName)
	bin, _ := syscall.UTF16PtrFromString(binPath)

	// Dispose of a previous registration first, exactly like a reinstall. A
	// service that is still running keeps the name and CreateService answers
	// 1073 until it is gone, so wait for that before creating.
	if exists, _ := serviceExists(); exists {
		_ = stopServiceAPI()
		_ = deleteServiceAPI()
		waitServiceGone(25 * time.Second)
	}

	deadline := time.Now().Add(20 * time.Second)
	for {
		h, _, callErr := procCreateServiceW.Call(
			uintptr(scm),
			uintptr(unsafe.Pointer(name)),
			uintptr(unsafe.Pointer(display)),
			uintptr(svcAllAccess()),
			uintptr(svcWin32OwnProcess),
			uintptr(svcAutoStart),
			uintptr(svcErrorNormal),
			uintptr(unsafe.Pointer(bin)),
			0, 0, 0, 0, 0,
		)
		if h != 0 {
			procCloseServiceHandleW.Call(h)
			fmt.Fprintln(log, "CreateService: 成功しました")
			return nil
		}
		err := lastErr(callErr)
		if errnoOf(err) == errorServiceMarkedForDelete || errnoOf(err) == errorServiceExists {
			// The name is still held. Ask again, then retry until the deadline.
			if time.Now().After(deadline) {
				fmt.Fprintf(log, "CreateService: %v (名前がまだ使用中です)\r\n", err)
				return scmError("サービスを登録できません", err)
			}
			fmt.Fprintf(log, "CreateService: %v (削除待ちのため再試行します)\r\n", err)
			_ = stopServiceAPI()
			_ = deleteServiceAPI()
			time.Sleep(700 * time.Millisecond)
			continue
		}
		fmt.Fprintf(log, "CreateService: %v\r\n", err)
		return scmError("サービスを登録できません", err)
	}
}

// svcAllAccess is SERVICE_ALL_ACCESS as an int; kept in a function so the
// constant group above stays readable.
func svcAllAccess() int { return 0xF01FF }

func openService(access uint32) (syscall.Handle, error) {
	scm, err := openSCManager(scManagerConnect)
	if err != nil {
		return 0, err
	}
	defer procCloseServiceHandleW.Call(uintptr(scm))
	name, _ := syscall.UTF16PtrFromString(ServiceName)
	h, _, callErr := procOpenServiceW.Call(uintptr(scm), uintptr(unsafe.Pointer(name)), uintptr(access))
	if h == 0 {
		return 0, lastErr(callErr)
	}
	return syscall.Handle(h), nil
}

func serviceExists() (bool, error) {
	h, err := openService(svcQueryStatus)
	if err != nil {
		if errnoOf(err) == errorServiceDoesNotExist {
			return false, nil
		}
		return false, err
	}
	procCloseServiceHandleW.Call(uintptr(h))
	return true, nil
}

func deleteServiceAPI() error {
	h, err := openService(0x00010000) // DELETE
	if err != nil {
		if errnoOf(err) == errorServiceDoesNotExist {
			return nil
		}
		return err
	}
	defer procCloseServiceHandleW.Call(uintptr(h))
	ok, _, callErr := procDeleteServiceW.Call(uintptr(h))
	if ok == 0 {
		err := lastErr(callErr)
		if errnoOf(err) == errorServiceMarkedForDelete {
			return nil
		}
		return err
	}
	return nil
}

func startServiceAPI() error {
	h, err := openService(svcStart | svcQueryStatus)
	if err != nil {
		return err
	}
	defer procCloseServiceHandleW.Call(uintptr(h))
	ok, _, callErr := procStartServiceW.Call(uintptr(h), 0, 0)
	if ok == 0 {
		return lastErr(callErr)
	}
	return nil
}

func stopServiceAPI() error {
	h, err := openService(svcStop | svcQueryStatus)
	if err != nil {
		return err
	}
	defer procCloseServiceHandleW.Call(uintptr(h))
	var st scmStatus
	ok, _, callErr := procControlServiceW.Call(uintptr(h), uintptr(svcControlStop), uintptr(unsafe.Pointer(&st)))
	if ok == 0 {
		err := lastErr(callErr)
		if errnoOf(err) == errorServiceNotActive || errnoOf(err) == errorServiceDoesNotExist {
			return nil
		}
		return err
	}
	return nil
}

func queryServiceStateAPI() (uint32, error) {
	h, err := openService(svcQueryStatus)
	if err != nil {
		return 0, err
	}
	defer procCloseServiceHandleW.Call(uintptr(h))
	var st scmStatus
	ok, _, callErr := procQueryServiceStatusW.Call(uintptr(h), uintptr(unsafe.Pointer(&st)))
	if ok == 0 {
		return 0, lastErr(callErr)
	}
	return st.CurrentState, nil
}

type serviceDescription struct {
	Description *uint16
}

type serviceDelayedAutoStart struct {
	DelayedAutostart uint32
}

// configureServiceAPI sets the start type, the delayed-start flag and the
// description, all of which used to be three sc.exe calls.
func configureServiceAPI(startMode string, delayed bool, description string) error {
	h, err := openService(svcChangeConfig | svcQueryStatus)
	if err != nil {
		return err
	}
	defer procCloseServiceHandleW.Call(uintptr(h))

	startType := uintptr(svcAutoStart)
	switch startMode {
	case "delayed-auto", "auto":
		startType = svcAutoStart
	case "demand":
		startType = svcDemandStart
	case "disabled":
		startType = svcDisabled
	default:
		return fmt.Errorf("不明な開始方法です: %q", startMode)
	}
	ok, _, callErr := procChangeServiceConfigW.Call(
		uintptr(h),
		uintptr(svcWin32OwnProcess),
		startType,
		uintptr(svcErrorNormal),
		0, 0, 0, 0, 0, 0, 0,
	)
	if ok == 0 {
		return scmError("サービスの開始方法を変更できません", lastErr(callErr))
	}

	if err := setDelayedAutoStart(h, delayed); err != nil {
		return err
	}
	if description != "" {
		if desc, err := syscall.UTF16PtrFromString(description); err == nil {
			info := serviceDescription{Description: desc}
			procChangeServiceCfg2W.Call(uintptr(h), uintptr(svcConfigDescription), uintptr(unsafe.Pointer(&info)))
		}
	}
	return nil
}

func setDelayedAutoStart(h syscall.Handle, delayed bool) error {
	info := serviceDelayedAutoStart{}
	if delayed {
		info.DelayedAutostart = 1
	}
	ok, _, callErr := procChangeServiceCfg2W.Call(uintptr(h), uintptr(svcConfigDelayedAutoStart), uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return scmError("遅延自動開始を設定できません", lastErr(callErr))
	}
	return nil
}

// waitServiceStateAPI waits until the service reports the wanted state (or has
// disappeared).
func waitServiceStateAPI(state uint32, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for {
		got, err := queryServiceStateAPI()
		if err != nil || got == state {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}
