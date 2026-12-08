//go:build windows

package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"guacwin/assets"
	"guacwin/src/config"
	"guacwin/src/platform"
	"guacwin/src/version"
)

// The window is built from the Win32 API directly. No dialog template, no
// resource compiler and no third party toolkit is involved: a minimal or
// embedded Windows can always create a window, and the program keeps working
// where a framework's runtime would be missing.

const (
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsTabStop          = 0x00010000
	wsGroup            = 0x00020000
	wsBorder           = 0x00800000
	wsVScroll          = 0x00200000

	esMultiline   = 0x0004
	esAutoVScroll = 0x0040
	esReadOnly    = 0x0800

	bsPushButton      = 0x00000000
	bsDefPushButton   = 0x00000001
	bsGroupBox        = 0x00000007
	bsAutoRadioButton = 0x00000009
	cbsDropDown       = 0x00000002
	cbsAutoHScroll    = 0x00000040
	ssLeft            = 0x00000000
	bmSetCheck        = 0x00F1
	bmGetCheck        = 0x00F0
	bstChecked        = 1
	cbAddString       = 0x0143
	cbSetCurSel       = 0x014E
	cbGetCurSel       = 0x0147
	emSetSel          = 0x00B1
	emReplaceSel      = 0x00C2
	emScrollCaret     = 0x00B7
	wmSetText         = 0x000C
	wmGetTextLength   = 0x000E
	wmSetFont         = 0x0030
	wmCommand         = 0x0111
	wmClose           = 0x0010
	wmDestroy         = 0x0002
	wmKeyDown         = 0x0100
	wmAppJobDone      = 0x8002
	wmAppStatusDone   = 0x8003
	wmNull            = 0x0000
	smtoAbortIfHung   = 0x0002
	swRestore         = 9
	swShow            = 5
	imageIcon         = 1
	lrLoadFromFile    = 0x0010
	lrDefaultSize     = 0x0040
	iconSmall         = 0
	iconBig           = 1
	smCxScreen        = 0
	smCyScreen        = 1
	defaultGUIFont    = 17
	fwNormal          = 400
	defaultCharset    = 1
	outTTPrecis       = 4
	clipDefaultPrecis = 0
	clearTypeQuality  = 5
	defaultPitch      = 0
	ffDontCare        = 0
	idiApplication    = 32512
	vkReturn          = 0x0D
	mbOK              = 0x00000000
	mbIconError       = 0x00000010
	mbIconWarning     = 0x00000030
	mbYesNo           = 0x00000004
	mbIconQuestion    = 0x00000020
	idYes             = 6
)

// Control identifiers. The radio buttons are consecutive so the index in
// `modes` and the identifier differ by a constant.
const (
	idStatus = 1001
	idLog    = 1002

	idModeNone = 1100
	idDelay    = 1110

	idApply       = 1200
	idRegister    = 1201
	idStart       = 1202
	idStop        = 1203
	idRemove      = 1204
	idOpenConsole = 1205
	idClose       = 1206
	idReload      = 1207
)

