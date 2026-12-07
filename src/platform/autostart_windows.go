//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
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
	// Problems lists what could not be read. A helper command that timed out
	// leaves its part unknown instead of blocking the caller, so a page or a
	// window can say "this could not be read" rather than never appearing.
	Problems []string
}

// InspectAutoStart reports the service, startup shortcut and scheduled task
// without changing anything.
func InspectAutoStart() AutoStartState {
	return InspectAutoStartWithin(0)
}

// InspectAutoStartWithin is InspectAutoStart with a budget for the whole
// inspection. Every helper command gets what is left of the budget (at most
// DefaultRunTimeout), and a command that cannot finish is recorded in Problems
// and skipped. The settings window uses a short budget so a slow or stuck
// Windows call can never keep it from drawing.
func InspectAutoStartWithin(budget time.Duration) AutoStartState {
	st := AutoStartState{StartupShortcut: startupShortcutPath()}
	var deadline time.Time
	if budget > 0 {
		deadline = time.Now().Add(budget)
	}
	run := func(exe string, args ...string) ([]byte, error) {
		limit := DefaultRunTimeout
		if !deadline.IsZero() {
			left := time.Until(deadline)
			if left <= 0 {
				return nil, ErrCommandTimeout
			}
			if left < limit {
				limit = left
			}
		}
		return RunTimeout(limit, exe, args...)
	}
	problem := func(format string, args ...any) {
		st.Problems = append(st.Problems, fmt.Sprintf(format, args...))
	}

	if programData := os.Getenv("ProgramData"); programData != "" {
		st.AllUsersShortcut = filepath.Join(programData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", startupShortcutName)
		if _, err := os.Stat(st.AllUsersShortcut); err == nil {
			st.AllUsersShortcutExists = true
		}
	}
	if text, ok := serviceInfoWithin(run); ok {
		st.ServiceRegistered = true
		st.ServiceState = parseServiceState(text)
		if qc, err := run("sc.exe", "qc", ServiceName); err == nil {
			st.ServiceStartMode = parseServiceStartMode(string(qc))
		} else if errors.Is(err, ErrCommandTimeout) {
			problem("サービスの開始方法を読み取れませんでした (sc qc が時間内に終わりません)")
		}
	}
	if st.StartupShortcut != "" {
		if _, err := os.Stat(st.StartupShortcut); err == nil {
			st.StartupShortcutExists = true
		}
	}
	if _, err := run("schtasks.exe", "/Query", "/TN", scheduledTaskName); err == nil {
		st.ScheduledTaskExists = true
	} else if errors.Is(err, ErrCommandTimeout) {
		// The Task Scheduler service is the usual suspect: an unanswered
		// query used to hang the settings window forever.
		problem("スケジュール タスクを確認できませんでした (タスク スケジューラが応答しません)")
	}
	if cmd, ok := queryRunEntryWithin(run, "HKCU"); ok {
		st.RunEntryExists, st.RunEntryScope, st.RunEntry = true, "HKCU", cmd
	} else if cmd, ok := queryRunEntryWithin(run, "HKLM"); ok {
		st.RunEntryExists, st.RunEntryScope, st.RunEntry = true, "HKLM", cmd
	}
	return st
}

// applyScope selects which part of Windows an apply may change.
//
// Switching the autostart is split in two halves because they belong to
// different owners:
//
//	scopeUser    the Run key of the logged-on user and that user's Startup
//	             folder, which a normal user may write without any prompt
//	scopeMachine the Windows service, the machine Run key, the all-users
//	             Startup folder and the scheduled task, which need an
//	             administrator
//
// The management console applies the user half itself and runs only the machine
// half through UAC. That keeps the logon entry inside the profile of the person
// using the console, even when the UAC prompt is answered with another
// administrator's credentials.
type applyScope int

const (
	scopeUser applyScope = 1 << iota
	scopeMachine
	scopeAll = scopeUser | scopeMachine
)

// ApplyAutoStart switches the OS registration to one of the four modes without
// leaving an old service, shortcut or scheduled task behind. It is safe to call
// for every save: each branch removes the other mechanisms first.
//
//	mode "none"                 nothing is registered
//	mode "before_logon"         service with start=auto
//	mode "before_logon_delayed" service with start=delayed-auto
//	mode "after_logon"          per-user startup shortcut with --autostart-delay
//
// Every part needs administrator rights for the service and the machine keys;
// a normal user reaches the same result through ApplyAutoStartUserPart plus an
// elevated helper that runs ApplyAutoStartMachinePart.
func ApplyAutoStart(mode string, delaySeconds int, exePath, root string) (string, error) {
	return applyAutoStart(mode, delaySeconds, exePath, root, scopeAll)
}

// ApplyAutoStartUserPart changes only what the logged-on user owns and needs no
// administrator rights: the HKCU Run value and the per-user Startup folder.
func ApplyAutoStartUserPart(mode string, delaySeconds int, exePath string) (string, error) {
	return applyAutoStart(mode, delaySeconds, exePath, "", scopeUser)
}

// ApplyAutoStartMachinePart changes only what needs an administrator: the
// service, the HKLM Run value, the all-users Startup folder and the scheduled
// task. It is what the elevated helper process runs, so it never starts the
// management console and cannot collide with the one the user has open.
func ApplyAutoStartMachinePart(mode string, delaySeconds int, exePath, root string) (string, error) {
	return applyAutoStart(mode, delaySeconds, exePath, root, scopeMachine)
}

// AutoStartNeedsElevation reports whether switching to mode has to change
// something only an administrator can change. Choosing a service mode always
// does; the logon mode only does while a service, a machine wide Run value, an
// all-users shortcut or an old scheduled task is still registered and has to be
// removed first.
func AutoStartNeedsElevation(mode string) bool {
	return AutoStartNeedsElevationFor(mode, InspectAutoStart())
}

// AutoStartNeedsElevationFor is AutoStartNeedsElevation for a state that was
// already inspected, so a page that shows the state does not query Windows
// twice.
func AutoStartNeedsElevationFor(mode string, st AutoStartState) bool {
	switch mode {
	case "before_logon", "before_logon_delayed":
		return true
	case "none", "after_logon":
		return st.ServiceRegistered ||
			st.AllUsersShortcutExists ||
			st.ScheduledTaskExists ||
			(st.RunEntryExists && strings.EqualFold(st.RunEntryScope, "HKLM"))
	}
	return false
}

func applyAutoStart(mode string, delaySeconds int, exePath, root string, scope applyScope) (string, error) {
	if delaySeconds < 0 {
		delaySeconds = 0
	}
	if delaySeconds > 86400 {
		delaySeconds = 86400
	}
	switch mode {
	case "none", "after_logon", "before_logon", "before_logon_delayed":
	default:
		return "", fmt.Errorf("不明な自動起動モードです: %q", mode)
	}
	var log strings.Builder
	userPart := scope&scopeUser != 0
	machinePart := scope&scopeMachine != 0

	// A process that runs as SYSTEM (the console inside the Windows service)
	// has no profile of its own, so its logon entry belongs in the machine Run
	// key. That is the only case where the user half writes HKLM.
	runRoot := userRunRoot()

	if userPart {
		removeStartupShortcut(userStartupDir(), &log)
		removeRunEntry("HKCU", &log)
		if runRoot == "HKLM" {
			removeRunEntry(runRoot, &log)
		}
	}
	if machinePart {
		removeStartupShortcut(allUsersStartupDir(), &log)
		// Do not delete the value the user half just wrote when both halves use
		// HKLM (the console running inside the service).
		if !(userPart && runRoot == "HKLM") {
			removeRunEntry("HKLM", &log)
		}
		removeScheduledTask(&log)
	}

	switch mode {
	case "none":
		if machinePart {
			if err := removeServiceRegistration(&log); err != nil {
				return strings.TrimSpace(log.String()), err
			}
		}
	case "after_logon":
		// Register the logon entry before the service is removed: removing the
		// service can end this very process (the console usually runs inside
		// it), and the logon start must survive that.
		if userPart {
			if err := createRunEntry(runRoot, exePath, delaySeconds, &log); err != nil {
				return strings.TrimSpace(log.String()), err
			}
		}
		if machinePart {
			if err := removeServiceRegistration(&log); err != nil {
				return strings.TrimSpace(log.String()), err
			}
		}
	case "before_logon", "before_logon_delayed":
		if machinePart {
			if err := ensureServiceRegistration(mode, exePath, root, &log); err != nil {
				return strings.TrimSpace(log.String()), err
			}
		}
	}
	return strings.TrimSpace(log.String()), nil
}

// ensureServiceRegistration installs the service when it is missing and sets
// the start type. An existing registration is reused untouched, because
// reinstalling would stop it, and when this console runs inside that service
// the stop would kill the request that is being answered.
func ensureServiceRegistration(mode, exePath, root string, log *strings.Builder) error {
	if !IsAdmin() {
		return fmt.Errorf("%w: ログオン前の自動起動には管理者権限が必要です", ErrElevationRequired)
	}
	if _, exists := serviceInfo(); exists {
		fmt.Fprintln(log, "既存のサービス GuacWin を使います")
	} else {
		out, err := InstallService(exePath, root)
		log.WriteString(out)
		if err != nil {
			return err
		}
	}
	start := "auto"
	if mode == "before_logon_delayed" {
		start = "delayed-auto"
	}
	out, err := Run("sc.exe", "config", ServiceName, "start=", start)
	log.Write(out)
	if err != nil {
		return fmt.Errorf("サービスの開始タイミングを %s に変更できません: %w", start, err)
	}
	return nil
}

// removeServiceRegistration deletes the service and verifies that the Service
// Control Manager no longer knows it.
func removeServiceRegistration(log *strings.Builder) error {
	if _, ok := serviceInfo(); !ok {
		return nil
	}
	if !IsAdmin() {
		fmt.Fprintln(log, "既存のサービス GuacWin の削除には管理者権限が必要です。")
	}
	out, err := UninstallService()
	log.WriteString(out)
	if err != nil {
		fmt.Fprintf(log, "サービスの削除に失敗しました: %v\n", err)
	}
	if _, still := serviceInfo(); still {
		if !IsAdmin() {
			return fmt.Errorf("%w: サービス GuacWin が残っています。管理者権限で適用し直してください", ErrElevationRequired)
		}
		return errors.New("サービス GuacWin が残っています。管理者として GuacWin を起動し、もう一度保存してください")
	}
	return nil
}

// startupShortcutPath is the per-user Startup folder, which needs no
// administrator rights and is the natural place for "after logon".
func startupShortcutPath() string {
	dir := userStartupDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, startupShortcutName)
}

