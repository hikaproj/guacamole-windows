//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const startupShortcutName = "GuacWin.lnk"

// scheduledTaskName is deleted during every switch so an old task-based
// autostart never competes with the service or the startup shortcut.
const scheduledTaskName = "GuacWin"

// AutoStartState is what GuacWin found in the operating system. The settings
// page shows it next to the configured mode, so a mode that was saved without
// the needed rights is visible as a mismatch instead of being silently ignored.
type AutoStartState struct {
	ServiceRegistered      bool
	ServiceState           string
	ServiceStartMode       string // auto / delayed-auto / demand / disabled
	StartupShortcut        string
	StartupShortcutExists  bool
	AllUsersShortcut       string
	AllUsersShortcutExists bool
	ScheduledTaskExists    bool
	// RunEntry is the "start GuacWin at logon" command in the Run key. It is
	// written to HKLM when the console runs as SYSTEM (the Windows service) and
	// to HKCU when a user started the console, so it always belongs to a real
	// logged-on account.
	RunEntryExists bool
	RunEntryScope  string
	RunEntry       string
}

// InspectAutoStart reports the service, startup shortcut and scheduled task
// without changing anything.
func InspectAutoStart() AutoStartState {
	st := AutoStartState{StartupShortcut: startupShortcutPath()}
	if programData := os.Getenv("ProgramData"); programData != "" {
		st.AllUsersShortcut = filepath.Join(programData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", startupShortcutName)
		if _, err := os.Stat(st.AllUsersShortcut); err == nil {
			st.AllUsersShortcutExists = true
		}
	}
	if text, ok := serviceInfo(); ok {
		st.ServiceRegistered = true
		st.ServiceState = parseServiceState(text)
		if qc, err := Run("sc.exe", "qc", ServiceName); err == nil {
			st.ServiceStartMode = parseServiceStartMode(string(qc))
		}
	}
	if st.StartupShortcut != "" {
		if _, err := os.Stat(st.StartupShortcut); err == nil {
			st.StartupShortcutExists = true
		}
	}
	if _, err := Run("schtasks.exe", "/Query", "/TN", scheduledTaskName); err == nil {
		st.ScheduledTaskExists = true
	}
	if cmd, ok := queryRunEntry("HKCU"); ok {
		st.RunEntryExists, st.RunEntryScope, st.RunEntry = true, "HKCU", cmd
	} else if cmd, ok := queryRunEntry("HKLM"); ok {
		st.RunEntryExists, st.RunEntryScope, st.RunEntry = true, "HKLM", cmd
	}
	return st
}

// ApplyAutoStart switches the OS registration to one of the four modes without
// leaving an old service, shortcut or scheduled task behind. It is safe to call
// for every save: each branch removes the other mechanisms first.
//
//	mode "none"                 nothing is registered
//	mode "before_logon"         service with start=auto
//	mode "before_logon_delayed" service with start=delayed-auto
//	mode "after_logon"          per-user startup shortcut with --autostart-delay
func ApplyAutoStart(mode string, delaySeconds int, exePath, root string) (string, error) {
	if delaySeconds < 0 {
		delaySeconds = 0
	}
	if delaySeconds > 86400 {
		delaySeconds = 86400
	}
	var log strings.Builder

	switch mode {
	case "none":
		removeAutoStartShortcuts(&log)
		removeRunEntries(&log)
		removeScheduledTask(&log)
		if _, ok := serviceInfo(); ok {
			if !IsAdmin() {
				fmt.Fprintln(&log, "既存のサービス GuacWin の削除には管理者権限が必要です。")
			}
			out, err := UninstallService()
			log.WriteString(out)
			if err != nil {
				fmt.Fprintf(&log, "サービスの削除に失敗しました: %v\n", err)
			}
		}
		if _, still := serviceInfo(); still {
			return strings.TrimSpace(log.String()), errors.New("サービス GuacWin が残っています。管理者として GuacWin を起動し、もう一度保存してください")
		}
	case "before_logon", "before_logon_delayed":
		removeAutoStartShortcuts(&log)
		removeRunEntries(&log)
		removeScheduledTask(&log)
		if !IsAdmin() {
			return strings.TrimSpace(log.String()), errors.New("ログオン前の自動起動には管理者権限が必要です。管理者として GuacWin を起動し、設定を保存し直してください")
		}
		// Keep an existing registration as it is: reinstalling would stop the
		// service, and when this console *is* that service the stop would kill
		// the request that is being answered.
		if _, exists := serviceInfo(); exists {
			fmt.Fprintln(&log, "既存のサービス GuacWin を使います")
		} else {
			out, err := InstallService(exePath, root)
			log.WriteString(out)
			if err != nil {
				return strings.TrimSpace(log.String()), err
			}
		}
		start := "auto"
		if mode == "before_logon_delayed" {
			start = "delayed-auto"
		}
		cfgOut, cfgErr := Run("sc.exe", "config", ServiceName, "start=", start)
		log.Write(cfgOut)
		if cfgErr != nil {
			return strings.TrimSpace(log.String()), fmt.Errorf("サービスの開始タイミングを %s に変更できません: %w", start, cfgErr)
		}
	case "after_logon":
		removeAutoStartShortcuts(&log)
		removeRunEntries(&log)
		removeScheduledTask(&log)
		// Register the logon entry first: removing the service can end this
		// very process (the console usually runs inside it), and the logon
		// start must survive that.
		if err := createRunEntry(exePath, delaySeconds, &log); err != nil {
			return strings.TrimSpace(log.String()), err
		}
		if _, ok := serviceInfo(); ok {
			if !IsAdmin() {
				fmt.Fprintln(&log, "既存のサービス GuacWin の削除には管理者権限が必要です。")
			}
			out, err := UninstallService()
			log.WriteString(out)
			if err != nil {
				fmt.Fprintf(&log, "サービスの削除に失敗しました: %v\n", err)
			}
		}
		if _, still := serviceInfo(); still {
			return strings.TrimSpace(log.String()), errors.New("サービス GuacWin が残っているため、ログオン後の自動起動と競合します。管理者として GuacWin を起動し、もう一度保存してください")
		}
	default:
		return "", fmt.Errorf("不明な自動起動モードです: %q", mode)
	}
	return strings.TrimSpace(log.String()), nil
}

// startupShortcutPath is the per-user Startup folder, which needs no
// administrator rights and is the natural place for "after logon".
func startupShortcutPath() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return ""
	}
	return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", startupShortcutName)
}

