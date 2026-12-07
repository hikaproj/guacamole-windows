package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"guacwin/src/config"
	"guacwin/src/platform"
	"guacwin/src/tapdrv"
)

// runNetwork shows or changes how the appliance is attached to the network.
//
// The management console offers the same settings as a form; this command is
// what the installers and scripts use, so a silent install can hand the
// appliance its own LAN address without a browser.
//
//	guacwin network
//	guacwin network nat
//	guacwin network bridged --tap "GuacWin TAP" --ip-mode dhcp
//	guacwin network bridged --tap "GuacWin TAP" --ip-mode static \
//	    --ip 192.168.1.50 --prefix 24 --gateway 192.168.1.1 --dns 192.168.1.1,8.8.8.8
func runNetwork(args []string) int {
	if len(args) > 0 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "install-tap", "install-tap-driver", "tap-install":
			return runInstallTap(args[1:])
		case "tap-adapters", "tap-list", "list-tap":
			return runTapAdapters(args[1:])
		}
	}
	root, asJSON, mode, opts, err := parseNetworkArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(options{root: root})
	if err != nil {
		fatal(err)
		return 1
	}
	changed := mode != ""
	if mode != "" {
		switch strings.ToLower(mode) {
		case config.NetworkNAT:
			cfg.VM.NetworkMode = config.NetworkNAT
		case config.NetworkBridged:
			cfg.VM.NetworkMode = config.NetworkBridged
		default:
			fmt.Fprintln(os.Stderr, "ネットワークモードは nat / bridged のいずれかです: "+mode)
			return 2
		}
	}
	for _, item := range opts {
		switch item.key {
		case "tap":
			cfg.VM.TapAdapter = item.value
		case "mac":
			cfg.VM.MacAddress = item.value
		case "ip-mode":
			cfg.VM.IPMode = strings.ToLower(item.value)
		case "ip":
			cfg.VM.IPAddress = item.value
		case "prefix":
			if n, convErr := strconv.Atoi(item.value); convErr == nil {
				cfg.VM.PrefixLength = n
				cfg.VM.Netmask = ""
			}
		case "netmask":
			cfg.VM.Netmask = item.value
			cfg.VM.PrefixLength = config.PrefixFromNetmask(item.value)
		case "gateway":
			cfg.VM.Gateway = item.value
		case "dns":
			cfg.VM.DNS = item.value
		}
		changed = true
	}
	if changed {
		if err := cfg.Validate(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if err := cfg.Save(); err != nil {
			fatal(err)
			return 1
		}
	}
	if asJSON {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"ok":           true,
			"mode":         cfg.NetworkModeValue(),
			"ipMode":       cfg.IPModeValue(),
			"tapAdapter":   cfg.VM.TapAdapter,
			"ipAddress":    cfg.VM.IPAddress,
			"prefixLength": cfg.VM.PrefixLength,
			"gateway":      cfg.VM.Gateway,
			"dns":          cfg.VM.DNS,
			"macAddress":   cfg.VM.MacAddress,
			"summary":      cfg.NetworkSummary(),
			"saved":        changed,
		})
		return 0
	}
	fmt.Printf("ネットワーク: %s\n", cfg.NetworkSummary())
	fmt.Printf("  TAP アダプター: %s\n", orNone(cfg.VM.TapAdapter))
	if adapters, err := tapdrv.Adapters(); err == nil {
		if len(adapters) == 0 {
			fmt.Println("  検出した TAP  : 見つかりません ('guacwin network install-tap' で公式ドライバを導入できます)")
		} else {
			fmt.Printf("  検出した TAP  : %s\n", tapdrv.Names(adapters))
		}
	} else if !errors.Is(err, tapdrv.ErrUnsupported) {
		fmt.Printf("  検出した TAP  : %v\n", err)
	}
	if cfg.Bridged() && cfg.IPModeValue() == config.IPModeStatic {
		fmt.Printf("  IP: %s/%d ゲートウェイ %s DNS %s\n",
			cfg.VM.IPAddress, cfg.VM.PrefixLength, orNone(cfg.VM.Gateway), orNone(cfg.VM.DNS))
	}
	if changed {
		fmt.Println("保存しました。反映にはスタックの再起動が必要です。")
	}
	return 0
}

type networkOption struct {
	key   string
	value string
}

