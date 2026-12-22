//go:build !windows

package platform

import "fmt"

// ProcessImagePath is only meaningful on Windows; development builds return an
// empty path.
func ProcessImagePath(pid int) string { return "" }

// PortOwner reports what listens on port, as far as a portable build can tell.
func PortOwner(port int) (ProcessInfo, bool) {
	if dialSucceeds(port) {
		return ProcessInfo{PID: 0, Name: "別のプロセス"}, true
	}
	return ProcessInfo{}, false
}

// StaleGuacWinProcesses is a no-op outside Windows: the product targets Windows
// and the development build never starts QEMU or Tomcat.
func StaleGuacWinProcesses(ports []int, runtimeDirs []string) []ProcessInfo { return nil }

// TerminateProcess is a no-op outside Windows.
func TerminateProcess(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("無効な PID です: %d", pid)
	}
	return nil
}

// DescribePort returns "" when port can be bound and a sentence otherwise.
func DescribePort(port int) string {
	if !dialSucceeds(port) {
		if err := bindable(port); err == nil {
			return ""
		}
		return fmt.Sprintf("ポート %d を開けません", port)
	}
	return fmt.Sprintf("ポート %d は別のプロセスが使用中です", port)
}
