// Port and process inspection used to survive a restart.
//
// GuacWin owns two host ports that outlive a crashed run: the guacd forward
// (QEMU) and the Tomcat HTTP port (java.exe). When an earlier run, a Windows
// service or an older installation leaves one of those processes behind, the
// next start cannot bind the port. QEMU then exits with
//
//	-netdev user,...: Could not set up host forwarding rule
//
// while a plain TCP dial still succeeds against the leftover process, which made
// the console report "guacd が応答しました" and carry on to Tomcat. The helpers
// here let the supervisor find and remove its own leftovers, name a foreign
// process that holds the port, and explain a Windows port reservation, before
// it starts anything.
package platform

import (
	"encoding/csv"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
)

// TCPOwner is one TCP socket as the operating system lists it.
type TCPOwner struct {
	Addr string
	Port int
	PID  int
}

// ProcessInfo is a running process as the operating system reports it.
type ProcessInfo struct {
	PID  int
	Name string
	Path string
}

// String renders a process for a log line, for example
// "qemu-system-x86_64.exe (PID 8672, C:\Program Files\GuacWin\runtime\qemu\qemu-system-x86_64.exe)".
func (p ProcessInfo) String() string {
	if p.Name == "" && p.PID == 0 {
		return "不明なプロセス"
	}
	detail := "PID " + strconv.Itoa(p.PID)
	if p.Path != "" {
		detail += ", " + p.Path
	}
	return p.Name + " (" + detail + ")"
}

// ParseNetstatTCP reads `netstat -ano -p tcp` output and returns every socket
// with its owning process id. Rows without a usable PID are skipped.
func ParseNetstatTCP(out string) []TCPOwner {
	var owners []TCPOwner
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 4 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if proto != "tcp" && proto != "tcpv6" && proto != "tcpv4" {
			continue
		}
		port, ok := portFromEndpoint(fields[1])
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(fields[len(fields)-1])
		if err != nil || pid <= 0 {
			continue
		}
		owners = append(owners, TCPOwner{Addr: fields[1], Port: port, PID: pid})
	}
	return owners
}

// portFromEndpoint extracts the port from "127.0.0.1:34822" or "[::]:445".
func portFromEndpoint(endpoint string) (int, bool) {
	i := strings.LastIndex(endpoint, ":")
	if i < 0 || i+1 >= len(endpoint) {
		return 0, false
	}
	port, err := strconv.Atoi(endpoint[i+1:])
	if err != nil || port <= 0 || port > 65535 {
		return 0, false
	}
	return port, true
}

// ParseTasklistCSV reads `tasklist /FO CSV /NH` output.
func ParseTasklistCSV(out string) []ProcessInfo {
	var procs []ProcessInfo
	reader := csv.NewReader(strings.NewReader(out))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			// A malformed row is not worth aborting the scan for.
			break
		}
		if len(record) < 2 {
			continue
		}
		pid, convErr := strconv.Atoi(strings.TrimSpace(record[1]))
		if convErr != nil || pid <= 0 {
			continue
		}
		name := strings.TrimSpace(record[0])
		if strings.EqualFold(name, "Image Name") {
			continue
		}
		procs = append(procs, ProcessInfo{PID: pid, Name: name})
	}
	return procs
}

// ParseExcludedPortRanges reads the numeric ranges out of
// `netsh int ipv4 show excludedportrange protocol=tcp` output. The headings are
// localised, so only the two integer columns are used.
func ParseExcludedPortRanges(out string) [][2]int {
	var ranges [][2]int
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) != 2 {
			continue
		}
		first, err1 := strconv.Atoi(fields[0])
		second, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			continue
		}
		if first <= 0 || second < first || second > 65535 {
			continue
		}
		ranges = append(ranges, [2]int{first, second})
	}
	return ranges
}

// PortInRanges reports whether port falls inside one of the ranges.
func PortInRanges(port int, ranges [][2]int) bool {
	for _, r := range ranges {
		if port >= r[0] && port <= r[1] {
			return true
		}
	}
	return false
}

// GuacWinImage reports whether name is one of the processes GuacWin starts.
func GuacWinImage(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "qemu-system-x86_64.exe", "java.exe":
		return true
	}
	return false
}

// LooksLikeGuacWinProcess reports whether name and path belong to a GuacWin
// runtime component. Paths are compared with both separators so a value that
// came from a command line or a WSL path is still recognised. A path the helper
// could not read leaves the decision to the caller, which can fall back to the
// port the process holds.
func LooksLikeGuacWinProcess(name, path string) bool {
	if !GuacWinImage(name) {
		return false
	}
	if path == "" {
		return false
	}
	normalised := strings.ToLower(strings.ReplaceAll(path, "\\", "/"))
	isQemu := strings.EqualFold(name, "qemu-system-x86_64.exe")
	if isQemu {
		if strings.Contains(normalised, "/runtime/qemu/") {
			return true
		}
		// An older GuacWin kept the runtime directly below its own folder.
		return strings.Contains(normalised, "/guacwin/") && strings.Contains(normalised, "qemu")
	}
	if strings.Contains(normalised, "/runtime/jre/") {
		return true
	}
	return strings.Contains(normalised, "/guacwin/") && strings.Contains(normalised, "jre")
}

// mergeProcesses appends p when no process with the same PID is present.
func mergeProcesses(list []ProcessInfo, p ProcessInfo) []ProcessInfo {
	if p.PID <= 0 {
		return list
	}
	for _, existing := range list {
		if existing.PID == p.PID {
			return list
		}
	}
	return append(list, p)
}

// dialSucceeds reports whether something accepts a TCP connection.
func dialSucceeds(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 700*1000*1000)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// bindable reports whether a listener can be created on 127.0.0.1:port.
func bindable(port int) error {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	_ = l.Close()
	return nil
}

// portRangeString formats a netstat row for a log line.
func portRangeString(o TCPOwner) string {
	return fmt.Sprintf("%s (PID %d)", o.Addr, o.PID)
}