// startupDirs lists the per-user and all-users Startup folders so switching
// modes also removes a shortcut an older installer wrote for every user.
func startupDirs() []string {
	var dirs []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		dirs = append(dirs, filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup"))
	}
	if programData := os.Getenv("ProgramData"); programData != "" {
		dirs = append(dirs, filepath.Join(programData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup"))
	}
	return dirs
}

func removeAutoStartShortcuts(log *strings.Builder) {
	for _, dir := range startupDirs() {
		for _, name := range []string{startupShortcutName, "GuacWin.cmd"} {
			path := filepath.Join(dir, name)
			err := os.Remove(path)
			switch {
			case err == nil:
				fmt.Fprintf(log, "古いスタートアップ %s を削除しました\n", path)
			case os.IsNotExist(err):
			default:
				fmt.Fprintf(log, "スタートアップ %s を削除できません: %v\n", path, err)
			}
		}
	}
}

func removeScheduledTask(log *strings.Builder) {
	out, err := Run("schtasks.exe", "/Delete", "/TN", scheduledTaskName, "/F")
	if err == nil {
		fmt.Fprintln(log, "古いタスク GuacWin を削除しました")
		log.WriteString(string(out))
	}
}

// runKeyRoot is where an after-logon entry belongs. The Windows service runs
// the console as SYSTEM, whose HKCU is not a person's profile; writing the
// machine Run key there starts the tray in every user's session instead.
func runKeyRoot() string {
	if runningAsSystem() {
		return "HKLM"
	}
	return "HKCU"
}

func runningAsSystem() bool {
	user := strings.ToLower(strings.TrimSpace(os.Getenv("USERNAME")))
	profile := strings.ToLower(os.Getenv("USERPROFILE"))
	return user == "system" || user == "local service" || user == "network service" ||
		strings.Contains(profile, `systemprofile`) || strings.Contains(profile, `serviceprofile`)
}

func runKeyPath(root string) string {
	return root + `\Software\Microsoft\Windows\CurrentVersion\Run`
}

func queryRunEntry(root string) (string, bool) {
	out, err := Run("reg.exe", "query", runKeyPath(root), "/v", "GuacWin")
	if err != nil {
		return "", false
	}
	return parseRunEntryOutput(string(out))
}

// createRunEntry registers the tray in the Run key with the after-logon delay.
func createRunEntry(exePath string, delaySeconds int, log *strings.Builder) error {
	target, args := trayCommand(exePath, delaySeconds)
	command := fmt.Sprintf("\"%s\" %s", target, args)
	root := runKeyRoot()
	out, err := Run("reg.exe", "add", runKeyPath(root), "/v", "GuacWin", "/t", "REG_SZ", "/d", command, "/f")
	log.Write(out)
	if err != nil {
		return fmt.Errorf("スタートアップ (Run) に登録できません: %w", err)
	}
	if _, ok := queryRunEntry(root); !ok {
		return errors.New("スタートアップ (Run) の登録を確認できませんでした")
	}
	return nil
}

// removeRunEntries deletes the Run value from both scopes. A failed HKLM delete
// (no administrator rights) is logged but does not stop the other work.
func removeRunEntries(log *strings.Builder) {
	for _, root := range []string{"HKCU", "HKLM"} {
		if _, ok := queryRunEntry(root); !ok {
			continue
		}
		out, err := Run("reg.exe", "delete", runKeyPath(root), "/v", "GuacWin", "/f")
		if err == nil {
			fmt.Fprintf(log, "古いスタートアップ (Run\\%s) を削除しました\n", root)
			continue
		}
		log.Write(out)
		fmt.Fprintf(log, "スタートアップ (Run\\%s) を削除できません: %v\n", root, err)
	}
}

// trayCommand picks guacwin-tray.exe next to the running executable, and falls
// back to asking guacwin.exe itself to start the tray.
func trayCommand(exePath string, delaySeconds int) (target, args string) {
	tray := filepath.Join(filepath.Dir(exePath), "guacwin-tray.exe")
	if _, err := os.Stat(tray); err == nil {
		return tray, fmt.Sprintf("--autostart-delay %d", delaySeconds)
	}
	return exePath, fmt.Sprintf("tray --autostart-delay %d", delaySeconds)
}
