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

// InstallService registers the Windows service. The command line points back at
// this executable in service-run mode.
//
// It can be called on a machine where GuacWin is already registered (an
// upgrade or a repeated install): the old service is stopped and deleted
// first, and the registration retried while the Service Control Manager is
// still releasing the old name (1072/1073).
//
// The registration itself goes through the Service Control Manager API rather
// than "sc.exe": the API takes the path as a single string, so a folder with a
// space in it ("C:\Program Files\GuacWin") cannot be split again, and a 32-bit
// installer process reaches the same 64-bit SCM as a 64-bit one.
func InstallService(exePath, root string) (string, error) {
	binPath := ServiceBinPath(exePath, root)
	var log strings.Builder
	fmt.Fprintf(&log, "サービスに登録するコマンド: %s\r\n", binPath)

	if text, ok := serviceInfo(); ok {
		log.WriteString(text)
		log.WriteString("\r\n")
		if err := stopServiceAPI(); err != nil {
			fmt.Fprintf(&log, "既存サービスを停止できませんでした: %v\r\n", err)
		}
		waitServiceStopped(25 * time.Second)
		if err := deleteServiceAPI(); err != nil {
			fmt.Fprintf(&log, "既存サービスを削除できませんでした: %v\r\n", err)
		}
		waitServiceGone(25 * time.Second)
	}

	if err := installServiceAPI(binPath, &log); err != nil {
		return log.String(), err
	}
	if err := configureServiceAPI("auto", false,
		"GuacWin - Windows native Apache Guacamole runner (guacd appliance + Tomcat)"); err != nil {
		// A missing description or delayed-start flag is not fatal: the service
		// is registered and starts at boot.
		fmt.Fprintf(&log, "サービスの設定を書き込めませんでした: %v\r\n", err)
	}
	return log.String(), nil
}

// UninstallService removes the service. Removing a service that is not
// installed is not an error: installers and the uninstaller can call it
// unconditionally.
func UninstallService() (string, error) {
	exists, err := serviceExists()
	if err != nil || !exists {
		return "サービス GuacWin は登録されていません。", nil
	}
	var log strings.Builder
	if err := stopServiceAPI(); err != nil {
		fmt.Fprintf(&log, "停止: %v\r\n", err)
	}
	waitServiceStopped(20 * time.Second)
	if err := deleteServiceAPI(); err != nil {
		return log.String(), scmError("サービスを削除できません", err)
	}
	waitServiceGone(20 * time.Second)
	log.WriteString("サービス GuacWin を削除しました。")
	return log.String(), nil
}

// StartServiceByName starts a registered service.
func StartServiceByName() (string, error) {
	if err := startServiceAPI(); err != nil {
		if errnoOf(err) == errorServiceAlreadyRunning {
			return "サービス GuacWin は既に実行中です。", nil
		}
		return fmt.Sprintf("開始: %v", err), scmError("サービス GuacWin を開始できません", err)
	}
	return "サービス GuacWin を開始しました。", nil
}

// StopServiceByName stops a registered service.
func StopServiceByName() (string, error) {
	if err := stopServiceAPI(); err != nil {
		if errnoOf(err) == errorServiceNotActive || errnoOf(err) == errorServiceDoesNotExist {
			return "サービス GuacWin は停止しています。", nil
		}
		return fmt.Sprintf("停止: %v", err), scmError("サービス GuacWin を停止できません", err)
	}
	waitServiceStateAPI(svcStatusStopped, 20*time.Second)
	return "サービス GuacWin を停止しました。", nil
}

// QueryService prints the service state as reported by the SCM.
func QueryService() (string, error) {
	state, err := queryServiceStateAPI()
	if err != nil {
		if errnoOf(err) == errorServiceDoesNotExist {
			return "サービス GuacWin は登録されていません。", err
		}
		return fmt.Sprintf("%v", err), err
	}
	return fmt.Sprintf("サービス GuacWin: %s", serviceStateName(state)), nil
}

func serviceStateName(state uint32) string {
	switch state {
	case svcStatusStopped:
		return "STOPPED (停止)"
	case 0x00000002:
		return "START_PENDING (開始中)"
	case 0x00000003:
		return "STOP_PENDING (停止中)"
	case svcStatusRunning:
		return "RUNNING (実行中)"
	case 0x00000005:
		return "CONTINUE_PENDING"
	case 0x00000006:
		return "PAUSE_PENDING"
	case 0x00000007:
		return "PAUSED"
	}
	return fmt.Sprintf("状態コード %d", state)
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
	if exists, err := serviceExists(); err != nil || !exists {
		return "", fmt.Errorf("サービス %s は登録されていません", ServiceName)
	}
	if err := configureServiceAPI(mode, mode == "delayed-auto", ""); err != nil {
		return "", fmt.Errorf("サービスの開始方法を %s に変更できません: %w", mode, err)
	}
	return fmt.Sprintf("サービスの開始方法を %s に変更しました。", mode), nil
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