// statusBudget bounds how long the window waits for Windows to answer about
// the service, the task and the Run value. The window appears at once and the
// box says what could not be read, instead of the whole window hanging on a
// helper command.
const statusBudget = 8 * time.Second

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassEx   = user32.NewProc("RegisterClassExW")
	procCreateWindowEx    = user32.NewProc("CreateWindowExW")
	procDefWindowProc     = user32.NewProc("DefWindowProcW")
	procGetMessage        = user32.NewProc("GetMessageW")
	procTranslateMessage  = user32.NewProc("TranslateMessage")
	procDispatchMessage   = user32.NewProc("DispatchMessageW")
	procIsDialogMessage   = user32.NewProc("IsDialogMessageW")
	procPostQuitMessage   = user32.NewProc("PostQuitMessage")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procPostMessage       = user32.NewProc("PostMessageW")
	procSendMessage       = user32.NewProc("SendMessageW")
	procSetWindowText     = user32.NewProc("SetWindowTextW")
	procGetWindowText     = user32.NewProc("GetWindowTextW")
	procGetWindowTextLen  = user32.NewProc("GetWindowTextLengthW")
	procEnableWindow      = user32.NewProc("EnableWindow")
	procShowWindow        = user32.NewProc("ShowWindow")
	procUpdateWindow      = user32.NewProc("UpdateWindow")
	procMessageBox        = user32.NewProc("MessageBoxW")
	procLoadImage         = user32.NewProc("LoadImageW")
	procLoadIcon          = user32.NewProc("LoadIconW")
	procSetProcessDPIAwar = user32.NewProc("SetProcessDPIAware")
	procDestroyIcon       = user32.NewProc("DestroyIcon")
	procGetDpiForSystem   = user32.NewProc("GetDpiForSystem")
	procGetSystemMetrics  = user32.NewProc("GetSystemMetrics")
	procAdjustWindowRect  = user32.NewProc("AdjustWindowRect")
	procGetFocus          = user32.NewProc("GetFocus")
	procSetFocus          = user32.NewProc("SetFocus")
	procGetModuleHandle   = kernel32.NewProc("GetModuleHandleW")
	procFindWindow        = user32.NewProc("FindWindowW")
	procSendMessageTimout = user32.NewProc("SendMessageTimeoutW")
	procSetForeground     = user32.NewProc("SetForegroundWindow")
	procCreateFont        = gdi32.NewProc("CreateFontW")
	procDeleteObject      = gdi32.NewProc("DeleteObject")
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

type rect struct {
	Left, Top, Right, Bottom int32
}

