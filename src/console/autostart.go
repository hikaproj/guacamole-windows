package console

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"guacwin/src/config"
	"guacwin/src/platform"
)

// elevationTimeout bounds how long the console waits for the elevated helper.
// The UAC prompt itself is part of that time: it stays open until the person at
// the keyboard answers it.
const elevationTimeout = 5 * time.Minute

// applyAutoStartMode makes the chosen mode true in Windows.
//
// The user half (the Run value of this account and this user's Startup folder)
// is applied right here, because a normal user may write it without any prompt.
// Only the machine half (service, HKLM Run value, all-users Startup folder,
// scheduled task) is handed to an elevated helper, which is started with the
// UAC prompt through the "runas" verb. The two halves run in that order so a
// dismissed UAC prompt never leaves the user with two logon entries: nothing has
// been registered for this account yet when the helper fails.
func (s *Server) applyAutoStartMode(mode string, delay int, exe string) error {
	if exe == "" {
		return errors.New("実行ファイルの場所を取得できません")
	}
	if platform.IsAdmin() || platform.RunningAsSystem() || !platform.AutoStartNeedsElevation(mode) {
		out, err := platform.ApplyAutoStart(mode, delay, exe, s.cfg.Root)
		s.logAutoStart(out)
		return err
	}
	if err := s.applyAutoStartElevated(mode, delay, exe); err != nil {
		return err
	}
	out, err := platform.ApplyAutoStartUserPart(mode, delay, exe)
	s.logAutoStart(out)
	return err
}

// applyAutoStartElevated runs the machine half through UAC and reports what the
// helper wrote into its result file.
func (s *Server) applyAutoStartElevated(mode string, delay int, exe string) error {
	dir := filepath.Join(s.cfg.Abs(s.cfg.DataDir), "autostart")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("作業フォルダーを作成できません: %w", err)
	}
	resultPath := filepath.Join(dir, fmt.Sprintf("apply-%d.json", time.Now().UnixNano()))
	_ = os.Remove(resultPath)

	args := []string{
		"autostart", "apply",
		"--scope", "machine",
		"--mode", mode,
		"--delay", strconv.Itoa(delay),
		"--root", s.cfg.Root,
		"--result", resultPath,
	}
	s.bus.Addf("[guacwin] 自動起動を管理者権限で適用します (UAC の確認が表示されたら「はい」を押してください)")
	code, runErr := platform.RunElevated(exe, args, elevationTimeout)
	res, readErr := platform.ReadAutoStartApplyResult(resultPath)
	_ = os.Remove(resultPath)
	s.logAutoStart(res.Log)

	if errors.Is(runErr, platform.ErrUACCancelled) {
		s.bus.Addf("[guacwin] UAC がキャンセルされたため、自動起動は OS に反映していません")
		return platform.ErrUACCancelled
	}
	if runErr != nil {
		return runErr
	}
	if readErr == nil && !res.OK {
		if res.Error != "" {
			return errors.New(res.Error)
		}
		return fmt.Errorf("管理者権限の処理が失敗しました (終了コード %d)", code)
	}
	if code != 0 {
		if res.Error != "" {
			return errors.New(res.Error)
		}
		return fmt.Errorf("管理者権限の処理が失敗しました (終了コード %d)", code)
	}
	return nil
}

// logAutoStart mirrors the helper's output into the live log of the console.
func (s *Server) logAutoStart(out string) {
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) != "" {
			s.bus.Addf("[guacwin] 自動起動: %s", strings.TrimSpace(line))
		}
	}
}

// autoStartExecutable is the program the elevated helper and the service
// registration should point at.
//
// The notification area build is started as guacwin-tray.exe; a service entry
// installed from there would tell Windows to run the tray at boot, and an
// elevated process started from it would have to understand the autostart
// command. guacwin.exe next to it is the plain launcher, so it is preferred
// whenever the installation has one.
func autoStartExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	candidate := filepath.Join(filepath.Dir(exe), "guacwin.exe")
	if st, serr := os.Stat(candidate); serr == nil && !st.IsDir() && !strings.EqualFold(candidate, exe) {
		return candidate, nil
	}
	return exe, nil
}

// autoStartStatus describes what Windows currently does and whether the saved
// mode still has to be applied.
type autoStartStatus struct {
	// OSMode is the mode the service, Run value and Startup folder imply.
	OSMode string
	// NeedsApply reports a saved mode the operating system does not have yet,
	// which is exactly when the settings page offers "管理者権限で適用".
	NeedsApply bool
	// NeedsElevation reports that applying it will show the UAC prompt.
	NeedsElevation bool
	// Privileged reports that this process can apply everything itself.
	Privileged bool
}

func inspectAutoStartStatus(cfg *config.Config, st platform.AutoStartState) autoStartStatus {
	osMode := platform.DetectAutoStartMode(st)
	saved := cfg.AutoStartMode
	if saved == "" {
		saved = osMode
	}
	needs := saved != osMode
	if !needs && saved == config.AutoStartAfterLogon {
		// The same mode with another delay is a different registration: check
		// the value that is actually written in the Run entry.
		if delay, ok := platform.RunEntryDelay(st.RunEntry); ok && delay != cfg.AutoStartDelaySeconds {
			needs = true
		}
	}
	if !needs && (saved == config.AutoStartBeforeLogon || saved == config.AutoStartBeforeLogonDelayed) {
		// A service that was disabled or switched to manual start no longer
		// starts Guacamole before anyone logs on.
		if st.ServiceStartMode == "demand" || st.ServiceStartMode == "disabled" {
			needs = true
		}
	}
	return autoStartStatus{
		OSMode:         osMode,
		NeedsApply:     needs,
		NeedsElevation: needs && platform.AutoStartNeedsElevationFor(saved, st),
		Privileged:     platform.IsAdmin() || platform.RunningAsSystem(),
	}
}

// autoStartAppAvailable reports whether the settings program is installed next
// to the launcher, so the page only offers a button that can work.
func autoStartAppAvailable() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	_, err = platform.FindAutoStartApp(exe)
	return err == nil
}

// handleOpenAutoStartApp opens guacwin-autostart.exe, the dedicated desktop
// window for the Windows service and the automatic start. Windows shows the UAC
// confirmation because the program asks for administrator rights in its
// manifest; answering it is all that is needed.
func (s *Server) handleOpenAutoStartApp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		redirect(w, r, "/settings", "実行ファイルの場所を取得できません: "+err.Error(), true)
		return
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	if err := platform.OpenAutoStartApp(exe, s.cfg.Root); err != nil {
		if errors.Is(err, platform.ErrUACCancelled) {
			redirect(w, r, "/settings", "UAC がキャンセルされました。設定アプリは開いていません", true)
			return
		}
		redirect(w, r, "/settings", "GuacWin 自動起動設定を開けませんでした: "+err.Error(), true)
		return
	}
	s.bus.Addf("[guacwin] GuacWin 自動起動設定を開きました")
	redirect(w, r, "/settings", "GuacWin 自動起動設定を開きました。UAC の確認が表示されたら「はい」を押してください", false)
}

// autoStartModeName is the Japanese label the settings page shows.
func autoStartModeName(mode string) string {
	switch mode {
	case config.AutoStartNone:
		return "自動起動しない"
	case config.AutoStartAfterLogon:
		return "ログオン後 (スタートアップ)"
	case config.AutoStartBeforeLogon:
		return "ログオン前 (Windows サービス)"
	case config.AutoStartBeforeLogonDelayed:
		return "ログオン前 (Windows サービス / 遅延)"
	case "":
		return "未設定"
	}
	return mode
}
