// Package app wires the command line interface, the management console, the
// supervisor and the platform helpers together.
//
// Modes:
//
//	guacwin console   local web console (default) and optional auto start
//	guacwin tray      notification area icon next to the console
//	guacwin start     start the stack in the foreground
//	guacwin stop      stop the stack
//	guacwin status    print the state (human readable or --json)
//	guacwin open      open the Guacamole client in the browser
//	guacwin setup     create configuration files and CATALINA_BASE
//	guacwin vm        prepare the guacd appliance
//	guacwin doctor    check the local environment
//	guacwin firewall  add/remove the Windows Firewall rule
//	guacwin service   install/uninstall/start/stop the Windows service
//	guacwin autostart apply/status the autostart registration in Windows
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"guacwin/src/config"
	"guacwin/src/console"
	"guacwin/src/consoleclient"
	"guacwin/src/guacxml"
	"guacwin/src/logbus"
	"guacwin/src/platform"
	"guacwin/src/supervisor"
	"guacwin/src/tapdrv"
	"guacwin/src/tomcat"
	"guacwin/src/version"
	"guacwin/src/vm"
)

// usage is printed for -h and for unknown commands.
const usage = `GuacWin - Windows ネイティブ Apache Guacamole ランナー

使い方:
  guacwin [console] [options]   管理コンソールを起動します (既定)
  guacwin tray                  通知領域のアイコンとして常駐します
  guacwin start [--wait]        スタックを起動します (前面で実行)
  guacwin stop                  スタックを停止します
  guacwin status [--json]       状態を表示します
  guacwin open                  Guacamole をブラウザで開きます
  guacwin setup                 設定ファイルと CATALINA_BASE を作成します
  guacwin vm prepare [--force]  guacd アプライアンスを取得・作成します
  guacwin doctor                環境を点検します
  guacwin firewall add|remove   Windows ファイアウォール規則を操作します
  guacwin firewall console-add|console-remove
                                管理コンソールのポートの規則を操作します
  guacwin console-bind [MODE]   管理コンソールの公開範囲を表示・変更します
  guacwin network [nat|bridged] guacd アプライアンスのネットワークを表示・変更します
  guacwin network install-tap  TAP-Windows ドライバ (公式) を導入します
  guacwin network tap-adapters  TAP アダプターを検出します
  guacwin ssh [set] [options]   QEMU 内 SSH のパスワード方式・有効期限を表示・変更します
  guacwin service <command>     Windows サービスを操作します
  guacwin autostart <command>   自動起動の OS 登録を確認・適用します
  guacwin version               バージョンを表示します

共通オプション:
  --root DIR        インストール先フォルダーを明示します
  --port N          管理コンソールのポート (既定 38180)
  --console-bind MODE
                    管理コンソールの公開範囲: loopback (127.0.0.1 のみ) /
                    loopback_proxy (127.0.0.1 + ローカルのリバースプロキシ許可) /
                    all (0.0.0.0)。保存され、次回の起動から反映されます
  --no-browser      ブラウザを自動で開きません
  --no-autostart    コンソール起動時にスタックを自動起動しません
  --json            機械可読な出力 (status)
`

// Main is the entry point shared by guacwin.exe and guacwin-tray.exe.
func Main(args []string) int {
	if len(args) == 0 {
		return runConsole(nil)
	}
	// A leading option means "console with these options".
	if strings.HasPrefix(args[0], "-") && args[0] != "-h" && args[0] != "--help" &&
		args[0] != "--version" && args[0] != "-v" && args[0] != "/?" {
		return runConsole(args)
	}
	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help", "help", "/?":
		fmt.Print(usage)
		return 0
	case "version", "--version", "-v":
		fmt.Printf("GuacWin %s (build %s)\n", version.Version, version.Commit)
		return 0
	case "console", "serve", "ui":
		return runConsole(rest)
	case "tray":
		return runTray(rest)
	case "start":
		return runStart(rest)
	case "stop":
		return runStop(rest)
	case "restart":
		return runRestart(rest)
	case "status":
		return runStatus(rest)
	case "open":
		return runOpen(rest)
	case "setup":
		return runSetup(rest)
	case "vm":
		return runVM(rest)
	case "doctor":
		return runDoctor(rest)
	case "firewall":
		return runFirewall(rest)
	case "network", "net":
		return runNetwork(rest)
	case "ssh":
		return runSSH(rest)
	case "console-bind", "console_bind", "consolebind":
		return runConsoleBind(rest)
	case "service":
		return runService(rest)
	case "autostart":
		return runAutoStart(rest)
	case "service-run":
		return runServiceHost(rest)
	default:
		fmt.Fprintf(os.Stderr, "不明なコマンドです: %s\n\n%s", cmd, usage)
		return 2
	}
}

// ---------------------------------------------------------------- options