type msg struct {
	HWnd    syscall.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

// window holds everything the window procedure needs.
type window struct {
	hwnd     syscall.Handle
	cfg      *config.Config
	root     string
	launcher string
	font     syscall.Handle
	icon     syscall.Handle
	controls map[int]syscall.Handle
	scale    float64
	busy     bool

	// state is the last answer Windows gave about the service and the
	// automatic start. It is read in the background: the window never waits
	// for sc.exe or schtasks.exe while drawing.
	state       platform.AutoStartState
	stateLoaded bool
	loadSeq     int
	loading     bool
	closing     bool
}

var (
	statusMu     sync.Mutex
	statusResult platform.AutoStartState
	statusSeq    int
)

var (
	current   *window
	className = "GuacWinAutostartWindow"

	jobMu  sync.Mutex
	jobs   = map[int]jobResult{}
	jobSeq int
)

type jobResult struct {
	title  string
	detail string
	err    error
}

// Run opens the settings window and returns when the user closes it.
func Run(args []string) int {
	// CreateWindow creates the window on this OS thread and getMessage has to
	// run on the same one. Without this lock Go may move the goroutine to
	// another thread, and the window then stops receiving its messages: it
	// stays on screen but never repaints or reacts, which is one way the
	// settings app looked frozen.
	runtime.LockOSThread()

	// Per-monitor DPI when the manifest allows it; the call is a harmless
	// failure on a system that does not know it.
	procSetProcessDPIAwar.Call()
	o, err := ParseArgs(args)
	if err == ErrHelp {
		fmt.Print(Usage)
		return 0
	}
	if err != nil {
		showError("引数を読み取れません", err.Error())
		return 2
	}
	exe, err := os.Executable()
	if err != nil {
		showError("GuacWin", "実行ファイルの場所を取得できません: "+err.Error())
		return 1
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	root, err := ResolveRoot(o, exe)
	if err != nil {
		showError("GuacWin", "インストール先を決められません: "+err.Error())
		return 1
	}
	// Load the settings even when a value in them is wrong: this window is
	// where a wrong TAP name or address gets corrected, so refusing to open
	// would leave the setting unfixable. A file that cannot be parsed at all
	// is moved aside (never deleted) and defaults are used.
	cfg, problems, err := LoadConfigTolerant(root, exe)
	notes := []string{}
	if err != nil {
		backup, qerr := QuarantineBrokenConfig(root, time.Now())
		if qerr != nil {
			showError("GuacWin", "設定ファイルを読み取れません:\r\n"+err.Error()+"\r\n"+qerr.Error())
			return 1
		}
		notes = append(notes, "設定ファイルを読み取れなかったため、壊れたファイルを退避して既定値で開きました: "+backup)
		notes = append(notes, "元のエラー: "+err.Error())
		cfg, problems, err = LoadConfigTolerant(root, exe)
		if err != nil {
			showError("GuacWin", "設定ファイルを読み取れません:\r\n"+err.Error())
			return 1
		}
	}
	for _, p := range problems {
		notes = append(notes, "設定の確認: "+p)
	}
	if err := cfg.EnsureDirs(); err != nil {
		showError("GuacWin", "データフォルダーを準備できません:\r\n"+err.Error())
		return 1
	}

	// One window at a time: a second start brings the existing window forward
	// instead of opening a second settings window on top of it. A previous
	// instance that does not answer is left alone (it no longer owns anything
	// this process needs) and a new window is opened, so a hung window can
	// always be replaced without reinstalling.
	reused, hung := focusExistingWindow()
	if reused {
		return 0
	}

	w := &window{
		cfg:      cfg,
		root:     root,
		launcher: LauncherPath(exe),
		controls: map[int]syscall.Handle{},
		scale:    dpiScale(),
	}
	current = w

	hInstance, _, _ := procGetModuleHandle.Call(0)
	cls, _ := syscall.UTF16PtrFromString(className)
	title, _ := syscall.UTF16PtrFromString("GuacWin 自動起動設定 " + version.Version)

	w.icon = loadAppIcon(cfg, 32)
	w.font = createUIFont(w.scale)

	wc := wndClassEx{
		Size:      uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:   syscall.NewCallback(wndProc),
		Instance:  syscall.Handle(hInstance),
		ClassName: cls,
		Icon:      w.icon,
		IconSm:    w.icon,
	}
	if atom, _, callErr := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		showError("GuacWin", "ウィンドウクラスを登録できません: "+callErr.Error())
		return 1
	}

	style := uint32(wsOverlappedWindow &^ 0x00040000 &^ 0x00010000) // fixed size, no maximize
	clientW := w.px(640)
	clientH := w.px(600)
	r := rect{0, 0, clientW, clientH}
	procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&r)), uintptr(style), 0)
	winW := r.Right - r.Left
	winH := r.Bottom - r.Top
	screenW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	screenH, _, _ := procGetSystemMetrics.Call(smCyScreen)
	x := (int32(screenW) - winW) / 2
	y := (int32(screenH) - winH) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}

	hwnd, _, callErr := procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(title)),
		uintptr(style),
		uintptr(x), uintptr(y), uintptr(winW), uintptr(winH),
		0, 0, hInstance, 0,
	)
	if hwnd == 0 {
		showError("GuacWin", "ウィンドウを作成できません: "+callErr.Error())
		return 1
	}
	w.hwnd = syscall.Handle(hwnd)
	w.buildControls()

	procSendMessage.Call(uintptr(w.hwnd), 0x0080, iconBig, uintptr(w.icon)) // WM_SETICON
	procShowWindow.Call(uintptr(w.hwnd), swShow)
	procUpdateWindow.Call(uintptr(w.hwnd))
	w.appendLog(fmt.Sprintf("GuacWin %s 自動起動設定", version.Version))
	w.appendLog("インストール先: " + root)
	if hung {
		w.appendLog("前回のウィンドウが応答していないため、新しいウィンドウを開きました。")
	}
	for _, note := range notes {
		w.appendLog(note)
	}
	// Read the Windows state in the background, after the window is visible.
	w.loadStatus()
	if evidence := platform.AdminEvidence(); !evidence.IsAdministrator() {
		w.appendLog("注意: 管理者権限がありません。サービス操作は失敗します。")
		// Say what was actually read: a token that could not be opened is a
		// different problem from a process started without UAC approval, and
		// the old message could not tell them apart.
		w.appendLog("  " + evidence.Explain())
	}

	var m msg
	for {
		ret, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		handled, _, _ := procIsDialogMessage.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&m)))
		if handled != 0 {
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	return 0
}

// ---------------------------------------------------------------- layout

func (w *window) px(v int) int32 {
	n := float64(v) * w.scale
	if n < 1 {
		n = 1
	}
	return int32(n)
}

func dpiScale() float64 {
	if r, _, err := procGetDpiForSystem.Call(); err == nil && r >= 72 {
		return float64(r) / 96.0
	}
	return 1
}

