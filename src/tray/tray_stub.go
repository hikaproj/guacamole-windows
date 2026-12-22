//go:build !windows

package tray

import "errors"

// Options mirrors the Windows implementation.
type Options struct {
	Title       string
	Tooltip     string
	IconPath    string
	OnConsole   func()
	OnGuac      func()
	OnStart     func()
	OnStop      func()
	OnRestart   func()
	OnAutoStart func()
	OnQuit      func()
	StateFor    func() (running bool, busy bool)
}

// ErrUnsupported is returned on platforms without a notification area.
var ErrUnsupported = errors.New("通知領域は Windows でのみ利用できます")

// Run reports that the tray is unavailable outside Windows.
func Run(Options) error { return ErrUnsupported }