// runTapAdapters prints the TAP adapters Windows reports. The settings page and
// the installer call it to fill the adapter name instead of asking the person
// to type a connection name they have to look up first.
//
//	guacwin network tap-adapters [--json] [--first]
func runTapAdapters(args []string) int {
	asJSON := false
	first := false
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		case "--first":
			first = true
		case "-h", "--help", "help":
			fmt.Println("使い方: guacwin network tap-adapters [--json] [--first]")
			return 0
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintln(os.Stderr, "不明なオプションです: "+a)
				return 2
			}
		}
	}
	adapters, err := tapdrv.Adapters()
	if err != nil && !errors.Is(err, tapdrv.ErrUnsupported) {
		if asJSON {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": false, "error": err.Error()})
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}
	if asJSON {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"ok":       true,
			"adapters": adapters,
			"names":    tapdrv.Names(adapters),
			"driver":   tapDriverInfo(),
		})
		return 0
	}
	if first {
		if len(adapters) > 0 {
			fmt.Print(adapters[0].Name)
		}
		return 0
	}
	if len(adapters) == 0 {
		fmt.Println("TAP アダプターは見つかりませんでした。'guacwin network install-tap' で公式ドライバを導入できます。")
		return 0
	}
	for _, a := range adapters {
		if a.Description != "" {
			fmt.Printf("%s (%s)\n", a.Name, a.Description)
		} else {
			fmt.Println(a.Name)
		}
	}
	return 0
}

// runInstallTap downloads OpenVPN's signed TAP-Windows installer, verifies its
// SHA-256 and runs it with /S. A normal user gets the UAC prompt; the helper
// process (--apply) does the actual install.
//
//	guacwin network install-tap [--file PATH] [--json]
//	guacwin network install-tap --apply --file PATH [--result FILE] [--root DIR]
func runInstallTap(args []string) int {
	root := ""
	file := ""
	resultPath := ""
	apply := false
	asJSON := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		name := a
		if j := strings.IndexByte(a, '='); j > 0 {
			name = a[:j]
		}
		value := func() (string, bool) {
			if j := strings.IndexByte(a, '='); j > 0 {
				return a[j+1:], true
			}
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			return "", false
		}
		switch name {
		case "--root":
			root, _ = value()
		case "--file":
			file, _ = value()
		case "--result":
			resultPath, _ = value()
		case "--apply":
			apply = true
		case "--json":
			asJSON = true
		case "-h", "--help", "help":
			fmt.Println("使い方: guacwin network install-tap [--file PATH] [--json]")
			fmt.Println("  OpenVPN 公式の TAP-Windows ドライバを取得し、SHA-256 を確認して /S で導入します。")
			fmt.Println("  管理者でない場合は UAC の確認が開きます。")
			return 0
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintln(os.Stderr, "不明なオプションです: "+a)
				return 2
			}
		}
	}
	logf := func(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }
	cfg, err := loadConfig(options{root: root})
	if err != nil {
		fatal(err)
		return 1
	}

	if apply {
		res, instErr := tapdrv.InstallDirect(context.Background(), file, logf)
		if instErr != nil {
			res.OK = false
			res.Error = instErr.Error()
		} else if adapters, listErr := tapdrv.WaitForAdapters(30 * time.Second); len(adapters) > 0 && listErr == nil {
			res.Adapters = adapters
		}
		if werr := tapdrv.WriteResult(resultPath, res); werr != nil {
			logf("結果ファイルを書き込めません: %v", werr)
		}
		if instErr != nil {
			return 1
		}
		return 0
	}

	if strings.TrimSpace(file) == "" {
		dir := filepath.Join(cfg.Abs(cfg.DataDir), "tap")
		logf("OpenVPN 公式の TAP-Windows ドライバ %s を取得しています", tapdrv.DriverVersion)
		file, err = tapdrv.Fetch(context.Background(), dir)
		if err != nil {
			if asJSON {
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				fmt.Fprintln(os.Stderr, err)
			}
			return 1
		}
		logf("取得しました: %s (SHA-256 一致)", file)
	}
	exe, exeErr := os.Executable()
	if exeErr != nil {
		fmt.Fprintln(os.Stderr, exeErr)
		return 1
	}
	res, instErr := tapdrv.InstallElevated(context.Background(), exe, file, cfg.Root, resultPath, logf)
	if instErr != nil {
		if errors.Is(instErr, platform.ErrUACCancelled) {
			instErr = errors.New("UAC がキャンセルされました。TAP ドライバは導入していません")
		}
		if asJSON {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": false, "error": instErr.Error()})
		} else {
			fmt.Fprintln(os.Stderr, instErr)
		}
		return 1
	}
	adapters, _ := tapdrv.Adapters()
	if asJSON {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"ok":       true,
			"adapters": adapters,
			"names":    tapdrv.Names(adapters),
			"driver":   tapDriverInfo(),
			"log":      res.Log,
		})
		return 0
	}
	if len(adapters) == 0 {
		fmt.Println("TAP ドライバは導入されましたが、アダプターがまだ見つかりません。Windows の「ネットワーク接続」で TAP-Windows Adapter を確認してください。")
		return 0
	}
	fmt.Println("TAP アダプター:")
	for _, a := range adapters {
		if a.Description != "" {
			fmt.Printf("  %s (%s)\n", a.Name, a.Description)
		} else {
			fmt.Printf("  %s\n", a.Name)
		}
	}
	fmt.Println("設定画面の TAP アダプター名にこの名前を入力し、保存してください。")
	return 0
}