// buildControls creates every child control of the window.
func (w *window) buildControls() {
	mk := func(class, text string, style uint32, x, y, cw, ch int32, id int) syscall.Handle {
		cls, _ := syscall.UTF16PtrFromString(class)
		txt, _ := syscall.UTF16PtrFromString(text)
		h, _, _ := procCreateWindowEx.Call(
			0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(txt)),
			uintptr(style), uintptr(x), uintptr(y), uintptr(cw), uintptr(ch),
			uintptr(w.hwnd), uintptr(id), 0, 0,
		)
		handle := syscall.Handle(h)
		if handle != 0 && w.font != 0 {
			procSendMessage.Call(uintptr(handle), wmSetFont, uintptr(w.font), 1)
		}
		w.controls[id] = handle
		return handle
	}
	label := func(text string, x, y, cw, ch int32) syscall.Handle {
		return mk("STATIC", text, wsChild|wsVisible|ssLeft, x, y, cw, ch, 0)
	}

	label("GuacWin の Windows サービスと自動起動を、この画面でまとめて設定できます。", w.px(16), w.px(14), w.px(600), w.px(18))

	// 現在の状態
	mk("BUTTON", "現在の状態", wsChild|wsVisible|bsGroupBox, w.px(12), w.px(40), w.px(616), w.px(140), 0)
	mk("EDIT", "", wsChild|wsVisible|wsTabStop|wsVScroll|wsBorder|esMultiline|esReadOnly,
		w.px(24), w.px(62), w.px(588), w.px(108), idStatus)

	// 自動起動のタイミング
	mk("BUTTON", "自動起動のタイミング", wsChild|wsVisible|bsGroupBox, w.px(12), w.px(190), w.px(616), w.px(166), 0)
	mk("BUTTON", "自動起動しない", wsChild|wsVisible|wsTabStop|bsAutoRadioButton|wsGroup,
		w.px(30), w.px(212), w.px(560), w.px(22), idModeNone)
	mk("BUTTON", "ログオン前 (Windows サービス / 自動開始)", wsChild|wsVisible|wsTabStop|bsAutoRadioButton,
		w.px(30), w.px(238), w.px(560), w.px(22), idModeNone+1)
	mk("BUTTON", "ログオン前 (Windows サービス / 遅延自動開始)", wsChild|wsVisible|wsTabStop|bsAutoRadioButton,
		w.px(30), w.px(264), w.px(560), w.px(22), idModeNone+2)
	mk("BUTTON", "ログオン後 (スタートアップに登録)", wsChild|wsVisible|wsTabStop|bsAutoRadioButton,
		w.px(30), w.px(290), w.px(560), w.px(22), idModeNone+3)
	label("遅延 (秒)", w.px(48), w.px(322), w.px(70), w.px(20))
	mk("COMBOBOX", "", wsChild|wsVisible|wsTabStop|cbsDropDown|cbsAutoHScroll|wsVScroll,
		w.px(120), w.px(318), w.px(90), w.px(200), idDelay)
	label("0 / 15 / 30 / 60 / 120 から選ぶか、任意の秒数を入力してください。", w.px(220), w.px(322), w.px(400), w.px(20))

	// 操作
	mk("BUTTON", "操作", wsChild|wsVisible|bsGroupBox, w.px(12), w.px(366), w.px(616), w.px(120), 0)
	mk("BUTTON", "適用して保存", wsChild|wsVisible|wsTabStop|bsDefPushButton, w.px(24), w.px(390), w.px(150), w.px(28), idApply)
	mk("BUTTON", "サービス登録", wsChild|wsVisible|wsTabStop|bsPushButton, w.px(184), w.px(390), w.px(130), w.px(28), idRegister)
	mk("BUTTON", "サービス開始", wsChild|wsVisible|wsTabStop|bsPushButton, w.px(324), w.px(390), w.px(120), w.px(28), idStart)
	mk("BUTTON", "サービス停止", wsChild|wsVisible|wsTabStop|bsPushButton, w.px(454), w.px(390), w.px(120), w.px(28), idStop)
	mk("BUTTON", "サービス解除", wsChild|wsVisible|wsTabStop|bsPushButton, w.px(24), w.px(428), w.px(130), w.px(28), idRemove)
	mk("BUTTON", "管理コンソールを開く", wsChild|wsVisible|wsTabStop|bsPushButton, w.px(164), w.px(428), w.px(190), w.px(28), idOpenConsole)
	mk("BUTTON", "状態を再読み込み", wsChild|wsVisible|wsTabStop|bsPushButton, w.px(364), w.px(428), w.px(126), w.px(28), idReload)
	mk("BUTTON", "閉じる", wsChild|wsVisible|wsTabStop|bsPushButton, w.px(500), w.px(428), w.px(100), w.px(28), idClose)

	// ログ
	mk("BUTTON", "ログ", wsChild|wsVisible|bsGroupBox, w.px(12), w.px(494), w.px(616), w.px(94), 0)
	mk("EDIT", "", wsChild|wsVisible|wsTabStop|wsVScroll|wsBorder|esMultiline|esReadOnly,
		w.px(24), w.px(514), w.px(588), w.px(64), idLog)

	// Preselect the saved mode and its delay. Nothing here asks Windows
	// anything: that would block the message loop before the window is
	// visible, and a slow sc.exe or schtasks.exe then looked like a freeze.
	mode := w.cfg.AutoStartMode
	if mode == "" {
		mode = config.AutoStartNone
	}
	w.setMode(mode)
	combo := w.controls[idDelay]
	for _, p := range DelayPresets() {
		text, _ := syscall.UTF16PtrFromString(p)
		procSendMessage.Call(uintptr(combo), cbAddString, 0, uintptr(unsafe.Pointer(text)))
	}
	delayText, _ := syscall.UTF16PtrFromString(fmt.Sprintf("%d", w.cfg.AutoStartDelaySeconds))
	procSendMessage.Call(uintptr(combo), cbSetCurSel, ^uintptr(0), 0)
	procSetWindowText.Call(uintptr(combo), uintptr(unsafe.Pointer(delayText)))
	w.updateDelayEnabled()

	// Focus the apply button so the keyboard can reach everything.
	procSetFocus.Call(uintptr(w.controls[idApply]))
}

