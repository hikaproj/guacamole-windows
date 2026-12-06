package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"guacwin/src/config"
	"guacwin/src/platform"
)

// autoStartUsage is printed for "guacwin autostart" without a command.
const autoStartUsage = `使い方:
  guacwin autostart status [--json]          自動起動の OS 側の状態を表示します
  guacwin autostart apply --mode <mode> [--delay <秒>] [--scope machine|user|all] [--save]
                          [--root DIR] [--result FILE]
                                             自動起動の OS 登録を適用します (--save で設定ファイルにも保存)
  guacwin autostart apply ...                --scope machine は管理者権限で実行します
                                             (管理コンソールが UAC で起動する処理です)

モード:
  none                 自動起動しない
  after_logon          ログオン後 (スタートアップの Run キー)
  before_logon         ログオン前 (Windows サービス / 自動開始)
  before_logon_delayed ログオン前 (Windows サービス / 遅延自動開始)
`

// errHelp marks a request for the usage text.
var errHelp = errors.New("help")

// autoStartApplyOptions is the parsed command line of "guacwin autostart apply".
type autoStartApplyOptions struct {
	mode   string
	delay  int
	root   string
	result string
	scope  string
	// save writes the applied choice into guacwin.json as well. The installer
	// and the settings app use it so the settings page and Windows agree.
	save bool
}

func parseAutoStartApplyArgs(args []string) (autoStartApplyOptions, error) {
	o := autoStartApplyOptions{scope: "machine"}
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
		case "--save":
			o.save = true
		case "--mode":
			o.mode, err = next()
		case "--delay":
			var v string
			if v, err = next(); err == nil {
				n, convErr := strconv.Atoi(v)
				if convErr != nil || n < 0 {
					err = fmt.Errorf("--delay の値が不正です: %s", v)
				} else {
					o.delay = n
				}
			}
		case "--root":
			o.root, err = next()
		case "--result":
			o.result, err = next()
		case "--scope":
			o.scope, err = next()
		case "-h", "--help", "help":
			return o, errHelp
		default:
			err = fmt.Errorf("不明なオプションです: %s", args[i])
		}
		if err != nil {
			return o, err
		}
	}
	switch o.mode {
	case platform.AutoStartNone, platform.AutoStartBeforeLogon,
		platform.AutoStartBeforeLogonDelayed, platform.AutoStartAfterLogon:
	default:
		return o, errors.New("--mode には none / after_logon / before_logon / before_logon_delayed のいずれかを指定してください")
	}
	switch o.scope {
	case "machine", "user", "all":
	default:
		return o, errors.New("--scope には machine / user / all のいずれかを指定してください")
	}
	if o.delay > 86400 {
		return o, errors.New("--delay は 0〜86400 秒で指定してください")
	}
	return o, nil
}

// runAutoStart dispatches "guacwin autostart ...". The apply command exists so
// the management console can hand the part that needs administrator rights to a
// process Windows starts with the UAC prompt; it only touches the autostart
// registration and never starts the console, so it cannot collide with the
// console that asked for it.
func runAutoStart(args []string) int {
	if len(args) == 0 {
		fmt.Print(autoStartUsage)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Print(autoStartUsage)
		return 0
	case "apply":
		return runAutoStartApply(args[1:])
	case "status":
		return runAutoStartStatus(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "不明な autostart コマンドです: %s\n\n%s", args[0], autoStartUsage)
		return 2
	}
}

func runAutoStartApply(args []string) int {
	o, err := parseAutoStartApplyArgs(args)
	if errors.Is(err, errHelp) {
		fmt.Print(autoStartUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "実行ファイルの場所を取得できません: "+err.Error())
		return 1
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	root := o.root
	if root == "" {
		root = strings.TrimSpace(os.Getenv("GUACWIN_ROOT"))
	}
	if root == "" {
		root = config.DefaultRoot(filepath.Dir(exe))
	}
	if abs, aerr := filepath.Abs(root); aerr == nil {
		root = abs
	}
	// The console starts this process hidden and reads the outcome from the
	// result file. Dropping the console keeps a window from flashing up.
	if o.result != "" {
		platform.DetachConsole()
	}

	res := platform.AutoStartApplyResult{
		Mode:          o.mode,
		DelaySeconds:  o.delay,
		Scope:         o.scope,
		Administrator: platform.IsAdmin(),
		System:        platform.RunningAsSystem(),
	}
	var out string
	switch o.scope {
	case "user":
		out, err = platform.ApplyAutoStartUserPart(o.mode, o.delay, exe)
	case "all":
		out, err = platform.ApplyAutoStart(o.mode, o.delay, exe, root)
	default:
		out, err = platform.ApplyAutoStartMachinePart(o.mode, o.delay, exe, root)
	}
	res.Log = out
	res.OK = err == nil
	if err != nil {
		res.Error = err.Error()
	}
	if werr := platform.WriteAutoStartApplyResult(o.result, res); werr != nil {
		fmt.Fprintln(os.Stderr, "結果ファイルを書き出せません: "+werr.Error())
	}

	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) != "" {
			fmt.Println(line)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "エラー: "+err.Error())
		if errors.Is(err, platform.ErrElevationRequired) {
			return 3
		}
		return 1
	}
	if o.save {
		if err := saveAutoStartChoice(root, o.mode, o.delay, filepath.Dir(exe)); err != nil {
			fmt.Fprintln(os.Stderr, "自動起動は OS に反映しましたが、設定ファイルを保存できませんでした: "+err.Error())
			return 1
		}
	}
	fmt.Printf("自動起動を「%s」に設定しました。\n", autoStartModeLabel(o.mode))
	return 0
}