type options struct {
	root        string
	port        int
	noBrowser   bool
	noAutostart bool
	json        bool
	wait        bool
	force       bool
	quiet       bool
	// consoleBind is --console-bind: it changes the management console bind
	// mode and is saved with the configuration.
	consoleBind string
	// autostartDelay is set by the startup shortcut ("--autostart-delay N")
	// for the after-logon mode; 0 means "use guacwin.json", -1 means unset.
	autostartDelay int
	extra          []string
}

func parseOptions(args []string) (options, error) {
	o := options{autostartDelay: -1}
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s には値が必要です", a)
			}
			i++
			return args[i], nil
		}
		switch {
		case a == "--root":
			v, err := next()
			if err != nil {
				return o, err
			}
			o.root = v
		case strings.HasPrefix(a, "--root="):
			o.root = strings.TrimPrefix(a, "--root=")
		case a == "--port":
			v, err := next()
			if err != nil {
				return o, err
			}
			n, err := strconv.Atoi(v)
			if err != nil {
				return o, fmt.Errorf("--port の値が不正です: %s", v)
			}
			o.port = n
		case a == "--console-bind" || a == "--console-bind-mode":
			v, err := next()
			if err != nil {
				return o, err
			}
			o.consoleBind = v
		case strings.HasPrefix(a, "--console-bind="):
			o.consoleBind = strings.TrimPrefix(a, "--console-bind=")
		case strings.HasPrefix(a, "--console-bind-mode="):
			o.consoleBind = strings.TrimPrefix(a, "--console-bind-mode=")
		case a == "--no-browser":
			o.noBrowser = true
		case a == "--no-autostart":
			o.noAutostart = true
		case a == "--json":
			o.json = true
		case a == "--wait":
			o.wait = true
		case a == "--force":
			o.force = true
		case a == "--quiet" || a == "-q":
			o.quiet = true
		case a == "--autostart-delay":
			v, err := next()
			if err != nil {
				return o, err
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return o, fmt.Errorf("--autostart-delay の値が不正です: %s", v)
			}
			o.autostartDelay = n
		case strings.HasPrefix(a, "--autostart-delay="):
			v := strings.TrimPrefix(a, "--autostart-delay=")
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return o, fmt.Errorf("--autostart-delay の値が不正です: %s", v)
			}
			o.autostartDelay = n
		case a == "-h" || a == "--help":
			o.extra = append(o.extra, "help")
		default:
			o.extra = append(o.extra, a)
		}
	}
	return o, nil
}

// exeDir is the folder that holds the running executable.
func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		wd, _ := os.Getwd()
		return wd
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe)
}

