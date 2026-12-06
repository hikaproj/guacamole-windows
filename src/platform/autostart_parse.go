package platform

import (
	"strconv"
	"strings"
)

// AutoStart modes as they are stored in guacwin.json and on the command line.
// They match the constants of the config package; they are repeated here so the
// platform package does not depend on the settings document.
const (
	AutoStartNone               = "none"
	AutoStartBeforeLogon        = "before_logon"
	AutoStartBeforeLogonDelayed = "before_logon_delayed"
	AutoStartAfterLogon         = "after_logon"
)

// DetectAutoStartMode reports the mode the operating system currently implies,
// which is what the settings page compares the saved mode against. A Run value
// counts as after_logon: since 1.0.6 the logon start is registered there rather
// than as a Startup shortcut.
func DetectAutoStartMode(st AutoStartState) string {
	if st.ServiceRegistered {
		if st.ServiceStartMode == "delayed-auto" {
			return AutoStartBeforeLogonDelayed
		}
		return AutoStartBeforeLogon
	}
	if st.RunEntryExists || st.StartupShortcutExists || st.AllUsersShortcutExists {
		return AutoStartAfterLogon
	}
	return AutoStartNone
}

// RunEntryDelay reads the --autostart-delay value out of a Run value such as
//
//	"C:\Program Files\GuacWin\guacwin-tray.exe" --autostart-delay 30
//
// so the settings page can tell whether the saved delay is the registered one.
func RunEntryDelay(command string) (int, bool) {
	fields := strings.Fields(command)
	for i, field := range fields {
		value := ""
		switch {
		case strings.EqualFold(field, "--autostart-delay"):
			if i+1 < len(fields) {
				value = fields[i+1]
			}
		case strings.HasPrefix(field, "--autostart-delay="):
			value = strings.TrimPrefix(field, "--autostart-delay=")
		}
		if value = strings.Trim(value, "\"');,"); value == "" {
			continue
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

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