// tapDriverInfo is the download the installer uses, shown on the page and in
// --json output so a person can verify it independently.
func tapDriverInfo() map[string]any {
	return map[string]any{
		"version":  tapdrv.DriverVersion,
		"url":      tapdrv.DriverURL,
		"sha256":   tapdrv.DriverSHA256,
		"fileName": tapdrv.DriverFileName,
	}
}

func parseNetworkArgs(args []string) (root string, asJSON bool, mode string, opts []networkOption, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		name := a
		if j := strings.IndexByte(a, '='); j > 0 {
			name = a[:j]
		}
		value := func() (string, bool) {
			if j := strings.IndexByte(a, '='); j > 0 {
				return a[j+1:], true
			}
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			err = fmt.Errorf("%s には値が必要です", a)
			return "", false
		}
		switch name {
		case "--root":
			if v, ok := value(); ok {
				root = v
			}
		case "--json":
			asJSON = true
		case "--tap", "--mac", "--ip-mode", "--ip", "--prefix", "--netmask", "--gateway", "--dns":
			v, ok := value()
			if !ok {
				return
			}
			opts = append(opts, networkOption{key: strings.TrimPrefix(name, "--"), value: strings.TrimSpace(v)})
		case "-h", "--help", "help":
			printNetworkUsage()
			os.Exit(0)
		default:
			if strings.HasPrefix(a, "-") {
				err = fmt.Errorf("不明なオプションです: %s", a)
				return
			}
			if mode != "" {
				err = fmt.Errorf("モードは 1 つだけ指定してください: %s", a)
				return
			}
			mode = a
		}
		if err != nil {
			return
		}
	}
	return
}

func printNetworkUsage() {
	fmt.Println("使い方: guacwin network [nat|bridged] [options]")
	fmt.Println("  nat                         標準の QEMU ユーザーモード (既定)")
	fmt.Println("  bridged --tap NAME          アプライアンスに LAN の単独 IP を持たせます")
	fmt.Println("    --ip-mode dhcp|static     IP の取得方法 (既定 dhcp)")
	fmt.Println("    --ip 192.168.1.50         静的 IP")
	fmt.Println("    --prefix 24               プレフィックス長 (または --netmask 255.255.255.0)")
	fmt.Println("    --gateway 192.168.1.1     デフォルトゲートウェイ")
	fmt.Println("    --dns 192.168.1.1,8.8.8.8 DNS")
	fmt.Println("    --mac 52:54:00:12:34:56   任意の MAC アドレス")
	fmt.Println("  --root DIR                  インストール先フォルダー")
	fmt.Println("  --json                      機械可読な出力")
	fmt.Println("変更は次回の起動から反映されます。")
}

