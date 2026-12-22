package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"guacwin/assets"
	"guacwin/src/config"
	"guacwin/src/console"
	"guacwin/src/consoleclient"
	"guacwin/src/logbus"
	"guacwin/src/platform"
	"guacwin/src/supervisor"
	"guacwin/src/tray"
)

// runTray starts the management console in the background and shows the
// notification area icon. A failure to create the icon is reported but keeps the
// console running, so the user can still reach GuacWin through the browser.
func runTray(args []string) int {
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
	// The tray serves the same console; do not start a second stack when one is
	// already answering. Instead show the icon for the console that runs
	// (normally the Windows service) and send the menu actions to it.
	if info, probeErr := runningConsole(cfg); info != nil {
		return runTrayAttached(cfg, info, o)
	} else if errors.Is(probeErr, errServiceConsoleDown) {
		fmt.Fprintln(os.Stderr, "Windows サービス GuacWin は動作していますが、管理コンソールが応答しません。")
		fmt.Fprintln(os.Stderr, "  ログ: "+cfg.LogPath("guacwin.log"))
		return 1
	} else if probeErr != nil {
		fmt.Fprintln(os.Stderr, "管理コンソールのポートは別のプログラムが使用しています。")
		fmt.Fprintln(os.Stderr, "  アドレス: "+cfg.ConsoleAddress())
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

	if cfg.AutoStart {
		// The startup shortcut passes the delay (--autostart-delay). A tray the
		// user starts by hand starts the stack immediately.
		delay := 0
		if o.autostartDelay >= 0 {
			delay = o.autostartDelay
		}
		startStack := func() {
			if err := app.sup.Start(); err != nil {
				app.bus.Addf("[guacwin] 自動起動を開始できませんでした: %v", err)
			}
		}
		if delay > 0 {
			app.bus.Addf("[guacwin] ログオン後の自動起動: %d 秒後にスタックを開始します", delay)
			go func() {
				timer := time.NewTimer(time.Duration(delay) * time.Second)
				defer timer.Stop()
				select {
				case <-timer.C:
					startStack()
				case <-ctx.Done():
				}
			}()
		} else {
			startStack()
		}
	}
	go func() {
		if err := app.Serve(ctx); err != nil {
			app.bus.Addf("[guacwin] 管理コンソールが停止しました: %v", err)
		}
	}()

	iconPath := writeTrayIcon(cfg)
	openConsole := func() {
		if err := platform.OpenBrowser(cfg.ConsoleURL()); err != nil {
			app.bus.Addf("[guacwin] 管理コンソールを開けませんでした: %v", err)
		}
	}

	err = tray.Run(tray.Options{
		Title:     "GuacWin",
		Tooltip:   fmt.Sprintf("GuacWin - guacd %s / Guacamole %s", cfg.GuacdAddress(), cfg.GuacamoleURL()),
		IconPath:  iconPath,
		OnConsole: openConsole,
		OnGuac: func() {
			if app.sup.Status().State == supervisor.Running {
				_ = platform.OpenBrowser(cfg.GuacamoleURL())
				return
			}
			openConsole()
		},
		OnStart: func() {
			if err := app.sup.Start(); err != nil {
				app.bus.Addf("[guacwin] 起動できません: %v", err)
			}
		},
		OnStop: func() {
			if err := app.sup.Stop(); err != nil {
				app.bus.Addf("[guacwin] 停止できません: %v", err)
			}
		},
		OnRestart: func() {
			if err := app.sup.Restart(); err != nil {
				app.bus.Addf("[guacwin] 再起動できません: %v", err)
			}
		},
		OnAutoStart: func() {
			if err := openAutoStartApp(cfg); err != nil {
				app.bus.Addf("[guacwin] GuacWin 自動起動設定を開けません: %v", err)
			}
		},
		OnQuit: func() {
			cancel()
		},
		StateFor: func() (bool, bool) {
			st := app.sup.Status()
			return st.State == supervisor.Running, st.Busy != ""
		},
	})
	if err != nil {
		app.bus.Addf("[guacwin] 通知領域を使用できません (%v)。管理コンソールは継続します", err)
		// Without a tray there is nothing to keep the process alive but the
		// console; wait for Ctrl+C.
		<-ctx.Done()
	}
	cancel()
	app.sup.StopSync(25 * time.Second)
	return 0
}

// runTrayAttached shows the notification area icon for a console that already
// runs in another process. The menu controls that console over its loopback
// API, so there is exactly one QEMU and one Tomcat and the service keeps
// running when the tray is closed.
func runTrayAttached(cfg *config.Config, info *consoleclient.Info, o options) int {
	bus := logbus.New(logbus.DefaultCapacity)
	sink, _ := logbus.MirrorFile(bus, cfg.LogPath("guacwin.log"), logbus.DefaultMaxBytes)
	if sink != nil {
		defer sink.Close()
	}

	if _, err := consoleclient.ReadToken(cfg.DataPath()); err != nil {
		bus.Addf("[guacwin] 実行中の管理コンソールのトークンを読めません: %v", err)
	}

	var mu sync.Mutex
	last := *info
	poll := func() {
		if next, err := consoleclient.Probe(cfg.ConsoleAddress(), 2*time.Second); err == nil {
			mu.Lock()
			last = *next
			mu.Unlock()
		}
	}

	ctx, cancel := signalContext()
	defer cancel()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				poll()
			case <-ctx.Done():
				return
			}
		}
	}()

	action := func(name string) {
		// Re-read the token every time: the console writes a new one when it
		// restarts (for example after a service restart), and the old one is
		// then refused.
		token, err := consoleclient.ReadToken(cfg.DataPath())
		if err != nil {
			token = ""
		}
		if err == nil {
			err = consoleclient.Action(cfg.ConsoleAddress(), token, name)
		}
		if err != nil {
			bus.Addf("[guacwin] %s を実行できません: %v", name, err)
			return
		}
		poll()
	}

	bus.Addf("[guacwin] 実行中の管理コンソールに接続しました: %s", cfg.ConsoleURL())
	err := tray.Run(tray.Options{
		Title:    "GuacWin",
		Tooltip:  fmt.Sprintf("GuacWin - 管理コンソール %s", cfg.ConsoleURL()),
		IconPath: writeTrayIcon(cfg),
		OnConsole: func() {
			if err := platform.OpenBrowser(cfg.ConsoleURL()); err != nil {
				bus.Addf("[guacwin] 管理コンソールを開けませんでした: %v", err)
			}
		},
		OnGuac: func() {
			mu.Lock()
			running := last.State == string(supervisor.Running)
			mu.Unlock()
			if running {
				_ = platform.OpenBrowser(cfg.GuacamoleURL())
				return
			}
			_ = platform.OpenBrowser(cfg.ConsoleURL())
		},
		OnStart:   func() { action("start") },
		OnStop:    func() { action("stop") },
		OnRestart: func() { action("restart") },
		OnAutoStart: func() {
			if err := openAutoStartApp(cfg); err != nil {
				bus.Addf("[guacwin] GuacWin 自動起動設定を開けません: %v", err)
			}
		},
		OnQuit: func() { cancel() },
		StateFor: func() (bool, bool) {
			mu.Lock()
			defer mu.Unlock()
			return last.State == string(supervisor.Running), last.Busy != ""
		},
	})
	if err != nil {
		bus.Addf("[guacwin] 通知領域を使用できません (%v)", err)
	}
	return 0
}

