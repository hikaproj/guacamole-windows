package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"guacwin/src/config"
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
