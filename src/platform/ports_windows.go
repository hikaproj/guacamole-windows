//go:build windows

package platform

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// runTool runs a short lived Windows tool with a deadline. tasklist, netstat and
// netsh take a moment on a busy machine, and a filter driver can hold them for
// much longer; a status request must never wait for that.
func runTool(timeout time.Duration, exe string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.SysProcAttr = sysProcAttr()
	cmd.WaitDelay = 2 * time.Second
	return cmd.CombinedOutput()
}

const processQueryLimitedInformation = 0x1000

// systemExe resolves a Windows tool through %SystemRoot%, because a service
// started by the Service Control Manager may run with a PATH that does not list
// System32.
func systemExe(name string) string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	candidate := filepath.Join(root, "System32", name)
	if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
		return candidate
	}
	return name
}

var (
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procCreateToolhelp32Snapshot   = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW            = kernel32.NewProc("Process32FirstW")
	procProcess32NextW             = kernel32.NewProc("Process32NextW")
)

// th32csSnapProcess is TH32CS_SNAPPROCESS: every process of the system.
const th32csSnapProcess = 0x00000002

// processEntry32W mirrors PROCESSENTRY32W. The field order and the sizes
// matter: Windows writes into this memory.
type processEntry32W struct {
	Size            uint32
	CntUsage        uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

// snapshotProcesses lists every process through the Toolhelp32 API. This is the
// path used on Windows, including IoT and Embedded images: unlike tasklist.exe
// or wmic, CreateToolhelp32Snapshot is part of kernel32 and cannot be removed.
func snapshotProcesses() []ProcessInfo {
	h, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if h == 0 || h == ^uintptr(0) {
		return nil
	}
	defer procCloseHandle.Call(h)

	var entry processEntry32W
	entry.Size = uint32(unsafe.Sizeof(entry))
	ret, _, _ := procProcess32FirstW.Call(h, uintptr(unsafe.Pointer(&entry)))
	var out []ProcessInfo
	for ret != 0 {
		name := syscall.UTF16ToString(entry.ExeFile[:])
		if name != "" {
			out = append(out, ProcessInfo{PID: int(entry.ProcessID), Name: name})
		}
		ret, _, _ = procProcess32NextW.Call(h, uintptr(unsafe.Pointer(&entry)))
	}
	return out
}

// ProcessImagePath returns the full path of a running process. An elevated
// process, or one of another user, cannot always be opened; the empty string
// then means "unknown", not "not GuacWin".
func ProcessImagePath(pid int) string {
	if pid <= 0 {
		return ""
	}
	handle, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if handle == 0 {
		return ""
	}
	defer procCloseHandle.Call(handle)
	buf := make([]uint16, 2048)
	size := uint32(len(buf))
	ok, _, _ := procQueryFullProcessImageNameW.Call(handle, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || size == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

// listProcesses returns every process the current user may inspect, with its
// image path when that can be read.
func listProcesses() []ProcessInfo {
	procs := snapshotProcesses()
	if len(procs) == 0 {
		// A stripped image that does not answer the snapshot still has the task
		// list; it is only used in that case.
		out, err := runTool(15*time.Second, systemExe("tasklist.exe"), "/FO", "CSV", "/NH")
		if err != nil {
			return nil
		}
		procs = ParseTasklistCSV(string(out))
	}
	for i := range procs {
		// Only the two images GuacWin starts need their full path; opening every
		// process on the machine would be slow and mostly pointless.
		if GuacWinImage(procs[i].Name) {
			procs[i].Path = ProcessImagePath(procs[i].PID)
		}
	}
	return procs
}

// tcpOwners lists TCP sockets with their owning process.
func tcpOwners() []TCPOwner {
	out, err := runTool(15*time.Second, systemExe("netstat.exe"), "-ano", "-p", "tcp")
	if err != nil {
		return nil
	}
	return ParseNetstatTCP(string(out))
}

// PortOwner reports the process listening on port, preferring loopback rows.
func PortOwner(port int) (ProcessInfo, bool) {
	var best *TCPOwner
	for _, owner := range tcpOwners() {
		if owner.Port != port {
			continue
		}
		if best == nil {
			copied := owner
			best = &copied
			continue
		}
		if strings.Contains(owner.Addr, "127.0.0.1") && !strings.Contains(best.Addr, "127.0.0.1") {
			copied := owner
			best = &copied
		}
	}
	if best == nil {
		return ProcessInfo{}, false
	}
	info := ProcessInfo{PID: best.PID, Path: ProcessImagePath(best.PID)}
	info.Name = filepath.Base(info.Path)
	if info.Name == "" || info.Name == "." {
		info.Name = imageName(best.PID)
	}
	return info, true
}

// imageName looks a process id up in the task list (used when the path is not
// readable, for example for a service running as another account).
func imageName(pid int) string {
	for _, proc := range snapshotProcesses() {
		if proc.PID == pid {
			return proc.Name
		}
	}
	out, err := runTool(15*time.Second, systemExe("tasklist.exe"), "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH")
	if err != nil {
		return ""
	}
	for _, proc := range ParseTasklistCSV(string(out)) {
		if proc.PID == pid {
			return proc.Name
		}
	}
	return ""
}

// TerminateProcess kills pid and its children.
func TerminateProcess(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("無効な PID です: %d", pid)
	}
	if out, err := runTool(20*time.Second, systemExe("taskkill.exe"), "/PID", strconv.Itoa(pid), "/T", "/F"); err != nil {
		return fmt.Errorf("PID %d を終了できません: %v %s", pid, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// StaleGuacWinProcesses returns leftover processes of this GuacWin: QEMU and
// java.exe started from any GuacWin runtime, plus whatever holds one of ports
// under one of those image names. Processes that belong to another program are
// not returned, so the caller never kills them.
func StaleGuacWinProcesses(ports []int, runtimeDirs []string) []ProcessInfo {
	var found []ProcessInfo
	for _, proc := range listProcesses() {
		if !GuacWinImage(proc.Name) {
			continue
		}
		if pathUnderAny(proc.Path, runtimeDirs) || LooksLikeGuacWinProcess(proc.Name, proc.Path) {
			found = mergeProcesses(found, proc)
		}
	}
	for _, port := range ports {
		owner, ok := PortOwner(port)
		if !ok {
			continue
		}
		if !GuacWinImage(owner.Name) {
			continue
		}
		// A GuacWin image that holds one of our ports is ours even when its
		// path could not be read (the service runs in another session).
		if owner.Path == "" || pathUnderAny(owner.Path, runtimeDirs) || LooksLikeGuacWinProcess(owner.Name, owner.Path) {
			found = mergeProcesses(found, owner)
		}
	}
	return found
}

// pathUnderAny reports whether path sits below one of dirs.
func pathUnderAny(path string, dirs []string) bool {
	if path == "" {
		return false
	}
	cleaned := strings.ToLower(strings.ReplaceAll(path, "\\", "/"))
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		prefix := strings.ToLower(strings.ReplaceAll(strings.TrimRight(dir, "\\/"), "\\", "/")) + "/"
		if strings.HasPrefix(cleaned, prefix) {
			return true
		}
	}
	return false
}

// DescribePort returns "" when GuacWin may bind port on 127.0.0.1, and
// otherwise a sentence that names what is in the way.
func DescribePort(port int) string {
	if !dialSucceeds(port) {
		if err := bindable(port); err == nil {
			return ""
		}
		if message := reservedPortMessage(port); message != "" {
			return message
		}
		return fmt.Sprintf("ポート %d を開けません (Windows が拒否しました)", port)
	}
	if owner, ok := PortOwner(port); ok {
		return fmt.Sprintf("ポート %d は %s が使用中です", port, owner.String())
	}
	return fmt.Sprintf("ポート %d は別のプロセスが使用中です", port)
}

// reservedPortMessage explains an excluded port range when the port falls into
// one (Hyper-V, WSL and Docker reserve blocks of ports at boot).
func reservedPortMessage(port int) string {
	out, err := runTool(15*time.Second, systemExe("netsh.exe"), "int", "ipv4", "show", "excludedportrange", "protocol=tcp")
	if err != nil {
		return ""
	}
	for _, r := range ParseExcludedPortRanges(string(out)) {
		if PortInRanges(port, [][2]int{r}) {
			return fmt.Sprintf("ポート %d は Windows の予約済み範囲 (%d-%d) に入っているため使用できません。"+
				"Hyper-V / WSL / Docker が確保している可能性があります。"+
				"GuacWin 設定のポートを変えるか、netsh int ipv4 set dynamicport tcp で範囲を調整してください", port, r[0], r[1])
		}
	}
	return ""
}
