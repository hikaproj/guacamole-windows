package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"guacwin/assets"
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
	// already answering.
	if message := platform.DescribePort(cfg.ConsolePort); message != "" {
		fmt.Fprintln(os.Stderr, "GuacWin は既に起動しています。")
		fmt.Fprintln(os.Stderr, "  "+message)
		fmt.Fprintln(os.Stderr, "  管理コンソール: "+cfg.ConsoleURL())
		if cfg.OpenBrowser && !o.noBrowser {
			_ = platform.OpenBrowser(cfg.ConsoleURL())
		}
		return 0
	}
	app, err := newRuntime(cfg)
	if err != nil {
		fatal(err)
		return 1
	}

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
				app.bus.Addf("[guacwin] 自動起動・サービス設定を開けません: %v", err)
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
	// The service sub commands never need the configuration: install only needs
	// the installation folder, and uninstall must keep working after the data
	// folder was deleted. Loading (and saving) the configuration here would also
	// recreate %ProgramData%\GuacWin during an uninstall.
	switch sub {
	case "install":
		if !platform.IsAdmin() {
			fmt.Fprintln(os.Stderr, "サービスの登録には管理者権限が必要です。PowerShell を管理者として実行してください。")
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
			fatal(err)
			return 1
		}
		fmt.Println("サービスを登録しました。'guacwin service start' または services.msc で開始できます。")
	case "uninstall", "remove":
		if !platform.IsAdmin() {
			fmt.Fprintln(os.Stderr, "サービスの削除には管理者権限が必要です。")
			return 1
		}
		_, _ = platform.StopServiceByName()
		out, err := platform.UninstallService()
		fmt.Print(out)
		if err != nil {
			fatal(err)
			return 1
		}
		fmt.Println("サービスを削除しました。")
	case "start":
		out, err := platform.StartServiceByName()
		fmt.Print(out)
		if err != nil {
			fatal(err)
			return 1
		}
	case "stop":
		out, err := platform.StopServiceByName()
		fmt.Print(out)
		if err != nil {
			fatal(err)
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
	app, err := newRuntime(cfg)
	if err != nil {
		return 1
	}
	return serveAsService(cfg, app)
}

// serveAsService runs the console and, if configured, the stack, until the SCM
// asks for a stop.
func serveAsService(cfg interface{}, app *runtimeApp) int {
	stop := make(chan struct{})
	err := platform.RunService(platform.ServiceName, func(stopCh <-chan struct{}) {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			select {
			case <-stopCh:
				cancel()
			case <-ctx.Done():
			}
		}()
		app.bus.Addf("[guacwin] Windows サービスとして起動しました")
		if app.cfg.AutoStart {
			_ = app.sup.Start()
		}
		if err := app.Serve(ctx); err != nil {
			app.bus.Addf("[guacwin] 管理コンソールが停止しました: %v", err)
		}
		cancel()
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
