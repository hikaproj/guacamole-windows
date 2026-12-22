// Package gui implements the small desktop program that manages GuacWin's
// Windows service and its automatic start ("guacwin-autostart.exe").
//
// The window itself is built directly on the Win32 API from pure Go (no cgo, no
// external DLL, nothing to install), because it has to work on a minimal or
// embedded Windows where a toolkit could be missing. Everything that does not
// touch a window lives in this file so it can be tested on any platform.
package gui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"guacwin/src/config"
	"guacwin/src/platform"
)

// Options is the command line of guacwin-autostart.exe.
type Options struct {
	// Root is the installation folder (the folder above config\guacwin.json).
	Root string
	// ConfigPath is an explicit path to guacwin.json, or to the installation
	// folder. Either --root or --config may be given.
	ConfigPath string
}

// ParseArgs reads --root and --config. Unknown arguments are reported so a typo
// does not silently manage the wrong installation.
func ParseArgs(args []string) (Options, error) {
	o := Options{}
	for i := 0; i < len(args); i++ {
		name, value, hasValue := strings.Cut(args[i], "=")
		next := func() (string, error) {
			if hasValue {
				return value, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s には値が必要です", name)
			}
			i++
			return args[i], nil
		}
		var err error
		switch name {
		case "--root":
			o.Root, err = next()
		case "--config":
			o.ConfigPath, err = next()
		case "-h", "--help", "/?", "help":
			return o, ErrHelp
		default:
			err = fmt.Errorf("不明なオプションです: %s", args[i])
		}
		if err != nil {
			return o, err
		}
	}
	return o, nil
}

// ErrHelp asks the caller to print the usage text.
var ErrHelp = errors.New("help")

// Usage is the text shown for --help.
const Usage = `GuacWin 自動起動設定

使い方:
  guacwin-autostart.exe [--root DIR] [--config FILE]

  --root DIR     インストール先フォルダー (config\guacwin.json の親)
  --config FILE  guacwin.json のパス、またはインストール先フォルダー

このアプリは管理者権限で起動します (UAC)。Windows サービス GuacWin の登録・
開始・停止・解除と、ログオン前後の自動起動をまとめて設定できます。
`

// ResolveRoot turns the options into the installation folder, using the same
// rules as the launcher: an explicit --root wins, --config may name either the
// settings file or its folder, and otherwise the folder next to the executable
// (or its markers) decides.
func ResolveRoot(o Options, exePath string) (string, error) {
	exeDir := ""
	if exePath != "" {
		exeDir = filepath.Dir(exePath)
	}
	root := strings.TrimSpace(o.Root)
	if root == "" {
		root = strings.TrimSpace(os.Getenv("GUACWIN_ROOT"))
	}
	if root == "" && o.ConfigPath != "" {
		p := filepath.Clean(o.ConfigPath)
		if strings.EqualFold(filepath.Ext(p), ".json") {
			// <root>\config\guacwin.json
			root = filepath.Dir(filepath.Dir(p))
		} else {
			root = p
		}
	}
	if root == "" {
		root = config.DefaultRoot(exeDir)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return abs, nil
}

// LoadConfig loads the settings document for the resolved root.
func LoadConfig(root, exePath string) (*config.Config, error) {
	exeDir := ""
	if exePath != "" {
		exeDir = filepath.Dir(exePath)
	}
	return config.LoadForExe(root, exeDir)
}

// LoadConfigTolerant loads the settings even when a saved value does not pass
// validation, returning the problems instead of failing. The window can then
// open and the wrong value can be corrected in it.
func LoadConfigTolerant(root, exePath string) (*config.Config, []string, error) {
	exeDir := ""
	if exePath != "" {
		exeDir = filepath.Dir(exePath)
	}
	return config.LoadTolerantForExe(root, exeDir)
}

// QuarantineBrokenConfig moves a settings file that cannot be parsed out of the
// way, so the window can start with defaults instead of refusing forever. It
// returns the name the broken file was kept under.
//
// Nothing is deleted: the original bytes stay in the same folder with a
// timestamp, and the repair is reported in the window's log.
func QuarantineBrokenConfig(root string, now time.Time) (string, error) {
	path := config.FilePath(root)
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	backup := path + ".broken-" + now.Format("20060102-150405")
	if err := os.Rename(path, backup); err != nil {
		return "", fmt.Errorf("壊れた設定ファイルを退避できません (%s): %w", path, err)
	}
	return backup, nil
}

// ModeIDs lists the four modes in the order the radio buttons show them.
var modes = []string{
	config.AutoStartNone,
	config.AutoStartBeforeLogon,
	config.AutoStartBeforeLogonDelayed,
	config.AutoStartAfterLogon,
}

// ModeAt returns the mode of the radio button at index i.
func ModeAt(i int) string {
	if i < 0 || i >= len(modes) {
		return config.AutoStartNone
	}
	return modes[i]
}

// ModeIndex returns the radio button index for a stored mode. An empty or
// unknown mode falls back to the first button (no automatic start).
func ModeIndex(mode string) int {
	for i, m := range modes {
		if m == mode {
			return i
		}
	}
	return 0
}

// ModeNeedsService reports whether a mode starts GuacWin before anyone logs on.
func ModeNeedsService(mode string) bool {
	return mode == config.AutoStartBeforeLogon || mode == config.AutoStartBeforeLogonDelayed
}

// ModeLabel is the Japanese label used in the window and the log.
func ModeLabel(mode string) string {
	switch mode {
	case config.AutoStartNone:
		return "自動起動しない"
	case config.AutoStartBeforeLogon:
		return "ログオン前 (Windows サービス / 自動)"
	case config.AutoStartBeforeLogonDelayed:
		return "ログオン前 (Windows サービス / 遅延自動)"
	case config.AutoStartAfterLogon:
		return "ログオン後 (スタートアップ)"
	case "":
		return "未設定"
	}
	return mode
}

// DelayPresets are the delays offered in the drop-down list; the box stays
// editable so any number of seconds can be typed instead.
func DelayPresets() []string { return []string{"0", "15", "30", "60", "120"} }

// ParseDelay validates the delay typed in the window.
func ParseDelay(text string) (int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("遅延時間は数字で入力してください: %q", text)
	}
	if n < 0 || n > 86400 {
		return 0, fmt.Errorf("遅延時間は 0〜86400 秒の範囲で入力してください: %d", n)
	}
	return n, nil
}