// runSSH shows or changes the guest SSH settings. It is what the installers and
// scripts use; the console's settings page edits the same values.
//
//	guacwin ssh
//	guacwin ssh set --password-mode fixed --password 'Example-Pass-1234'
//	guacwin ssh set --password-mode fixed --password '...' --lifetime indefinite --persist on
func runSSH(args []string) int {
	root, asJSON, patch, changed, err := parseSSHArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(options{root: root})
	if err != nil {
		fatal(err)
		return 1
	}
	if changed {
		if patch.passwordMode != "" {
			cfg.SSH.PasswordMode = patch.passwordMode
		}
		if patch.password != "" {
			cfg.SSH.FixedPassword = patch.password
		}
		if patch.clearPassword {
			cfg.SSH.FixedPassword = ""
		}
		if patch.lifetime != nil {
			cfg.SSH.LifetimeMinutes = *patch.lifetime
		}
		if patch.persist != nil {
			cfg.SSH.Persist = *patch.persist
		}
		if cfg.SSH.PasswordMode == config.SSHPasswordFixed && cfg.SSH.FixedPassword == "" {
			fmt.Fprintln(os.Stderr, "固定パスワード方式には --password PW が必要です")
			return 2
		}
		if err := cfg.Validate(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if err := cfg.Save(); err != nil {
			fatal(err)
			return 1
		}
	}
	if asJSON {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"ok":               true,
			"passwordMode":     cfg.SSH.PasswordMode,
			"hasFixedPassword": cfg.SSH.FixedPassword != "",
			"lifetimeMinutes":  cfg.SSH.LifetimeMinutes,
			"indefinite":       cfg.SSH.LifetimeMinutes == 0,
			"persist":          cfg.SSH.Persist,
			"saved":            changed,
		})
		return 0
	}
	fmt.Printf("SSH パスワード方式: %s\n", sshPasswordLabel(cfg.SSH.PasswordMode))
	if cfg.SSH.FixedPassword != "" {
		fmt.Println("  固定パスワード: 保存済み (表示しません)")
	}
	if cfg.SSH.LifetimeMinutes == 0 {
		fmt.Println("有効期限: 無期限")
	} else {
		fmt.Printf("有効期限: %d 分\n", cfg.SSH.LifetimeMinutes)
	}
	fmt.Printf("再起動後も維持: %s\n", onOff(cfg.SSH.Persist))
	if changed {
		fmt.Println("保存しました。反映にはスタックの再起動が必要です。")
	}
	return 0
}

// sshPatch is what the command line asked to change; only the fields that were
// given are applied, so "guacwin ssh" alone just shows the settings.
type sshPatch struct {
	passwordMode  string
	password      string
	clearPassword bool
	lifetime      *int
	persist       *bool
}

func parseSSHArgs(args []string) (root string, asJSON bool, patch sshPatch, changed bool, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		name := a
		if j := strings.IndexByte(a, '='); j > 0 {
			name = a[:j]
		}
		value := func() (string, bool) {
			if j := strings.IndexByte(a, '='); j > 0 {
				return a[j+1:], true
			}
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			err = fmt.Errorf("%s には値が必要です", a)
			return "", false
		}
		switch name {
		case "--root":
			if v, ok := value(); ok {
				root = v
			}
		case "--json":
			asJSON = true
		case "set", "apply":
			// The verb only makes the command read like a sentence.
		case "--password-mode", "--password", "--lifetime", "--persist", "--clear-password":
			v := ""
			if name != "--clear-password" {
				var ok bool
				v, ok = value()
				if !ok {
					return
				}
			}
			changed = true
			switch name {
			case "--password-mode":
				patch.passwordMode = strings.ToLower(strings.TrimSpace(v))
			case "--password":
				patch.password = v
				if patch.passwordMode == "" {
					patch.passwordMode = config.SSHPasswordFixed
				}
			case "--lifetime":
				n := 0
				switch strings.ToLower(strings.TrimSpace(v)) {
				case "indefinite", "unlimited", "never", "0":
					n = 0
				default:
					parsed, convErr := strconv.Atoi(v)
					if convErr != nil {
						err = fmt.Errorf("--lifetime の値が不正です: %s", v)
						return
					}
					n = parsed
				}
				patch.lifetime = &n
			case "--persist":
				on := strings.EqualFold(v, "on") || strings.EqualFold(v, "true") || v == "1"
				patch.persist = &on
			case "--clear-password":
				patch.clearPassword = true
			}
		case "-h", "--help", "help":
			fmt.Println("使い方: guacwin ssh [set] [--password-mode random|fixed] [--password PW | --clear-password] [--lifetime 15|30|60|180|indefinite] [--persist on|off] [--root DIR] [--json]")
			os.Exit(0)
		default:
			if strings.HasPrefix(a, "-") {
				err = fmt.Errorf("不明なオプションです: %s", a)
				return
			}
			err = fmt.Errorf("不明な引数です: %s", a)
			return
		}
	}
	return
}

func sshPasswordLabel(mode string) string {
	if strings.EqualFold(mode, config.SSHPasswordFixed) {
		return "固定パスワード"
	}
	return "ランダムな一時パスワード"
}

func onOff(v bool) string {
	if v {
		return "する"
	}
	return "しない"
}

func orNone(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}