func createUIFont(scale float64) syscall.Handle {
	height := int32(-12 * scale)
	face, _ := syscall.UTF16PtrFromString("Meiryo UI")
	h, _, _ := procCreateFont.Call(
		uintptr(height), 0, 0, 0, fwNormal, 0, 0, 0,
		defaultCharset, outTTPrecis, clipDefaultPrecis, clearTypeQuality,
		defaultPitch|ffDontCare, uintptr(unsafe.Pointer(face)),
	)
	if h == 0 {
		stock, _, _ := gdi32.NewProc("GetStockObject").Call(defaultGUIFont)
		return syscall.Handle(stock)
	}
	return syscall.Handle(h)
}

// loadAppIcon extracts the embedded .ico next to the data folder so LoadImage can
// read it, then loads the requested size.
func loadAppIcon(cfg *config.Config, size int) syscall.Handle {
	data := assets.ICO()
	if len(data) > 0 {
		path := cfg.DataPath("guacwin.ico")
		if err := os.WriteFile(path, data, 0o644); err == nil {
			p, _ := syscall.UTF16PtrFromString(path)
			h, _, _ := procLoadImage.Call(0, uintptr(unsafe.Pointer(p)), imageIcon,
				uintptr(size), uintptr(size), lrLoadFromFile|lrDefaultSize)
			if h != 0 {
				return syscall.Handle(h)
			}
		}
	}
	h, _, _ := procLoadIcon.Call(0, idiApplication)
	return syscall.Handle(h)
}

// ---------------------------------------------------------------- UI state

func (w *window) setMode(mode string) {
	idx := ModeIndex(mode)
	for i := 0; i < len(modes); i++ {
		h := w.controls[idModeNone+i]
		if h == 0 {
			continue
		}
		v := uintptr(0)
		if i == idx {
			v = bstChecked
		}
		procSendMessage.Call(uintptr(h), bmSetCheck, v, 0)
	}
}

func (w *window) checkedMode() string {
	for i := 0; i < len(modes); i++ {
		h := w.controls[idModeNone+i]
		if h == 0 {
			continue
		}
		v, _, _ := procSendMessage.Call(uintptr(h), bmGetCheck, 0, 0)
		if v == bstChecked {
			return ModeAt(i)
		}
	}
	return config.AutoStartNone
}