// ServiceStateLabel translates the state word of "sc query" into Japanese.
func ServiceStateLabel(state string) string {
	switch strings.ToUpper(strings.TrimSpace(state)) {
	case "RUNNING":
		return "実行中"
	case "STOPPED":
		return "停止中"
	case "START_PENDING":
		return "開始中"
	case "STOP_PENDING":
		return "停止処理中"
	case "PAUSED":
		return "一時停止"
	case "PAUSE_PENDING":
		return "一時停止処理中"
	case "CONTINUE_PENDING":
		return "再開処理中"
	case "":
		return "不明"
	}
	return state
}

// ServiceStartModeLabel translates the start type reported by "sc qc".
func ServiceStartModeLabel(mode string) string {
	switch mode {
	case "auto":
		return "自動"
	case "delayed-auto":
		return "自動 (遅延)"
	case "demand":
		return "手動"
	case "disabled":
		return "無効"
	case "":
		return "-"
	}
	return mode
}

// FormatStatus renders the "現在の状態" box: the service, its start type, the
// automatic start Windows currently has, and the files in use.
func FormatStatus(cfg *config.Config, exePath string, st platform.AutoStartState) string {
	var b strings.Builder
	service := "未登録"
	if st.ServiceRegistered {
		service = "登録済み"
	}
	line := func(label, value string) {
		b.WriteString(padLabel(label))
		b.WriteString(": ")
		b.WriteString(value)
		b.WriteString("\r\n")
	}
	line("サービス", service)
	if st.ServiceRegistered {
		line("サービスの状態", ServiceStateLabel(st.ServiceState))
		line("開始方法", ServiceStartModeLabel(st.ServiceStartMode))
	} else {
		line("サービスの状態", "-")
		line("開始方法", "-")
	}
	osMode := platform.DetectAutoStartMode(st)
	line("自動起動 (OS)", ModeLabel(osMode))
	saved := cfg.AutoStartMode
	if saved == "" {
		saved = osMode
	}
	agrees := saved == osMode
	if agrees && saved == config.AutoStartAfterLogon {
		if delay, ok := platform.RunEntryDelay(st.RunEntry); ok {
			agrees = delay == cfg.AutoStartDelaySeconds
		}
	}
	if agrees {
		line("設定との一致", "一致")
	} else {
		line("設定との一致", "不一致 (「適用して保存」で反映)")
	}
	line("設定ファイル", config.FilePath(cfg.Root))
	line("実行ファイル", exePath)
	admin := "なし"
	if platform.IsAdmin() {
		admin = "あり"
	}
	line("管理者権限", admin)
	for i, problem := range st.Problems {
		label := "読み取りの注意"
		if i > 0 {
			label = ""
		}
		line(label, problem)
	}
	return strings.TrimRight(b.String(), "\r\n")
}

// padLabel pads a Japanese label with spaces so the colons line up.
func padLabel(s string) string {
	width := 0
	for _, r := range s {
		if isWideRune(r) {
			width += 2
		} else {
			width++
		}
	}
	const target = 15
	if width >= target {
		return s
	}
	return s + strings.Repeat(" ", target-width)
}

func isWideRune(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115F,
		r >= 0x2E80 && r <= 0xA4CF,
		r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE30 && r <= 0xFE6F,
		r >= 0xFF00 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6:
		return true
	}
	return false
}

// LauncherPath is the executable the service and the logon entry should start:
// guacwin.exe next to this program when it exists. Pointing a service at
// guacwin-autostart.exe would show the settings window at every boot.
func LauncherPath(exePath string) string {
	dir := filepath.Dir(exePath)
	candidate := filepath.Join(dir, "guacwin.exe")
	if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
		return candidate
	}
	return exePath
}