// loadConfig resolves the root and loads guacwin.json.
func loadConfig(o options) (*config.Config, error) {
	root := o.root
	if root == "" {
		root = strings.TrimSpace(os.Getenv("GUACWIN_ROOT"))
	}
	if root == "" {
		root = config.DefaultRoot(exeDir())
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	cfg, err := config.LoadForExe(abs, exeDir())
	if err != nil {
		return nil, err
	}
	if o.consoleBind != "" {
		if err := cfg.SetConsoleBindMode(o.consoleBind); err != nil {
			return nil, err
		}
	}
	// Persist the resolved runtime location so a later start from the tray or
	// the service finds the same files even without the executable's folder.
	if err := cfg.Save(); err != nil {
		return nil, err
	}
	if o.port > 0 {
		cfg.ConsolePort = o.port
	}
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ---------------------------------------------------------------- console

// runtimeApp bundles the objects every long running mode needs.
type runtimeApp struct {
	cfg  *config.Config
	bus  *logbus.Bus
	sup  *supervisor.Supervisor
	srv  *console.Server
	log  *logbus.FileSink
	opts []console.Option
}

func newRuntime(cfg *config.Config, opts ...console.Option) (*runtimeApp, error) {
	bus := logbus.New(logbus.DefaultCapacity)
	sup := supervisor.New(cfg, bus)
	srv, err := console.New(cfg, sup, bus, opts...)
	if err != nil {
		return nil, err
	}
	app := &runtimeApp{cfg: cfg, bus: bus, sup: sup, srv: srv, opts: opts}
	// Keep a file copy of the log. A service has no console window, so this is
	// the only place its startup failures are visible afterwards.
	if sink, err := logbus.MirrorFile(bus, cfg.LogPath("guacwin.log"), logbus.DefaultMaxBytes); err == nil {
		app.log = sink
	}
	return app, nil
}

// Close releases the objects that are not supervised processes.
func (a *runtimeApp) Close() {
	if a != nil && a.log != nil {
		a.log.Close()
	}
}

// errServiceConsoleDown means the Windows service runs but its management
// console does not answer on the configured port. Starting a second stack would
// fight the service for Tomcat's ports, so the desktop start reports it instead.
var errServiceConsoleDown = errors.New("Windows サービスは動作していますが、管理コンソールが応答しません")

// runningConsole returns the GuacWin console that already answers on the
// configured port, or nil. A non-nil error with a nil result means the port is
// held by another program (or by a service whose console is not reachable).
func runningConsole(cfg *config.Config) (*consoleclient.Info, error) {
	if info, err := consoleclient.Probe(cfg.ConsoleAddress(), 2*time.Second); err == nil {
		return info, nil
	}
	// The service may be starting right now (at boot, or right after an
	// upgrade). Wait for its console before deciding to open a second stack:
	// two stacks against the same ports is exactly the state where Guacamole
	// works but the console shows nothing useful.
	if platform.ServiceRunning() {
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			time.Sleep(500 * time.Millisecond)
			if info, err := consoleclient.Probe(cfg.ConsoleAddress(), 2*time.Second); err == nil {
				return info, nil
			}
		}
		if !consoleclient.PortInUse(cfg.ConsoleAddress(), 700*time.Millisecond) {
			return nil, errServiceConsoleDown
		}
	}
	if consoleclient.PortInUse(cfg.ConsoleAddress(), 700*time.Millisecond) {
		return nil, consoleclient.ErrNotGuacWin
	}
	return nil, nil
}

// attachConsole uses the console that already runs (normally the one inside
// the Windows service) instead of opening a second one.
func attachConsole(cfg *config.Config, info *consoleclient.Info, o options) int {
	source := "GuacWin"
	if info.Service {
		source = "Windows サービスの GuacWin"
	}
	fmt.Fprintln(os.Stderr, source+" の管理コンソールが既に起動しています。")
	fmt.Fprintln(os.Stderr, "  管理コンソール: "+cfg.ConsoleURL())
	if info.Version != "" && info.Version != version.Version {
		fmt.Fprintln(os.Stderr, "  バージョン: "+info.Version+" (この実行ファイルは "+version.Version+")")
	}
	if cfg.OpenBrowser && !o.noBrowser {
		_ = platform.OpenBrowser(cfg.ConsoleURL())
	}
	return 0
}

// Serve runs the console until ctx is cancelled.
func (a *runtimeApp) Serve(ctx context.Context) error {
	errc := make(chan error, 1)
	go func() { errc <- a.srv.ListenAndServe() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.srv.Shutdown(shutdownCtx)
		return nil
	}
}

func runConsole(args []string) int {
	o, err := parseOptions(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if len(o.extra) > 0 && o.extra[0] == "help" {
		fmt.Print(usage)
		return 0
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}

	// One console per machine: a second one would start a second QEMU and a
	// second Tomcat against the same ports, which is how an orphan QEMU used to
	// appear. If the console of the Windows service (or of another start)
	// already answers, use it instead of starting a stack of our own.
	if info, probeErr := runningConsole(cfg); info != nil {
		return attachConsole(cfg, info, o)
	} else if errors.Is(probeErr, errServiceConsoleDown) {
		fmt.Fprintln(os.Stderr, "Windows サービス GuacWin は動作していますが、管理コンソールが応答しません。")
		fmt.Fprintln(os.Stderr, "  ログ: "+cfg.LogPath("guacwin.log"))
		fmt.Fprintln(os.Stderr, "  管理コンソールのポート ("+cfg.ConsoleAddress()+") が他のプログラムに使われていないか確認し、")
		fmt.Fprintln(os.Stderr, "  Windows サービスを再起動してください。")
		return 1
	} else if probeErr != nil {
		fmt.Fprintln(os.Stderr, "管理コンソールのポートは別のプログラムが使用しています。")
		fmt.Fprintln(os.Stderr, "  アドレス: "+cfg.ConsoleAddress())
		fmt.Fprintln(os.Stderr, "  設定の「管理コンソールのポート」を変更してください。")
		return 1
	}

	app, err := newRuntime(cfg)
	if err != nil {
		fatal(err)
		return 1
	}
	defer app.Close()

	ctx, cancel := signalContext()
	defer cancel()

	if !o.noAutostart && cfg.AutoStart {
		if err := app.sup.Start(); err != nil {
			app.bus.Addf("[guacwin] 自動起動を開始できませんでした: %v", err)
		}
	}

	app.bus.Addf("[guacwin] GuacWin %s を開始しました", version.Version)
	app.bus.Addf("[guacwin] 管理コンソール: %s", cfg.ConsoleURL())
	app.bus.Addf("[guacwin] Guacamole: %s", cfg.GuacamoleURL())
	if !o.quiet {
		banner(cfg, app)
		// Mirror the log to the console so a start failure (missing runtime,
		// template error, ...) is visible without opening the browser.
		go func() {
			ch, cancelSub := app.bus.Subscribe()
			defer cancelSub()
			for line := range ch {
				fmt.Println(line.Text)
			}
		}()
	}
	if cfg.OpenBrowser && !o.noBrowser {
		go func() {
			time.Sleep(600 * time.Millisecond)
			if err := platform.OpenBrowser(cfg.ConsoleURL()); err != nil {
				app.bus.Addf("[guacwin] ブラウザを自動で開けませんでした: %v", err)
			}
		}()
	}

	err = app.Serve(ctx)
	app.sup.StopSync(25 * time.Second)
	if err != nil && !errors.Is(err, context.Canceled) {
		app.bus.Addf("[guacwin] 終了: %v", err)
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func banner(cfg *config.Config, app *runtimeApp) {
	fmt.Println()
	fmt.Println("  GuacWin " + version.Version + " - " + version.Tagline)
	fmt.Println("  ----------------------------------------------------------------")
	fmt.Println("  管理コンソール : " + cfg.ConsoleURL())
	fmt.Println("  Guacamole      : " + cfg.GuacamoleURL())
	fmt.Println("  guacd          : " + cfg.GuacdAddress())
	fmt.Println("  データ         : " + cfg.Abs(cfg.DataDir))
	fmt.Println("  停止するには Ctrl+C を押してください。")
	fmt.Println()
}

// ---------------------------------------------------------------- start/stop

func runStart(args []string) int {
	o, err := parseOptions(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}
	app, err := newRuntime(cfg)
	if err != nil {
		fatal(err)
		return 1
	}
	defer app.Close()
	ctx, cancel := signalContext()
	defer cancel()

	app.bus.Subscribe()
	ch, cancelSub := app.bus.Subscribe()
	go func() {
		for line := range ch {
			fmt.Println(line.Text)
		}
	}()
	defer cancelSub()

	if err := app.sup.Start(); err != nil {
		fatal(err)
		return 1
	}
	st := app.sup.WaitReady(10 * time.Minute)
	if st.State != supervisor.Running {
		fmt.Fprintf(os.Stderr, "起動に失敗しました: %s\n", st.LastError)
		app.sup.StopSync(20 * time.Second)
		return 1
	}
	fmt.Println("起動しました: " + cfg.GuacamoleURL())
	if !o.wait {
		return 0
	}
	fmt.Println("停止するには Ctrl+C を押してください。")
	<-ctx.Done()
	app.sup.StopSync(25 * time.Second)
	return 0
}

func runStop(args []string) int {
	o, err := parseOptions(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}
	app, err := newRuntime(cfg)
	if err != nil {
		fatal(err)
		return 1
	}
	defer app.Close()
	if err := app.sup.Stop(); err != nil && !errors.Is(err, supervisor.ErrBusy) {
		fatal(err)
		return 1
	}
	app.sup.WaitReady(60 * time.Second)
	fmt.Println("停止しました。")
	return 0
}

func runRestart(args []string) int {
	if code := runStop(args); code != 0 {
		return code
	}
	return runStart(args)
}

func runStatus(args []string) int {
	o, err := parseOptions(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}
	// A running console owns the stack; ask it for its state so the command
	// shows the same live address as the dashboard instead of a fresh, stopped
	// supervisor.
	if info, probeErr := runningConsole(cfg); probeErr == nil && info != nil {
		printStatusDocument(cfg, info, o.json)
		return 0
	}
	app, err := newRuntime(cfg)
	if err != nil {
		fatal(err)
		return 1
	}
	defer app.Close()
	st := app.sup.Status()
	if o.json {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(st)
	} else {
		fmt.Printf("状態            : %s\n", st.State)
		fmt.Printf("guacd           : %s (%s)\n", st.Guacd.State, st.Guacd.Detail)
		fmt.Printf("Tomcat          : %s (%s)\n", st.Tomcat.State, st.Tomcat.Detail)
		fmt.Printf("Guacamole       : %s\n", st.GuacamoleURL)
		fmt.Printf("管理コンソール  : %s\n", st.ConsoleURL)
		printNetworkStatus(cfg.NetworkModeValue(), st.GuacdAddr, app.sup.SSHEndpointString(), st.GuestAddress,
			st.Network.Address, st.Network.Prefix, st.Network.Gateway, st.Network.DNS)
		fmt.Printf("アプライアンス  : %v\n", st.ApplianceReady)
		fmt.Printf("実行環境        : %v\n", st.RuntimeReady)
		if st.LastError != "" {
			fmt.Printf("最後のエラー    : %s\n", st.LastError)
		}
	}
	switch st.State {
	case supervisor.Running:
		return 0
	case supervisor.Stopped:
		return 0
	default:
		return 1
	}
}

// printStatusDocument prints the answer of a running console.
func printStatusDocument(cfg *config.Config, info *consoleclient.Info, asJSON bool) {
	if asJSON {
		if len(info.Raw) > 0 {
			var pretty bytes.Buffer
			if err := json.Indent(&pretty, info.Raw, "", "  "); err == nil {
				fmt.Println(pretty.String())
				return
			}
			fmt.Println(string(info.Raw))
			return
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(info)
		return
	}
	fmt.Printf("状態            : %s\n", info.State)
	fmt.Printf("Guacamole       : %s\n", info.GuacamoleURL)
	fmt.Printf("管理コンソール  : %s\n", info.ConsoleURL)
	printNetworkStatus(info.NetworkMode, info.GuacdAddr, info.SSHEndpoint, info.GuestAddress,
		info.Network.Address, info.Network.Prefix, info.Network.Gateway, info.Network.DNS)
	if info.LastError != "" {
		fmt.Printf("最後のエラー    : %s\n", info.LastError)
	}
}

// printNetworkStatus renders the network part of status. address is the
// appliance's own report; fallback is what the configuration expects, shown
// only while the guest has not answered yet.
func printNetworkStatus(networkMode, guacdAddr, sshEndpoint, fallback, address string, prefix int, gateway string, dns []string) {
	fmt.Printf("ネットワーク    : %s\n", networkModeLabel(networkMode))
	if address != "" {
		live := address
		if prefix > 0 {
			live = fmt.Sprintf("%s/%d", address, prefix)
		}
		fmt.Printf("現在の VM IP    : %s (ゲートウェイ %s / DNS %s)\n", live, orNone(gateway), orNone(strings.Join(dns, ", ")))
	} else if fallback != "" {
		fmt.Printf("現在の VM IP    : 取得中... (設定値 %s)\n", fallback)
	} else {
		fmt.Printf("現在の VM IP    : 取得中... (アプライアンス起動後に表示します)\n")
	}
	if strings.TrimSpace(guacdAddr) != "" {
		fmt.Printf("guacd の接続先  : %s\n", guacdAddr)
	}
	if strings.TrimSpace(sshEndpoint) != "" && sshEndpoint != "-" {
		fmt.Printf("一時 SSH の接続先: %s\n", sshEndpoint)
	}
}

func networkModeLabel(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), config.NetworkBridged) {
		return "単独 IP (ブリッジ / TAP)"
	}
	return "NAT (QEMU ユーザーモード)"
}

func runOpen(args []string) int {
	o, err := parseOptions(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}
	url := cfg.GuacamoleURL()
	if err := platform.OpenBrowser(url); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("開きました: " + url)
	return 0
}

func runSetup(args []string) int {
	o, err := parseOptions(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}
	logf := func(f string, a ...any) { fmt.Printf(f+"\n", a...) }
	if err := cfg.Save(); err != nil {
		fatal(err)
		return 1
	}
	logf("設定ファイル: %s", config.FilePath(cfg.Root))
	if err := tomcat.Prepare(cfg, logf); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	logf("CATALINA_BASE: %s", cfg.TomcatBase())
	logf("GUACAMOLE_HOME: %s", cfg.GuacamoleHome())
	if m, err := guacxml.Load(cfg.UserMappingPath()); err == nil {
		for _, line := range m.NameIssueLines() {
			logf("警告: %s", line)
		}
	}
	logf("準備が完了しました。'guacwin console' で管理コンソールを起動できます。")
	return 0
}

func runVM(args []string) int {
	if len(args) == 0 || args[0] != "prepare" {
		fmt.Println("使い方: guacwin vm prepare [--force] [--root DIR]")
		return 2
	}
	o, err := parseOptions(args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}
	p := vm.Preparer{Cfg: cfg, Force: o.force, Log: func(f string, a ...any) { fmt.Printf(f+"\n", a...) }}
	if err := p.Prepare(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("guacd アプライアンスの準備が完了しました。")
	if st := vm.Inspect(cfg); st.Ready {
		fmt.Printf("  アプライアンスの版: %s\n", st.Version)
	}
	return 0
}

func runDoctor(args []string) int {
	o, err := parseOptions(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}
	fmt.Println("GuacWin " + version.Version + " 環境チェック")
	fmt.Println("----------------------------------------------------------------")
	check("設定ファイル", fileExists(config.FilePath(cfg.Root)), config.FilePath(cfg.Root))
	check("Java (JRE)", fileExists(cfg.ResourcePath(cfg.Tomcat.JavaExe)), cfg.ResourcePath(cfg.Tomcat.JavaExe))
	check("JRE の jvm.cfg", fileExists(filepath.Join(tomcat.JREHome(cfg), "lib", "jvm.cfg")), filepath.Join(tomcat.JREHome(cfg), "lib", "jvm.cfg"))
	if err := tomcat.CheckJava(cfg.ResourcePath(cfg.Tomcat.JavaExe)); err != nil {
		fmt.Println("  JRE の実行      : NG (" + err.Error() + ")")
	} else {
		fmt.Println("  JRE の実行      : OK (java -version が成功)")
	}
	check("Tomcat", fileExists(filepath.Join(cfg.ResourcePath(cfg.Tomcat.Home), "bin", "bootstrap.jar")), cfg.ResourcePath(cfg.Tomcat.Home))
	check("guacamole.war", fileExists(cfg.ResourcePath(cfg.Tomcat.WarPath)), cfg.ResourcePath(cfg.Tomcat.WarPath))
	qemu := cfg.ResourcePath(cfg.VM.QemuExe)
	check("QEMU", fileExists(qemu), qemu)
	qemuDir := filepath.Dir(qemu)
	check("QEMU SDL3.dll", fileExists(filepath.Join(qemuDir, "SDL3.dll")), filepath.Join(qemuDir, "SDL3.dll"))
	check("QEMU ファームウェア", fileExists(filepath.Join(qemuDir, "bios-256k.bin")), filepath.Join(qemuDir, "bios-256k.bin"))
	check("Alpine カーネル", fileExists(cfg.ResourcePath(cfg.VM.KernelPath)), cfg.ResourcePath(cfg.VM.KernelPath))
	check("guacd initramfs", fileExists(cfg.ResourcePath(cfg.VM.InitrdPath)), cfg.ResourcePath(cfg.VM.InitrdPath))
	if st := vm.Inspect(cfg); st.Ready {
		if st.Stale {
			fmt.Printf("  [!] アプライアンスの版: %s (このソフトは %s)。古い guest init のままなので 'guacwin vm prepare' で作り直してください\n",
				orUnknownAppliance(st.Version), st.WantVersion)
		} else {
			fmt.Printf("  [OK] アプライアンスの版: %s\n", st.Version)
		}
	}
	check("user-mapping.xml", fileExists(cfg.UserMappingPath()), cfg.UserMappingPath())
	confXML := filepath.Join(cfg.TomcatBase(), "conf", "web.xml")
	if _, err := os.Stat(confXML); err != nil {
		fmt.Println("  [--] Tomcat の MIME 設定: 初回起動時に作成します")
	} else if err := tomcat.CheckMimeMappings(confXML); err != nil {
		fmt.Printf("  [NG] Tomcat の MIME 設定: %v\n", err)
	} else {
		fmt.Println("  [OK] Tomcat の MIME 設定: text/css / application/javascript などが揃っています")
	}
	if m, err := guacxml.Load(cfg.UserMappingPath()); err == nil {
		if issues := m.NameIssues(); len(issues) > 0 {
			fmt.Printf("  [!] 接続名: %d 件に半角英数字以外の文字があります (Guacamole の画面が止まります)\n", len(issues))
			for _, line := range m.NameIssueLines() {
				fmt.Println("      " + line)
			}
		} else {
			fmt.Println("  [OK] 接続名: すべて半角英数字")
		}
	}
	if cfg.VM.Enabled {
		if m, err := guacxml.Load(cfg.UserMappingPath()); err == nil {
			if uses := m.LoopbackConnections(); len(uses) > 0 {
				fmt.Printf("  [!] 接続先 127.0.0.1: %d 件 (guacd は QEMU 内なので仮想マシン自身を指します)\n", len(uses))
				for _, use := range uses {
					fmt.Printf("      %s / %s (%s) -> %s に変更してください\n", use.Username, use.Connection, use.Host, guacxml.GuestHostAlias)
				}
			} else {
				fmt.Printf("  [OK] 接続先: 127.0.0.1 のままの接続はありません (LAN 内の IP は %s 経由で到達できます)\n", guacxml.GuestHostAlias)
			}
		}
	}
	fmt.Printf("ネットワーク     : %s\n", cfg.NetworkSummary())
	if cfg.Bridged() {
		fmt.Printf("  TAP アダプター  : %s\n", orNone(cfg.VM.TapAdapter))
		if report, err := tapdrv.Network(); err == nil {
			if len(report.Adapters) == 0 {
				fmt.Println("  TAP の検出      : 見つかりません ('guacwin network install-tap' で導入できます)")
			} else {
				fmt.Printf("  TAP の検出      : %s\n", tapdrv.Names(report.Adapters))
			}
			configured := strings.TrimSpace(cfg.VM.TapAdapter)
			found := false
			for _, a := range report.Adapters {
				if strings.EqualFold(strings.TrimSpace(a.Name), configured) {
					found = true
				}
			}
			switch {
			case configured == "":
				fmt.Println("  TAP の設定      : NG (TAP アダプター名が空です)")
			case !found && len(report.Adapters) > 0:
				fmt.Printf("  TAP の設定      : NG (設定の %q が見つかりません。検出した名前を設定してください)\n", configured)
			case !tapdrv.QEMUSafeName(configured):
				fmt.Printf("  TAP の設定      : NG (%q は日本語を含むため QEMU が開けません。'guacwin network tap-rename' で %q に変更してください)\n",
					configured, tapdrv.SuggestedAdapterName(report.Adapters))
			case found:
				fmt.Println("  TAP の設定      : OK")
			}
			if configured != "" && report.BridgeKnown && !report.Bridged(configured) {
				fmt.Printf("  TAP のブリッジ  : 未接続 (%q が Windows のネットワーク ブリッジに入っていません)\n", configured)
				fmt.Println("                    ネットワーク接続 (ncpa.cpl) で TAP と物理 NIC を選び「ブリッジ接続」にしてください")
			} else if configured != "" && report.BridgeKnown {
				fmt.Println("  TAP のブリッジ  : OK")
			}
			for _, problem := range report.Problems {
				fmt.Printf("  TAP の確認      : %s\n", problem)
			}
		} else {
			fmt.Printf("  TAP の検出      : %v\n", err)
		}
	}
	if info, err := consoleclient.Probe(cfg.ConsoleAddress(), 2*time.Second); err == nil {
		live := info.Network.LiveAddress()
		if live == "" {
			live = "取得中..."
		}
		fmt.Printf("現在の VM IP     : %s (ゲートウェイ %s / DNS %s)\n",
			live, orNone(info.Network.Gateway), orNone(strings.Join(info.Network.DNS, ", ")))
	} else {
		fmt.Println("現在の VM IP     : 取得中... (スタックを起動すると表示します)")
	}
	if fileExists(qemu) {
		if version, err := vm.VerifyQemu(qemu); err != nil {
			fmt.Printf("  QEMU の起動   : NG (%v)\n", err)
		} else {
			fmt.Printf("  QEMU の起動   : OK (%s)\n", version)
		}
		fmt.Printf("  アクセラレータ : %s\n", vm.DetectAccel(qemu))
	}
	fmt.Println("----------------------------------------------------------------")
	fmt.Println("不足している項目がある場合は scripts\\fetch-runtime.ps1 と guacwin vm prepare を実行してください。")
	return 0
}

func check(name string, ok bool, detail string) {
	mark := "NG"
	if ok {
		mark = "OK"
	}
	fmt.Printf("  [%s] %s%s%s\n", mark, name, padForEastAsian(name, 18), detail)
}

// padForEastAsian pads a label to width columns, counting full width characters
// (Japanese, Chinese, Korean) as two columns so the report lines up in a
// Windows console with a Japanese code page.
func padForEastAsian(s string, width int) string {
	w := 0
	for _, r := range s {
		if isWide(r) {
			w += 2
		} else {
			w++
		}
	}
	if w >= width {
		return " "
	}
	return strings.Repeat(" ", width-w)
}

func isWide(r rune) bool {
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

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

// consoleFirewallRule is the netsh rule name of the management console port.
// The name carries no port, so add and remove stay idempotent after the port
// changes (adding deletes the previous rule first).
const consoleFirewallRule = "GuacWin (management console)"

// addConsoleFirewallRule opens the console port on private networks. It needs
// administrator rights; the caller turns the failure into a warning when the
// mode was already saved.
func addConsoleFirewallRule(cfg *config.Config) error {
	if !platform.IsAdmin() {
		return errors.New("管理者権限が必要です")
	}
	_, _ = platform.Run("netsh.exe", "advfirewall", "firewall", "delete", "rule", "name="+consoleFirewallRule)
	out, err := platform.Run("netsh.exe", "advfirewall", "firewall", "add", "rule",
		"name="+consoleFirewallRule, "dir=in", "action=allow", "protocol=TCP",
		"localport="+strconv.Itoa(cfg.ConsolePort), "profile=private")
	if err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// removeConsoleFirewallRule drops the console rule; a missing rule is fine.
func removeConsoleFirewallRule() error {
	if !platform.IsAdmin() {
		return errors.New("管理者権限が必要です")
	}
	_, err := platform.Run("netsh.exe", "advfirewall", "firewall", "delete", "rule", "name="+consoleFirewallRule)
	return err
}

// runConsoleBind shows or changes where the management console is reachable.
// The installers call it after copying the files, so the chosen mode is written
// with the same code the settings page and the command line use.
func runConsoleBind(args []string) int {
	o, err := parseOptions(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	mode := strings.TrimSpace(o.consoleBind)
	for _, a := range o.extra {
		if a == "help" {
			fmt.Println("使い方: guacwin console-bind [loopback|loopback_proxy|all] [--root DIR] [--json]")
			fmt.Println("  loopback        127.0.0.1 のみ (この PC のブラウザ専用)")
			fmt.Println("  loopback_proxy  127.0.0.1 + ローカルのリバースプロキシを許可")
			fmt.Println("  all             0.0.0.0 (LAN の他の端末からアクセス可能)")
			fmt.Println("  引数を省くと現在の設定を表示します。変更は次回の起動から反映されます。")
			return 0
		}
		if mode != "" {
			fmt.Fprintln(os.Stderr, "使い方: guacwin console-bind [loopback|loopback_proxy|all]")
			return 2
		}
		mode = a
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}
	if mode != "" {
		if err := cfg.SetConsoleBindMode(mode); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if err := cfg.Save(); err != nil {
			fatal(err)
			return 1
		}
	}

	all := cfg.ConsoleBindModeValue() == config.ConsoleBindAll
	firewallNote := ""
	if mode != "" {
		if all {
			if err := addConsoleFirewallRule(cfg); err != nil {
				firewallNote = "Windows ファイアウォールの規則は追加していません (" + err.Error() + ")。LAN から使うには管理者権限で 'guacwin firewall console-add' を実行してください"
			} else {
				firewallNote = "Windows ファイアウォールで TCP " + strconv.Itoa(cfg.ConsolePort) + " を許可しました (プライベートネットワーク)"
			}
		} else if platform.IsAdmin() {
			_ = removeConsoleFirewallRule()
		}
	}

	if o.json {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"ok":      true,
			"mode":    cfg.ConsoleBindModeValue(),
			"label":   config.ConsoleBindModeLabel(cfg.ConsoleBindModeValue()),
			"listen":  cfg.ConsoleListenAddress(),
			"url":     cfg.ConsoleURL(),
			"lanUrls": cfg.ConsoleLANURLs(),
			"saved":   mode != "",
		})
		return 0
	}
	fmt.Printf("公開範囲        : %s [%s]\n", config.ConsoleBindModeLabel(cfg.ConsoleBindModeValue()), cfg.ConsoleBindModeValue())
	fmt.Printf("待ち受け        : %s\n", cfg.ConsoleListenAddress())
	fmt.Printf("この PC から     : %s\n", cfg.ConsoleURL())
	if urls := cfg.ConsoleLANURLs(); len(urls) > 0 {
		for _, u := range urls {
			fmt.Printf("LAN の端末から  : %s\n", u)
		}
	} else {
		fmt.Println("LAN の端末から  : 0.0.0.0 を選ぶと、この PC の IP で開けるようになります")
	}
	fmt.Printf("設定ファイル    : %s\n", config.FilePath(cfg.Root))
	if mode != "" {
		fmt.Println("変更しました。反映には再起動 (Windows サービス使用時はサービス再起動) が必要です。")
		if firewallNote != "" {
			fmt.Println("ファイアウォール: " + firewallNote)
		}
	}
	return 0
}

func runFirewall(args []string) int {
	if len(args) == 0 {
		fmt.Println("使い方: guacwin firewall add|remove|console-add|console-remove [--port N]")
		return 2
	}
	o, err := parseOptions(args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cfg, err := loadConfig(o)
	if err != nil {
		fatal(err)
		return 1
	}
	if !platform.IsAdmin() {
		fmt.Fprintln(os.Stderr, "ファイアウォール規則の変更には管理者権限が必要です。")
		return 1
	}
	port := strconv.Itoa(cfg.Tomcat.Port)
	name := "GuacWin (Guacamole HTTP " + port + ")"
	switch args[0] {
	case "console-add", "console-remove":
		// The management console port, which only needs opening when the
		// console binds 0.0.0.0.
		if args[0] == "console-remove" {
			if err := removeConsoleFirewallRule(); err != nil {
				fmt.Fprintf(os.Stderr, "規則を削除できませんでした: %v\n", err)
				return 1
			}
			fmt.Println("ファイアウォール規則を削除しました: " + consoleFirewallRule)
			return 0
		}
		if err := addConsoleFirewallRule(cfg); err != nil {
			fmt.Fprintf(os.Stderr, "規則を追加できませんでした: %v\n", err)
			return 1
		}
		fmt.Println("ファイアウォール規則を追加しました: " + consoleFirewallRule + " (TCP " + strconv.Itoa(cfg.ConsolePort) + ")")
		return 0
	case "add":
		out, err := platform.Run("netsh.exe", "advfirewall", "firewall", "add", "rule",
			"name="+name, "dir=in", "action=allow", "protocol=TCP", "localport="+port, "profile=private")
		if err != nil {
			fmt.Fprintf(os.Stderr, "規則を追加できませんでした: %v\n%s\n", err, out)
			return 1
		}
		fmt.Println("ファイアウォール規則を追加しました: " + name)
	case "remove":
		out, err := platform.Run("netsh.exe", "advfirewall", "firewall", "delete", "rule", "name="+name)
		if err != nil {
			fmt.Fprintf(os.Stderr, "規則を削除できませんでした: %v\n%s\n", err, out)
			return 1
		}
		fmt.Println("ファイアウォール規則を削除しました: " + name)
	default:
		fmt.Println("使い方: guacwin firewall add|remove|console-add|console-remove [--port N]")
		return 2
	}
	return 0
}

// ---------------------------------------------------------------- helpers

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "エラー: "+err.Error())
}

// signalContext returns a context cancelled by Ctrl+C or SIGTERM.
func signalContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-ch:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// orUnknownAppliance keeps the doctor output readable when an appliance from an
// older GuacWin did not record its version.
func orUnknownAppliance(v string) string {
	if strings.TrimSpace(v) == "" {
		return "unknown"
	}
	return v
}
