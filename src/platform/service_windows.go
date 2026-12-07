//go:build windows

package platform

import (
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// ServiceName is the name GuacWin registers with the Service Control Manager.
const ServiceName = "GuacWin"

// ServiceDisplayName is what the services list shows.
const ServiceDisplayName = "GuacWin (Apache Guacamole for Windows)"

const (
	svcWin32OwnProcess = 0x00000010
	svcStartPending    = 0x00000002
	svcStopPending     = 0x00000003
	svcRunning         = 0x00000004
	svcStopped         = 0x00000001
	svcAcceptStop      = 0x00000001
	svcControlStop     = 0x00000001
)

var (
	procStartService   = advapi32.NewProc("StartServiceCtrlDispatcherW")
	procRegisterStatus = advapi32.NewProc("RegisterServiceCtrlHandlerExW")
	procSetSvcStatus   = advapi32.NewProc("SetServiceStatus")
)

type serviceTableEntry struct {
	ServiceName *uint16
	ServiceProc uintptr
}

type serviceStatus struct {
	ServiceType             uint32
	CurrentState            uint32
	ControlsAccepted        uint32
	Win32ExitCode           uint32
	ServiceSpecificExitCode uint32
	CheckPoint              uint32
	WaitHint                uint32
}

var (
	svcMu      sync.Mutex
	svcRun     func(stop <-chan struct{})
	svcStatus  serviceStatus
	svcHandle  uintptr
	svcStopCh  chan struct{}
	svcDone    chan struct{}
	svcNamePtr *uint16
)

// RunService connects the process to the Service Control Manager and calls run
// once the service is reported as running. run must return when stop is closed.
func RunService(name string, run func(stop <-chan struct{})) error {
	svcRun = run
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	svcNamePtr = p
	table := []serviceTableEntry{
		{ServiceName: p, ServiceProc: syscall.NewCallback(serviceMain)},
		{ServiceName: nil, ServiceProc: 0},
	}
	ret, _, callErr := procStartService.Call(uintptr(unsafe.Pointer(&table[0])))
	if ret == 0 {
		return fmt.Errorf("サービスコントロールマネージャに接続できません: %v", callErr)
	}
	return nil
}

func serviceMain(argc uint32, argv uintptr) uintptr {
	svcStopCh = make(chan struct{})
	svcDone = make(chan struct{})

	handler := syscall.NewCallback(serviceCtrlHandler)
	h, _, _ := procRegisterStatus.Call(
		uintptr(unsafe.Pointer(svcNamePtr)), handler, 0,
	)
	if h == 0 {
		return 0
	}
	svcHandle = h

	svcStatus.ServiceType = svcWin32OwnProcess
	setStatus(svcStartPending, svcAcceptStop, 3000)

	if svcRun != nil {
		go func() {
			svcRun(svcStopCh)
			close(svcDone)
		}()
	}
	setStatus(svcRunning, svcAcceptStop, 0)

	<-svcDone
	setStatus(svcStopped, 0, 0)
	return 0
}

func serviceCtrlHandler(ctrl uint32, evType uint32, evData uintptr, ctx uintptr) uintptr {
	if ctrl == svcControlStop {
		setStatus(svcStopPending, 0, 10000)
		svcMu.Lock()
		if svcStopCh != nil {
			select {
			case <-svcStopCh:
			default:
				close(svcStopCh)
			}
		}
		svcMu.Unlock()
	}
	return 0
}

func setStatus(state, accepted, waitHint uint32) {
	svcStatus.CurrentState = state
	svcStatus.ControlsAccepted = accepted
	svcStatus.WaitHint = waitHint
	svcStatus.CheckPoint = 0
	procSetSvcStatus.Call(svcHandle, uintptr(unsafe.Pointer(&svcStatus)))
}

// serviceInfo runs "sc query" and reports its output and whether the service
// exists. A missing service makes sc.exe exit with a non-zero status, which is
// the normal state for a first installation.
func serviceInfo() (string, bool) {
	return serviceInfoWithin(Run)
}

// serviceInfoWithin is serviceInfo with a caller supplied command runner, so an
// inspection with a budget can bound the query too.
func serviceInfoWithin(run func(string, ...string) ([]byte, error)) (string, bool) {
	out, err := run("sc.exe", "query", ServiceName)
	return strings.TrimSpace(string(out)), err == nil
}

// waitServiceGone waits until the Service Control Manager no longer knows the
// service. sc.exe marks a deleted service "for deletion" while a running
// instance still holds it, and "sc create" fails with 1073 until it is gone.
func waitServiceGone(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if _, ok := serviceInfo(); !ok {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// waitServiceStopped waits until the service reports STOPPED (or disappears).
func waitServiceStopped(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for {
		text, ok := serviceInfo()
		if !ok || strings.Contains(text, "STOPPED") {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// InstallService registers the Windows service with sc.exe. The command line
// points back at this executable in service-run mode.
//
// It can be called on a machine where GuacWin is already registered (an
// upgrade or a repeated install): the old service is stopped and deleted
// first, and the registration is retried once after the Service Control
// Manager has released the old name. That removes the 1073 "service already
// exists" error a plain "sc create" returned.
func InstallService(exePath, root string) (string, error) {
	binPath := fmt.Sprintf(`"%s" service-run --root "%s"`, exePath, root)
	var log strings.Builder

	if text, ok := serviceInfo(); ok {
		log.WriteString(text)
		log.WriteString("\r\n")
		out, _ := Run("sc.exe", "stop", ServiceName)
		log.Write(out)
		waitServiceStopped(25 * time.Second)
		out, _ = Run("sc.exe", "delete", ServiceName)
		log.Write(out)
		if !waitServiceGone(25 * time.Second) {
			log.WriteString("サービス GuacWin の削除待ちがタイムアウトしました。登録を再試行します。\r\n")
		}
	}

	create := func() ([]byte, error) {
		return Run("sc.exe", "create", ServiceName,
			"binPath=", binPath,
			"start=", "auto",
			"DisplayName=", ServiceDisplayName,
		)
	}
	out, err := create()
	log.Write(out)
	if err != nil {
		// The name can still be held for a moment on a busy machine; try once
		// more after asking the SCM to remove it again.
		if _, stillThere := serviceInfo(); stillThere {
			Run("sc.exe", "stop", ServiceName)
			waitServiceStopped(10 * time.Second)
			Run("sc.exe", "delete", ServiceName)
			waitServiceGone(10 * time.Second)
			out, err = create()
			log.Write(out)
		}
	}
	if err != nil {
		return log.String(), fmt.Errorf("サービスを登録できません: %w", err)
	}
	// A missing description is not fatal.
	if out, derr := Run("sc.exe", "description", ServiceName,
		"GuacWin - Windows native Apache Guacamole runner (guacd appliance + Tomcat)"); derr == nil {
		log.Write(out)
	}
	return log.String(), nil
}

// UninstallService removes the service. Removing a service that is not
// installed is not an error: installers and the uninstaller can call it
// unconditionally.
func UninstallService() (string, error) {
	if _, ok := serviceInfo(); !ok {
		return "サービス GuacWin は登録されていません。", nil
	}
	Run("sc.exe", "stop", ServiceName)
	waitServiceStopped(20 * time.Second)
	out, err := Run("sc.exe", "delete", ServiceName)
	if err != nil {
		return string(out), err
	}
	waitServiceGone(20 * time.Second)
	return string(out), nil
}

// StartServiceByName starts a registered service.
func StartServiceByName() (string, error) {
	out, err := Run("sc.exe", "start", ServiceName)
	return string(out), err
}

// StopServiceByName stops a registered service.
func StopServiceByName() (string, error) {
	out, err := Run("sc.exe", "stop", ServiceName)
	return string(out), err
}

// QueryService prints the service state as reported by sc.exe.
func QueryService() (string, error) {
	out, err := Run("sc.exe", "query", ServiceName)
	text := strings.TrimSpace(string(out))
	return text, err
}

// SetServiceStartMode changes how the Service Control Manager starts GuacWin.
//
//	mode "auto"          at boot
//	mode "delayed-auto"  at boot, a little later (recommended on slow disks)
//	mode "demand"        only when someone asks
//	mode "disabled"      never
//
// It reports the command output so the settings app can show it, and it treats
// an unknown mode as an error instead of passing it to sc.exe.
func SetServiceStartMode(mode string) (string, error) {
	switch mode {
	case "auto", "delayed-auto", "demand", "disabled":
	default:
		return "", fmt.Errorf("不明な開始方法です: %q", mode)
	}
	if _, ok := serviceInfo(); !ok {
		return "", fmt.Errorf("サービス %s は登録されていません", ServiceName)
	}
	out, err := Run("sc.exe", "config", ServiceName, "start=", mode)
	if err != nil {
		return string(out), fmt.Errorf("サービスの開始方法を %s に変更できません: %w", mode, err)
	}
	return string(out), nil
}

// ServiceSupported always reports true on Windows.
func ServiceSupported() bool { return true }

// ServiceRunning reports whether the GuacWin service is registered and in the
// RUNNING state. A desktop start uses it to wait for the service console
// instead of opening a second stack against the same ports.
func ServiceRunning() bool {
	text, ok := serviceInfo()
	return ok && strings.Contains(text, "RUNNING")
}
