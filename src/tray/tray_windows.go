//go:build windows

// Package tray shows the GuacWin notification area icon.
//
// It is deliberately dependency free: the Win32 entry points are called through
// syscall.NewLazyDLL and a Go callback acts as the window procedure. If anything
// goes wrong while creating the icon, Run returns an error and the caller keeps
// the management console running headless, so a tray failure never takes the
// product down.
package tray

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	wmDestroy      = 0x0002
	wmCommand      = 0x0111
	wmRButtonUp    = 0x0205
	wmLButtonDbl   = 0x0203
	wmNull         = 0x0000
	wmApp          = 0x8000
	trayCallback   = wmApp + 1
	imageIcon      = 1
	lrLoadFromFile = 0x0010
	mfString       = 0x0000
	mfSeparator    = 0x0800
	mfGrayed       = 0x0001
	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	idiApplication = 32512
	nimAdd         = 0
	nimModify      = 1
	nimDelete      = 2
	nifMessage     = 0x1
	nifIcon        = 0x2
	nifTip         = 0x4
)

// Menu identifiers. The first one must stay 1 so it can be reported back from
// WM_COMMAND.
const (
	idOpenConsole = 1
	idOpenGuac    = 2
	idStart       = 3
	idStop        = 4
	idRestart     = 5
	idQuit        = 6
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenu       = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procPostMessage      = user32.NewProc("PostMessageW")
	procLoadImage        = user32.NewProc("LoadImageW")
	procLoadIcon         = user32.NewProc("LoadIconW")
	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   syscall.Handle
	Icon       syscall.Handle
	Cursor     syscall.Handle
	Background syscall.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     syscall.Handle
}

type point struct {
	X, Y int32
}

type msg struct {
	HWnd    syscall.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconData struct {
	CbSize           uint32
	HWnd             syscall.Handle
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            syscall.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         syscall.GUID
	HBalloonIcon     syscall.Handle
}

// Options describes the tray icon.
type Options struct {
	Title     string
	Tooltip   string
	IconPath  string
	OnConsole func()
	OnGuac    func()
	OnStart   func()
	OnStop    func()
	OnRestart func()
	OnQuit    func()
	// StateFor returns whether the stack is running, used to enable or grey
	// out the start/stop entries when the menu opens.
	StateFor func() (running bool, busy bool)
}

var (
	current   Options
	hwnd      syscall.Handle
	nid       notifyIconData
	menu      syscall.Handle
	className = "GuacWinTrayWindow"
)

// Run creates the notification icon and pumps messages until the user quits.
func Run(opts Options) error {
	current = opts
	if current.Title == "" {
		current.Title = "GuacWin"
	}
	if current.Tooltip == "" {
		current.Tooltip = "GuacWin - Apache Guacamole"
	}

	hInstance, _, _ := procGetModuleHandle.Call(0)
	cls, _ := syscall.UTF16PtrFromString(className)

	wc := wndClassEx{
		Size:      uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:   syscall.NewCallback(wndProc),
		Instance:  syscall.Handle(hInstance),
		ClassName: cls,
	}
	if atom, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		return fmt.Errorf("ウィンドウクラスを登録できません: %v", err)
	}

	name, _ := syscall.UTF16PtrFromString(current.Title)
	hwndRaw, _, err := procCreateWindowEx.Call(
		0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(name)),
		0, 0, 0, 0, 0,
		uintptr(^uint32(2)), // HWND_MESSAGE = (HWND)-3
		0, hInstance, 0,
	)
	if hwndRaw == 0 {
		return fmt.Errorf("メッセージウィンドウを作成できません: %v", err)
	}
	hwnd = syscall.Handle(hwndRaw)

	icon := loadIcon(current.IconPath)
	nid = notifyIconData{
		HWnd:             hwnd,
		UID:              1,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: trayCallback,
		HIcon:            icon,
	}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	copy(nid.SzTip[:], syscall.StringToUTF16(current.Tooltip+"\x00"))

	if ok, _, err := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); ok == 0 {
		procDestroyWindow.Call(uintptr(hwnd))
		return fmt.Errorf("通知領域にアイコンを登録できません: %v", err)
	}
	defer func() {
		procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	}()

	var m msg
	for {
		ret, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func loadIcon(path string) syscall.Handle {
	if path != "" {
		p, err := syscall.UTF16PtrFromString(path)
		if err == nil {
			h, _, _ := procLoadImage.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, 16, 16, lrLoadFromFile)
			if h != 0 {
				return syscall.Handle(h)
			}
		}
	}
	h, _, _ := procLoadIcon.Call(0, idiApplication)
	return syscall.Handle(h)
}

func wndProc(h syscall.Handle, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case trayCallback:
		switch uint32(lParam) & 0xffff {
		case wmRButtonUp:
			showMenu()
		case wmLButtonDbl:
			call(current.OnConsole)
		}
		return 0
	case wmCommand:
		switch int(wParam & 0xffff) {
		case idOpenConsole:
			call(current.OnConsole)
		case idOpenGuac:
			call(current.OnGuac)
		case idStart:
			call(current.OnStart)
		case idStop:
			call(current.OnStop)
		case idRestart:
			call(current.OnRestart)
		case idQuit:
			call(current.OnQuit)
			procPostQuitMessage.Call(0)
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProc.Call(uintptr(h), uintptr(message), wParam, lParam)
	return ret
}

func showMenu() {
	if menu == 0 {
		m, _, _ := procCreatePopupMenu.Call()
		menu = syscall.Handle(m)
	}
	// Rebuild each time so the enabled/disabled state is current.
	for {
		if ok, _, _ := user32.NewProc("DeleteMenu").Call(uintptr(menu), 0, 0x400); ok == 0 {
			break
		}
	}
	appendItem := func(id uintptr, label string, enabled bool) {
		flags := uintptr(mfString)
		if !enabled {
			flags |= mfGrayed
		}
		text, _ := syscall.UTF16PtrFromString(label)
		procAppendMenu.Call(uintptr(menu), flags, id, uintptr(unsafe.Pointer(text)))
	}
	appendItem(idOpenConsole, "管理コンソールを開く", true)
	appendItem(idOpenGuac, "Guacamole を開く", true)
	procAppendMenu.Call(uintptr(menu), mfSeparator, 0, 0)
	running, busy := false, false
	if current.StateFor != nil {
		running, busy = current.StateFor()
	}
	appendItem(idStart, "起動", !running && !busy)
	appendItem(idStop, "停止", running && !busy)
	appendItem(idRestart, "再起動", !busy)
	procAppendMenu.Call(uintptr(menu), mfSeparator, 0, 0)
	appendItem(idQuit, "終了", true)

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForeground.Call(uintptr(hwnd))
	procTrackPopupMenu.Call(uintptr(menu), tpmRightButton|tpmBottomAlign, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(hwnd), 0)
	procPostMessage.Call(uintptr(hwnd), wmNull, 0, 0)
}

func call(f func()) {
	if f != nil {
		f()
	}
}

// ErrUnsupported is returned by the non Windows stub.
var ErrUnsupported = errors.New("通知領域は Windows でのみ利用できます")
