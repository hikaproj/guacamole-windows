package platform

import "strings"

// parseServiceStartMode reads the START_TYPE line of "sc.exe qc <name>".
//
//	START_TYPE         : 2   AUTO_START
//	START_TYPE         : 2   AUTO_START  (DELAYED)
//	START_TYPE         : 3   DEMAND_START
func parseServiceStartMode(text string) string {
	for _, line := range strings.Split(text, "\n") {
		upper := strings.ToUpper(line)
		if !strings.Contains(upper, "START_TYPE") {
			continue
		}
		switch {
		case strings.Contains(upper, "DELAYED"):
			return "delayed-auto"
		case strings.Contains(upper, "AUTO_START"):
			return "auto"
		case strings.Contains(upper, "DEMAND_START"):
			return "demand"
		case strings.Contains(upper, "DISABLED"):
			return "disabled"
		}
	}
	return ""
}

// parseServiceState reads the STATE line of "sc.exe query <name>".
//
//	STATE              : 4  RUNNING
func parseServiceState(text string) string {
	for _, line := range strings.Split(text, "\n") {
		upper := strings.ToUpper(line)
		if !strings.Contains(upper, "STATE") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 4 {
			return fields[3]
		}
	}
	return ""
}

// parseRunEntryOutput extracts the GuacWin command from the output of
//
//	reg query HKCU\Software\Microsoft\Windows\CurrentVersion\Run /v GuacWin
//
// which prints a header, a blank line and one line with the name, REG_SZ and the
// command. The command itself may contain spaces and quotes.
func parseRunEntryOutput(out string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "GuacWin") || !strings.Contains(line, "REG_SZ") {
			continue
		}
		if i := strings.Index(line, "REG_SZ"); i >= 0 {
			cmd := strings.TrimSpace(line[i+len("REG_SZ"):])
			if cmd != "" {
				return cmd, true
			}
		}
	}
	return "", false
}