// writeTrayIcon extracts the embedded .ico so LoadImage can read it.
func writeTrayIcon(cfg interface {
	DataPath(parts ...string) string
}) string {
	data := assets.ICO()
	path := cfg.DataPath("guacwin.ico")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ""
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return ""
	}
	return path
}

// runService dispatches the service sub commands.
func runService(args []string) int {
	if len(args) == 0 {
		fmt.Println("使い方: guacwin service install|uninstall|start|stop|status [--root DIR]")
		return 2
	}
	sub := args[0]
	o, err := parseOptions(args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if !platform.ServiceSupported() {
		fmt.Fprintln(os.Stderr, "Windows サービスの登録は Windows でのみ対応しています。")
		return 1
	}
	// Compatibility with the documented `guacwin service run` spelling: the
	// Service Control Manager itself calls the hidden service-run command.
	if sub == "run" {
		return runServiceHost(args[1:])
	}
	// The service sub commands never need the configuration: install only needs
	// the installation folder, and uninstall must keep working after the data
	// folder was deleted. Loading (and saving) the configuration here would also
	// recreate %ProgramData%\GuacWin during an uninstall.
	switch sub {
	case "install":
		if !platform.IsAdmin() {
			fmt.Fprintln(os.Stderr, "サービスの登録には管理者権限が必要です。PowerShell を管理者として実行してください。")
			fmt.Fprintln(os.Stderr, platform.AdminEvidence().Explain())
			return 1
		}
		cfg, err := loadConfig(o)
		if err != nil {
			fatal(err)
			return 1
		}
		exe, err := os.Executable()
		if err != nil {
			fatal(err)
			return 1
		}
		out, err := platform.InstallService(exe, cfg.Root)
		fmt.Print(out)
		if err != nil {
			// Say which kind of failure this is: only an access denial means
			// "run as administrator", while a busy or locked service needs a
			// moment, not more rights.
			fail := platform.ClassifyServiceFailure(out, err)
			fatal(fmt.Errorf("%s (%v)", fail.Label(), err))
			return 1
		}
		fmt.Println("サービスを登録しました。'guacwin service start' または services.msc で開始できます。")
	case "uninstall", "remove":
		if !platform.IsAdmin() {
			fmt.Fprintln(os.Stderr, "サービスの削除には管理者権限が必要です。")
			fmt.Fprintln(os.Stderr, platform.AdminEvidence().Explain())
			return 1
		}
		_, _ = platform.StopServiceByName()
		out, err := platform.UninstallService()
		fmt.Print(out)
		if err != nil {
			fail := platform.ClassifyServiceFailure(out, err)
			if fail == platform.ServiceFailureNotRegistered {
				fmt.Println("サービス GuacWin は登録されていません。")
				return 0
			}
			fatal(fmt.Errorf("%s (%v)", fail.Label(), err))
			return 1
		}
		fmt.Println("サービスを削除しました。")
	case "start":
		out, err := platform.StartServiceByName()
		fmt.Print(out)
		if err != nil {
			fail := platform.ClassifyServiceFailure(string(out), err)
			if fail == platform.ServiceFailureAlreadyRunning {
				fmt.Println("サービス GuacWin は既に実行中です。")
				return 0
			}
			fatal(fmt.Errorf("%s (%v)", fail.Label(), err))
			return 1
		}
	case "stop":
		out, err := platform.StopServiceByName()
		fmt.Print(out)
		if err != nil {
			fail := platform.ClassifyServiceFailure(string(out), err)
			if fail == platform.ServiceFailureNotRunning || fail == platform.ServiceFailureNotRegistered {
				fmt.Println("サービス GuacWin は停止しています。")
				return 0
			}
			fatal(fmt.Errorf("%s (%v)", fail.Label(), err))
			return 1
		}
	case "status":
		out, err := platform.QueryService()
		fmt.Println(out)
		if err != nil {
			return 1
		}
	default:
		fmt.Println("使い方: guacwin service install|uninstall|start|stop|status")
		return 2
	}
	return 0
}

// runServiceHost is the entry point used by the Service Control Manager.
func runServiceHost(args []string) int {
	o, err := parseOptions(args)
	if err != nil {
		return 2
	}
	cfg, err := loadConfig(o)
	if err != nil {
		return 1
	}
	app, err := newRuntime(cfg, console.WithServiceMode())
	if err != nil {
		return 1
	}
	defer app.Close()
	return serveAsService(cfg, app)
}

// serveAsService runs the console and, if configured, the stack, until the SCM
// asks for a stop.
//
// The console is part of the service, not something to start later: the
// dashboard, connections, settings, XML editor, logs and start/stop/restart
// are all reachable on the management port while the service runs. A console
// that cannot open its port (for example because an old GuacWin is still
// holding it) is logged and does not tear the stack down, because Guacamole
// itself is still useful and the log now goes to a file.
func serveAsService(cfg interface{}, app *runtimeApp) int {
	stop := make(chan struct{})
	err := platform.RunService(platform.ServiceName, func(stopCh <-chan struct{}) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-stopCh:
				cancel()
			case <-ctx.Done():
			}
		}()
		app.bus.Addf("[guacwin] Windows サービスとして起動しました (管理コンソール %s)", app.cfg.ConsoleURL())
		if app.cfg.AutoStart {
			_ = app.sup.Start()
		}
		serveErr := make(chan error, 1)
		go func() { serveErr <- app.Serve(ctx) }()
		select {
		case err := <-serveErr:
			if err != nil {
				app.bus.Addf("[guacwin] 管理コンソールを起動できませんでした: %v", err)
				app.bus.Addf("[guacwin] guacd と Tomcat はそのまま動作します。管理コンソールのポートを確認してください。")
			}
			// Keep the stack alive until the service is stopped: losing the
			// console must not stop Guacamole.
			<-ctx.Done()
		case <-ctx.Done():
			app.sup.StopSync(25 * time.Second)
		}
		app.sup.StopSync(25 * time.Second)
		close(stop)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	<-stop
	return 0
}