func (w *window) comboText() string {
	h := w.controls[idDelay]
	if h == 0 {
		return ""
	}
	n, _, _ := procGetWindowTextLen.Call(uintptr(h))
	if n <= 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowText.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func (w *window) updateDelayEnabled() {
	h := w.controls[idDelay]
	if h == 0 {
		return
	}
	enabled := w.checkedMode() == config.AutoStartAfterLogon
	v := uintptr(0)
	if enabled {
		v = 1
	}
	procEnableWindow.Call(uintptr(h), v)
}

func (w *window) setButtonsEnabled(enabled bool) {
	v := uintptr(0)
	if enabled {
		v = 1
	}
	for _, id := range []int{idApply, idRegister, idStart, idStop, idRemove, idOpenConsole, idReload} {
		if h := w.controls[id]; h != 0 {
			procEnableWindow.Call(uintptr(h), v)
		}
	}
}

// setStatusText replaces the contents of the status box.
func (w *window) setStatusText(text string) {
	h := w.controls[idStatus]
	if h == 0 {
		return
	}
	p, _ := syscall.UTF16PtrFromString(text)
	procSendMessage.Call(uintptr(h), wmSetText, 0, uintptr(unsafe.Pointer(p)))
}

// loadStatus reads the Windows state in the background and posts the answer
// back to the window. It never blocks the message loop, and only one read runs
// at a time; asking again while a read is in flight is ignored.
func (w *window) loadStatus() {
	if w == nil || w.hwnd == 0 || w.closing || w.loading {
		return
	}
	w.loading = true
	w.loadSeq++
	seq := w.loadSeq
	if !w.stateLoaded {
		w.setStatusText("Windows の状態を読み取っています...")
	}
	go func() {
		st := platform.InspectAutoStartWithin(statusBudget)
		statusMu.Lock()
		statusResult = st
		statusSeq = seq
		statusMu.Unlock()
		procPostMessage.Call(uintptr(w.hwnd), wmAppStatusDone, uintptr(seq), 0)
	}()
}

// finishStatus stores the answer of loadStatus and redraws the box.
func (w *window) finishStatus(seq int) {
	statusMu.Lock()
	st, got := statusResult, statusSeq
	statusMu.Unlock()
	if got != seq {
		return
	}
	w.loading = false
	w.state = st
	w.stateLoaded = true
	// A settings file that never named a mode shows what Windows actually
	// has, instead of an empty choice that suggests nothing is registered.
	if w.cfg.AutoStartMode == "" && seq == 1 {
		if mode := platform.DetectAutoStartMode(st); mode != "" {
			w.setMode(mode)
			w.updateDelayEnabled()
		}
	}
	w.refreshStatus()
}

// refreshStatus redraws the status box from what is already known.
func (w *window) refreshStatus() {
	if w == nil || w.closing {
		return
	}
	if !w.stateLoaded {
		w.setStatusText("Windows の状態を読み取っています...")
		return
	}
	w.setStatusText(FormatStatus(w.cfg, w.launcher, w.state))
}

// appendLog adds one or more lines to the read-only log box.
func (w *window) appendLog(text string) {
	h := w.controls[idLog]
	if h == 0 {
		return
	}
	n, _, _ := procSendMessage.Call(uintptr(h), wmGetTextLength, 0, 0)
	if n > 0 {
		procSendMessage.Call(uintptr(h), emSetSel, n, n)
	}
	if n > 0 {
		nl := "\r\n"
		p, _ := syscall.UTF16PtrFromString(nl)
		procSendMessage.Call(uintptr(h), emReplaceSel, 0, uintptr(unsafe.Pointer(p)))
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		p, _ := syscall.UTF16PtrFromString(line)
		procSendMessage.Call(uintptr(h), emReplaceSel, 0, uintptr(unsafe.Pointer(p)))
		if line != "" {
			pnl, _ := syscall.UTF16PtrFromString("\r\n")
			procSendMessage.Call(uintptr(h), emReplaceSel, 0, uintptr(unsafe.Pointer(pnl)))
		}
	}
	procSendMessage.Call(uintptr(h), emScrollCaret, 0, 0)
}

// ---------------------------------------------------------------- jobs

// startJob runs a potentially slow Windows operation off the UI thread and
// reports its outcome back through a posted message, so the window keeps
// repainting while sc.exe waits for a service to stop.
func (w *window) startJob(title string, fn func() (string, error)) {
	if w.busy {
		return
	}
	w.busy = true
	w.setButtonsEnabled(false)
	w.appendLog(title)

	go func() {
		detail, err := fn()
		jobMu.Lock()
		jobSeq++
		id := jobSeq
		jobs[id] = jobResult{title: title, detail: detail, err: err}
		jobMu.Unlock()
		procPostMessage.Call(uintptr(w.hwnd), wmAppJobDone, 0, uintptr(id))
	}()
}

func finishJob(id int) {
	jobMu.Lock()
	res, ok := jobs[id]
	delete(jobs, id)
	jobMu.Unlock()
	w := current
	if w == nil || !ok {
		return
	}
	if res.detail != "" {
		w.appendLog(res.detail)
	}
	if res.err != nil {
		w.appendLog("エラー: " + res.err.Error())
	} else {
		w.appendLog("完了しました。")
	}
	w.busy = false
	w.setButtonsEnabled(true)
	// The job changed something in Windows: read the new state in the
	// background so the box shows it without freezing the window.
	w.loadStatus()
}

// ---------------------------------------------------------------- actions

func (w *window) applyAndSave() {
	mode := w.checkedMode()
	delay, err := ParseDelay(w.comboText())
	if err != nil {
		w.appendLog("エラー: " + err.Error())
		return
	}
	cfg := w.cfg
	cfg.AutoStartMode = mode
	cfg.AutoStartDelaySeconds = delay
	cfg.AutoStart = mode != config.AutoStartNone
	if err := cfg.Validate(); err != nil {
		w.appendLog("エラー: " + err.Error())
		return
	}
	if err := cfg.Save(); err != nil {
		w.appendLog("エラー: 設定を保存できません: " + err.Error())
		return
	}
	w.startJob("自動起動を「"+ModeLabel(mode)+"」に設定しています...", func() (string, error) {
		out, err := platform.ApplyAutoStart(mode, delay, w.launcher, w.root)
		if err != nil {
			return out, err
		}
		return out, nil
	})
}

func (w *window) registerService() {
	w.startJob("Windows サービス GuacWin を登録しています...", func() (string, error) {
		out, err := platform.InstallService(w.launcher, w.root)
		if err != nil {
			return out, err
		}
		start := "auto"
		if w.cfg.AutoStartMode == config.AutoStartBeforeLogonDelayed {
			start = "delayed-auto"
		}
		extra, serr := platform.SetServiceStartMode(start)
		out += extra
		if serr != nil {
			return out, serr
		}
		return out, nil
	})
}

func (w *window) startService() {
	w.startJob("Windows サービス GuacWin を開始しています...", func() (string, error) {
		out := ""
		st := platform.InspectAutoStart()
		if !st.ServiceRegistered {
			reg, err := platform.InstallService(w.launcher, w.root)
			out += reg
			if err != nil {
				return out, err
			}
		}
		st = platform.InspectAutoStart()
		if strings.EqualFold(st.ServiceState, "RUNNING") {
			return out + "サービスは既に実行中です。", nil
		}
		started, err := platform.StartServiceByName()
		out += started
		if err != nil {
			if strings.Contains(strings.ToUpper(started), "1056") {
				return out + "サービスは既に実行中です。", nil
			}
			return out, err
		}
		return out, nil
	})
}

func (w *window) stopService() {
	w.startJob("Windows サービス GuacWin を停止しています...", func() (string, error) {
		st := platform.InspectAutoStart()
		if !st.ServiceRegistered {
			return "サービス GuacWin は登録されていません。", nil
		}
		if strings.EqualFold(st.ServiceState, "STOPPED") {
			return "サービスは既に停止しています。", nil
		}
		out, err := platform.StopServiceByName()
		if err != nil && strings.Contains(strings.ToUpper(out), "1062") {
			return out + "サービスは既に停止しています。", nil
		}
		return out, err
	})
}

func (w *window) removeService() {
	w.startJob("Windows サービス GuacWin を解除しています...", func() (string, error) {
		st := platform.InspectAutoStart()
		if !st.ServiceRegistered {
			return "サービス GuacWin は登録されていません (解除する必要はありません)。", nil
		}
		out, err := platform.UninstallService()
		if err != nil {
			return out, err
		}
		if ModeNeedsService(w.cfg.AutoStartMode) {
			out += "\r\n注意: 設定は「ログオン前 (サービス)」のままです。「適用して保存」で別の方法に切り替えてください。"
		}
		return out, nil
	})
}

func (w *window) openConsole() {
	w.startJob("管理コンソールを開いています...", func() (string, error) {
		port := platform.DescribePort(w.cfg.ConsolePort)
		if port == "" {
			if err := platform.StartDetached(w.launcher, "console"); err != nil {
				return "", err
			}
			return "管理コンソールを起動しました: " + w.cfg.ConsoleURL(), nil
		}
		if err := platform.OpenBrowser(w.cfg.ConsoleURL()); err != nil {
			return "", err
		}
		return "管理コンソールをブラウザで開きました。", nil
	})
}

// ---------------------------------------------------------------- window proc

func wndProc(h syscall.Handle, message uint32, wParam, lParam uintptr) uintptr {
	w := current
	if w == nil {
		ret, _, _ := procDefWindowProc.Call(uintptr(h), uintptr(message), wParam, lParam)
		return ret
	}
	switch message {
	case wmCommand:
		switch int(wParam & 0xffff) {
		case idApply:
			w.applyAndSave()
		case idRegister:
			w.registerService()
		case idStart:
			w.startService()
		case idStop:
			w.stopService()
		case idRemove:
			w.removeService()
		case idOpenConsole:
			w.openConsole()
		case idReload:
			w.loadStatus()
		case idClose:
			procDestroyWindow.Call(uintptr(h))
		default:
			id := int(wParam & 0xffff)
			if id >= idModeNone && id < idModeNone+len(modes) {
				w.updateDelayEnabled()
			}
		}
		return 0
	case wmAppJobDone:
		finishJob(int(lParam))
		return 0
	case wmAppStatusDone:
		w.finishStatus(int(wParam))
		return 0
	case wmKeyDown:
		if wParam == vkReturn {
			// Enter behaves like the default button when the focus sits on the
			// apply button or a mode choice, not while another action button or
			// the delay box is focused.
			focused, _, _ := procGetFocus.Call()
			fh := syscall.Handle(focused)
			switch {
			case fh == w.controls[idApply]:
				w.applyAndSave()
				return 0
			case fh >= w.controls[idModeNone] && fh <= w.controls[idModeNone+len(modes)-1] && fh != 0:
				w.applyAndSave()
				return 0
			}
		}
	case wmClose:
		// Stop the window from starting new work, then close it. Any job still
		// running only posts a message back, so closing never waits for
		// sc.exe; the process ends with the message loop.
		w.closing = true
		procDestroyWindow.Call(uintptr(h))
		return 0
	case wmDestroy:
		w.closing = true
		current = nil
		if w.font != 0 {
			procDeleteObject.Call(uintptr(w.font))
			w.font = 0
		}
		if w.icon != 0 {
			procDestroyIcon.Call(uintptr(w.icon))
			w.icon = 0
		}
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProc.Call(uintptr(h), uintptr(message), wParam, lParam)
	return ret
}

// focusExistingWindow brings an already open settings window to the front and
// reports whether this start can stop. When a window exists but does not answer
// a message within a second, it is reported as hung and a new window is opened
// instead: a frozen window must never keep the user from reaching the settings.
func focusExistingWindow() (focused, hung bool) {
	name, err := syscall.UTF16PtrFromString(className)
	if err != nil {
		return false, false
	}
	hwnd, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(name)), 0)
	if hwnd == 0 {
		return false, false
	}
	var result uintptr
	ok, _, _ := procSendMessageTimout.Call(hwnd, wmNull, 0, 0, smtoAbortIfHung, 1000, uintptr(unsafe.Pointer(&result)))
	if ok == 0 {
		return false, true
	}
	procShowWindow.Call(hwnd, swRestore)
	procSetForeground.Call(hwnd)
	return true, false
}

// showError reports a problem before the window exists.
func showError(caption, text string) {
	capPtr, _ := syscall.UTF16PtrFromString(caption)
	txtPtr, _ := syscall.UTF16PtrFromString(text)
	procMessageBox.Call(0, uintptr(unsafe.Pointer(txtPtr)), uintptr(unsafe.Pointer(capPtr)), mbOK|mbIconError)
}