// userStartupDir is the Startup folder of the logged-on user.
func userStartupDir() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return ""
	}
	return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
}

// allUsersStartupDir is the Startup folder every account runs, which needs an
// administrator to change.
func allUsersStartupDir() string {
	programData := os.Getenv("ProgramData")
	if programData == "" {
		return ""
	}
	return filepath.Join(programData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
}

// removeStartupShortcut deletes the old shortcuts from one Startup folder. An
// empty folder name means the environment did not tell where it is.
func removeStartupShortcut(dir string, log *strings.Builder) {
	if dir == "" {
		return
	}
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

func removeScheduledTask(log *strings.Builder) {
	out, err := Run("schtasks.exe", "/Delete", "/TN", scheduledTaskName, "/F")
	if err == nil {
		fmt.Fprintln(log, "古いタスク GuacWin を削除しました")
		log.WriteString(string(out))
	}
}

// userRunRoot is where a logon entry written by this process belongs. The
// Windows service runs the console as SYSTEM, whose HKCU is not a person's
// profile; writing the machine Run key there starts the tray in every user's
// session instead.
func userRunRoot() string {
	if RunningAsSystem() {
		return "HKLM"
	}
	return "HKCU"
}

// RunningAsSystem reports whether this process is the Windows service, which
// runs as LocalSystem (or one of the other service accounts).
func RunningAsSystem() bool {
	user := strings.ToLower(strings.TrimSpace(os.Getenv("USERNAME")))
	profile := strings.ToLower(os.Getenv("USERPROFILE"))
	return user == "system" || user == "local service" || user == "network service" ||
		strings.Contains(profile, `systemprofile`) || strings.Contains(profile, `serviceprofile`)
}

func runKeyPath(root string) string {
	return root + `\Software\Microsoft\Windows\CurrentVersion\Run`
}

func queryRunEntry(root string) (string, bool) {
	return queryRunEntryWithin(Run, root)
}

// queryRunEntryWithin is queryRunEntry with a caller supplied command runner.
func queryRunEntryWithin(run func(string, ...string) ([]byte, error), root string) (string, bool) {
	out, err := run("reg.exe", "query", runKeyPath(root), "/v", "GuacWin")
	if err != nil {
		return "", false
	}
	return parseRunEntryOutput(string(out))
}

// createRunEntry registers the tray in the Run key with the after-logon delay.
func createRunEntry(root, exePath string, delaySeconds int, log *strings.Builder) error {
	target, args := trayCommand(exePath, delaySeconds)
	command := fmt.Sprintf("\"%s\" %s", target, args)
	out, err := Run("reg.exe", "add", runKeyPath(root), "/v", "GuacWin", "/t", "REG_SZ", "/d", command, "/f")
	log.Write(out)
	if err != nil {
		return fmt.Errorf("スタートアップ (Run\\%s) に登録できません: %w", root, err)
	}
	if _, ok := queryRunEntry(root); !ok {
		return fmt.Errorf("スタートアップ (Run\\%s) の登録を確認できませんでした", root)
	}
	return nil
}

// removeRunEntry deletes the GuacWin value from one hive. A failed HKLM delete
// (no administrator rights) is logged but does not stop the other work.
func removeRunEntry(root string, log *strings.Builder) {
	if _, ok := queryRunEntry(root); !ok {
		return
	}
	out, err := Run("reg.exe", "delete", runKeyPath(root), "/v", "GuacWin", "/f")
	if err == nil {
		fmt.Fprintf(log, "古いスタートアップ (Run\\%s) を削除しました\n", root)
		return
	}
	log.WriteString(string(out))
	fmt.Fprintf(log, "スタートアップ (Run\\%s) を削除できません: %v\n", root, err)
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
