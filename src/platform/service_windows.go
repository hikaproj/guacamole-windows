//go:build windows

package platform

import (
	"fmt"
	"strings"
	"sync"
	"syscall"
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

// InstallService registers the Windows service with sc.exe. The command line
// points back at this executable in service-run mode.
func InstallService(exePath, root string) (string, error) {
	binPath := fmt.Sprintf(`"%s" service-run --root "%s"`, exePath, root)
	out, err := Run("sc.exe", "create", ServiceName,
		"binPath=", binPath,
		"start=", "auto",
		"DisplayName=", ServiceDisplayName,
	)
	if err != nil {
		return string(out), fmt.Errorf("サービスを登録できません: %w", err)
	}
	if _, err := Run("sc.exe", "description", ServiceName,
		"GuacWin - Windows native Apache Guacamole runner (guacd appliance + Tomcat)"); err != nil {
		// A missing description is not fatal.
		_ = err
	}
	return string(out), nil
}

// UninstallService removes the service.
func UninstallService() (string, error) {
	out, err := Run("sc.exe", "delete", ServiceName)
	return string(out), err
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

// ServiceSupported always reports true on Windows.
func ServiceSupported() bool { return true }