// saveAutoStartChoice writes the mode that was just applied into guacwin.json,
// so the management console and the settings app show the same state Windows
// now has.
func saveAutoStartChoice(root, mode string, delay int, exeDir string) error {
	cfg, err := config.LoadForExe(root, exeDir)
	if err != nil {
		return err
	}
	cfg.AutoStartMode = mode
	cfg.AutoStartDelaySeconds = delay
	cfg.AutoStart = mode != config.AutoStartNone
	if err := cfg.Validate(); err != nil {
		return err
	}
	return cfg.Save()
}

func runAutoStartStatus(args []string) int {
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "--json":
			asJSON = true
		case "-h", "--help", "help":
			fmt.Print(autoStartUsage)
			return 0
		default:
			fmt.Fprintf(os.Stderr, "不明なオプションです: %s\n", arg)
			return 2
		}
	}
	st := platform.InspectAutoStart()
	modes := []string{
		platform.AutoStartNone, platform.AutoStartAfterLogon,
		platform.AutoStartBeforeLogon, platform.AutoStartBeforeLogonDelayed,
	}
	needs := map[string]bool{}
	for _, mode := range modes {
		needs[mode] = platform.AutoStartNeedsElevationFor(mode, st)
	}
	delay, delayKnown := platform.RunEntryDelay(st.RunEntry)
	current := platform.DetectAutoStartMode(st)

	if asJSON {
		payload := map[string]any{
			"supported":              platform.ServiceSupported(),
			"administrator":          platform.IsAdmin(),
			"system":                 platform.RunningAsSystem(),
			"mode":                   current,
			"serviceRegistered":      st.ServiceRegistered,
			"serviceState":           st.ServiceState,
			"serviceStartMode":       st.ServiceStartMode,
			"startupShortcut":        st.StartupShortcut,
			"startupShortcutExists":  st.StartupShortcutExists,
			"allUsersShortcut":       st.AllUsersShortcut,
			"allUsersShortcutExists": st.AllUsersShortcutExists,
			"scheduledTaskExists":    st.ScheduledTaskExists,
			"runEntryExists":         st.RunEntryExists,
			"runEntryScope":          st.RunEntryScope,
			"runEntry":               st.RunEntry,
			"needsElevation":         needs,
		}
		if delayKnown {
			payload["runEntryDelaySeconds"] = delay
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		return 0
	}

	fmt.Println("GuacWin 自動起動の状態")
	fmt.Println("----------------------------------------------------------------")
	fmt.Printf("現在の登録      : %s\n", autoStartModeLabel(current))
	fmt.Printf("Windows サービス: %s\n", registeredLine(st.ServiceRegistered, st.ServiceState))
	fmt.Printf("開始方法        : %s\n", serviceStartModeLabel(st.ServiceStartMode))
	fmt.Printf("スタートアップ  : %s\n", runEntryLine(st))
	fmt.Printf("ショートカット  : %s\n", shortcutLine(st))
	fmt.Printf("スケジュールタスク: %s\n", boolLine(st.ScheduledTaskExists, "GuacWin が残っています", "なし"))
	fmt.Printf("管理者権限      : %s\n", boolLine(platform.IsAdmin(), "あり", "なし"))
	if delayKnown {
		fmt.Printf("ログオン後の遅延: %d 秒\n", delay)
	}
	fmt.Println("----------------------------------------------------------------")
	if needs[platform.AutoStartBeforeLogon] {
		fmt.Println("ログオン前の設定には管理者権限 (UAC) が必要です。")
	}
	return 0
}

// autoStartAppPath finds guacwin-autostart.exe next to the running program.
// The installer puts it beside guacwin.exe; the portable edition and the CI
// artifact folder do the same.
func autoStartAppPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	return platform.FindAutoStartApp(exe)
}

// openAutoStartApp starts the settings window. The program asks for
// administrator rights in its own manifest, so Windows shows the usual UAC
// confirmation and the window then manages the service directly.
func openAutoStartApp(cfg *config.Config) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	root := ""
	if cfg != nil {
		root = cfg.Root
	}
	return platform.OpenAutoStartApp(exe, root)
}

func autoStartModeLabel(mode string) string {
	switch mode {
	case platform.AutoStartNone:
		return "自動起動しない"
	case platform.AutoStartAfterLogon:
		return "ログオン後 (スタートアップ)"
	case platform.AutoStartBeforeLogon:
		return "ログオン前 (Windows サービス)"
	case platform.AutoStartBeforeLogonDelayed:
		return "ログオン前 (Windows サービス / 遅延)"
	case "":
		return "未設定"
	}
	return mode
}

func serviceStartModeLabel(mode string) string {
	switch mode {
	case "auto":
		return "自動"
	case "delayed-auto":
		return "自動 (遅延)"
	case "demand":
		return "手動"
	case "disabled":
		return "無効"
	}
	return "-"
}

func registeredLine(registered bool, state string) string {
	if !registered {
		return "未登録"
	}
	if state == "" {
		return "登録済み (状態不明)"
	}
	return "登録済み (" + state + ")"
}

func runEntryLine(st platform.AutoStartState) string {
	if !st.RunEntryExists {
		return "なし"
	}
	return st.RunEntryScope + ": " + st.RunEntry
}

func shortcutLine(st platform.AutoStartState) string {
	var lines []string
	if st.StartupShortcutExists {
		lines = append(lines, st.StartupShortcut)
	}
	if st.AllUsersShortcutExists {
		lines = append(lines, st.AllUsersShortcut)
	}
	if len(lines) == 0 {
		return "なし"
	}
	return strings.Join(lines, " / ")
}

func boolLine(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}
