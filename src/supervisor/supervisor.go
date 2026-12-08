// Package supervisor owns the two child processes GuacWin launches (the QEMU
// guacd appliance and the Tomcat instance that serves guacamole.war) and keeps
// the management console informed about their state.
//
// Start and Stop are always asynchronous: the HTTP handler returns immediately
// and the browser follows progress through the status endpoint and the log
// stream. A single mutex protects the state machine, so a second "start" while
// one is running is reported as busy instead of racing.
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"guacwin/src/config"
	"guacwin/src/guacproxy"
	"guacwin/src/guacxml"
	"guacwin/src/logbus"
	"guacwin/src/platform"
	"guacwin/src/session"
	"guacwin/src/tomcat"
	"guacwin/src/vm"
)

// State is the lifecycle state of a component or of the whole stack.
type State string

const (
	Stopped    State = "stopped"
	Starting   State = "starting"
	Restarting State = "restarting"
	Running    State = "running"
	Stopping   State = "stopping"
	Failed     State = "error"
)

// ErrBusy is returned when another start/stop operation is in flight.
var ErrBusy = errors.New("別の起動・停止処理を実行中です")

// ErrNotReady is returned when the runtime files are missing.
var ErrNotReady = errors.New("実行環境が未取得です")

// ComponentStatus is the public snapshot of one supervised process.
type ComponentStatus struct {
	Key    string    `json:"key"`
	Name   string    `json:"name"`
	State  State     `json:"state"`
	PID    int       `json:"pid"`
	Detail string    `json:"detail"`
	Since  time.Time `json:"since"`
	Uptime string    `json:"uptime"`
}

// Status is the public snapshot of the whole stack.
type Status struct {
	State          State           `json:"state"`
	Accel          string          `json:"accel"`
	Guacd          ComponentStatus `json:"guacd"`
	Tomcat         ComponentStatus `json:"tomcat"`
	GuacamoleURL   string          `json:"guacamoleUrl"`
	ConsoleURL     string          `json:"consoleUrl"`
	GuacdAddr      string          `json:"guacdAddr"`
	NetworkMode    string          `json:"networkMode"`
	GuestAddress   string          `json:"guestAddress,omitempty"`
	Network        NetworkState    `json:"network"`
	GuacdProbe     GuacdProbe      `json:"guacdProbe"`
	ApplianceReady bool            `json:"applianceReady"`
	RuntimeReady   bool            `json:"runtimeReady"`
	Busy           string          `json:"busy"`
	LastError      string          `json:"lastError"`
	UpdatedAt      time.Time       `json:"updatedAt"`
}

type component struct {
	key    string
	name   string
	state  State
	detail string
	pid    int
	since  time.Time
	proc   *platform.Process
	writer *logbus.Writer
}

// Supervisor supervises the stack.
type Supervisor struct {
	cfg *config.Config
	bus *logbus.Bus

	mu      sync.Mutex
	guacd   *component
	tomcat  *component
	op      string
	lastErr string
	accel   string

	// ctrlToken authenticates the appliance control channel of the current
	// QEMU run. It is passed on the kernel command line and rotated per start.
	ctrlToken string

	// netState is the appliance's own network report (address, gateway, DNS).
	// It is refreshed by the start sequence, the page poll and a background
	// watcher, so every page shows the address the guest holds right now.
	// netMu also guards netRefreshing, which keeps the page poll from starting a
	// second query while one is running.
	netMu         sync.Mutex
	netState      NetworkState
	netRefreshing bool
	netWatchStop  chan struct{}

	// tapLog remembers what QEMU said about the TAP adapter, so a start that
	// ends without a guest address can explain the real reason.
	tapLog *qemuTapLog

	// ctrlMu serialises use of the appliance control channel. QEMU's serial
	// socket accepts one client at a time, so a second query while the first
	// runs would fail instead of waiting.
	ctrlMu sync.Mutex

	// probe is the last answer test of the guacd endpoint, shown on the
	// dashboard so a refusal has a visible cause.
	probe GuacdProbe

	// debug is the temporary SSH server state; debugMu keeps it apart from mu
	// because the TTL timer and the console read it concurrently.
	debugMu    sync.Mutex
	debug      DebugSSH
	debugTimer *time.Timer

	// gw is the session gateway, present only while per-user session rules
	// need it. It owns the public Tomcat port while Tomcat listens on the
	// internal one.
	gw *guacproxy.Server
}

// New creates a supervisor in the stopped state.
func New(cfg *config.Config, bus *logbus.Bus) *Supervisor {
	now := time.Now()
	return &Supervisor{
		cfg: cfg,
		bus: bus,
		guacd: &component{
			key: "guacd", name: "guacd (QEMU アプライアンス)", state: Stopped,
			detail: "停止しています", since: now,
		},
		tomcat: &component{
			key: "tomcat", name: "Tomcat (guacamole.war)", state: Stopped,
			detail: "停止しています", since: now,
		},
	}
}

// Bus exposes the log bus (used by the console).
func (s *Supervisor) Bus() *logbus.Bus { return s.bus }

// Config exposes the configuration.
func (s *Supervisor) Config() *config.Config { return s.cfg }

// Start launches the stack unless an operation is already running.
func (s *Supervisor) Start() error {
	s.mu.Lock()
	if s.op != "" {
		s.mu.Unlock()
		return ErrBusy
	}
	s.op = "start"
	s.lastErr = ""
	s.mu.Unlock()

	go func() {
		defer s.finishOp()
		s.startAll()
	}()
	return nil
}

// Stop tears the stack down.
func (s *Supervisor) Stop() error {
	s.mu.Lock()
	if s.op != "" {
		s.mu.Unlock()
		return ErrBusy
	}
	s.op = "stop"
	s.mu.Unlock()

	go func() {
		defer s.finishOp()
		s.stopAll()
	}()
	return nil
}

// Restart stops and starts again.
func (s *Supervisor) Restart() error {
	s.mu.Lock()
	if s.op != "" {
		s.mu.Unlock()
		return ErrBusy
	}
	s.op = "restart"
	s.mu.Unlock()

	go func() {
		defer s.finishOp()
		s.stopAll()
		s.startAll()
	}()
	return nil
}

// WaitReady blocks until the stack is running or failed, or the timeout passes.
func (s *Supervisor) WaitReady(timeout time.Duration) Status {
	deadline := time.Now().Add(timeout)
	for {
		st := s.Status()
		if st.State == Running || st.State == Failed || st.State == Stopped && st.Busy == "" {
			return st
		}
		if time.Now().After(deadline) {
			return st
		}
		time.Sleep(400 * time.Millisecond)
	}
}

func (s *Supervisor) finishOp() {
	s.mu.Lock()
	s.op = ""
	s.mu.Unlock()
}

func (s *Supervisor) setState(c *component, state State, detail string) {
	s.mu.Lock()
	c.state = state
	c.detail = detail
	if state == Running || state == Stopped || state == Failed {
		c.since = time.Now()
		if state != Running {
			c.pid = 0
		}
	}
	s.mu.Unlock()
}

func (s *Supervisor) fail(c *component, err error) {
	s.bus.Addf("エラー: %s: %v", c.name, err)
	s.mu.Lock()
	c.state = Failed
	c.detail = err.Error()
	c.since = time.Now()
	s.lastErr = c.name + ": " + err.Error()
	s.mu.Unlock()
}

func (s *Supervisor) startAll() {
	// A temporary SSH connection left behind by a killed run must not survive
	// into this one; the guest RAM disk no longer has the server, so the entry
	// would only fail for the user later.
	s.CleanupDebugSSH()
	s.mu.Lock()
	s.ctrlToken = vm.NewControlToken()
	s.mu.Unlock()
	s.bus.Addf("[guacwin] スタックを起動します")
	if err := s.cfg.EnsureDirs(); err != nil {
		s.fail(s.guacd, err)
		return
	}

	// Load the session rules before anything binds a port: they decide
	// whether Tomcat keeps the public port or moves behind the gateway.
	if _, err := s.prepareSessionRules(); err != nil {
		s.fail(s.tomcat, err)
		return
	}

	// 0. Anything this installation left behind in an earlier run would hold the
	//    ports GuacWin needs. Clearing it first is what makes a restart work.
	//    An external guacd (VM disabled) may legitimately own its port, so the
	//    reclaim only runs for the appliance.
	if s.cfg.VM.Enabled {
		if s.cfg.Bridged() {
			// A bridged appliance owns no host port, so there is nothing to
			// reclaim on loopback. A stale QEMU still holds the TAP adapter;
			// QEMU fails with a clear message in that case.
			s.bus.Addf("[guacwin] 単独 IP モード: guacd の宛先は %s", s.GuacdEndpoint())
		} else if err := s.clearStaleProcesses("guacd", []int{s.cfg.VM.GuacdPort}); err != nil {
			s.fail(s.guacd, err)
			return
		}
	}

	// 1. guacd appliance
	if err := s.startGuacd(); err != nil {
		return
	}
	// The address is read once more in the background so a renewed DHCP lease
	// or a changed address becomes visible without a restart.
	s.startNetworkWatch()

	// 1b. The saved "keep SSH open" setting is applied before Tomcat starts,
	//     so the Guacamole connection exists as soon as the user can log in.
	s.restoreDebugSSH()

	// 2. Tomcat
	if err := s.startTomcat(); err != nil {
		return
	}
	url := s.cfg.GuacamoleURL()
	s.bus.Addf("[guacwin] Guacamole の応答を確認しています (%s)", url)
	if err := waitHTTPProcess(url, 240*time.Second, s.tomcatProc()); err != nil {
		if errors.Is(err, errProcessExited) {
			s.noteFailed(s.tomcat, err)
			return
		}
		s.fail(s.tomcat, err)
		return
	}
	s.setState(s.tomcat, Running, "Guacamole を配信中: "+url)
	s.bus.Addf("[guacwin] 起動が完了しました: %s", url)
}

// clearStaleProcesses removes GuacWin processes left over from an earlier run
// (or from a Windows service of the same installation) that still hold one of
// ports, and reports a port that some other program keeps.
func (s *Supervisor) clearStaleProcesses(label string, ports []int) error {
	dirs := []string{s.cfg.RuntimeBase()}
	if qemu := s.cfg.ResourcePath(s.cfg.VM.QemuExe); qemu != "" {
		dirs = append(dirs, filepath.Dir(qemu))
	}
	// Never touch the processes this supervisor started a moment ago: the
	// Tomcat step clears its ports while the guacd QEMU is already running.
	own := map[int]bool{os.Getpid(): true}
	s.mu.Lock()
	if s.guacd.proc != nil {
		own[s.guacd.proc.PID()] = true
	}
	if s.tomcat.proc != nil {
		own[s.tomcat.proc.PID()] = true
	}
	s.mu.Unlock()

	stale := platform.StaleGuacWinProcesses(ports, dirs)
	stopped := 0
	for _, proc := range stale {
		if own[proc.PID] {
			continue
		}
		s.bus.Addf("[guacwin] 前回の %s が残っています: %s。停止します", label, proc.String())
		if err := platform.TerminateProcess(proc.PID); err != nil {
			s.bus.Addf("[guacwin] 停止できませんでした: %v", err)
			continue
		}
		stopped++
	}
	if stopped > 0 {
		if err := waitPortsFree(ports, 10*time.Second); err != nil {
			return err
		}
		s.bus.Addf("[guacwin] ポート %s を解放しました", joinPorts(ports))
	}
	for _, port := range ports {
		if message := platform.DescribePort(port); message != "" {
			return fmt.Errorf("%s。使用中のプロセスを終了してから再試行してください", message)
		}
	}
	return nil
}

// noteFailed keeps the detail watch() recorded but mirrors the failure into
// LastError with the component name, without a second log line.
func (s *Supervisor) noteFailed(c *component, err error) {
	s.mu.Lock()
	if c.state != Failed {
		c.state = Failed
		c.since = time.Now()
	}
	s.lastErr = c.name + ": " + strings.TrimSpace(err.Error())
	s.mu.Unlock()
}

// waitPortsFree waits until nothing listens on any of ports.
func waitPortsFree(ports []int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		busy := ""
		for _, port := range ports {
			conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 500*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				busy = strconv.Itoa(port)
				break
			}
		}
		if busy == "" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("ポート %s が %0.0f 秒たっても解放されません", busy, timeout.Seconds())
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// joinPorts renders port numbers for a log line.
func joinPorts(ports []int) string {
	out := ""
	for i, port := range ports {
		if i > 0 {
			out += ", "
		}
		out += strconv.Itoa(port)
	}
	return out
}

func (s *Supervisor) startGuacd() error {
	cfg := s.cfg
	if !cfg.VM.Enabled {
		addr := cfg.GuacdAddress()
		if waitTCP(addr, 3*time.Second) {
			s.setState(s.guacd, Running, "外部 guacd に接続: "+addr)
			s.bus.Addf("[guacwin] 外部 guacd (%s) を使用します", addr)
			return nil
		}
		err := fmt.Errorf("外部 guacd (%s) に接続できません", addr)
		s.fail(s.guacd, err)
		return err
	}

	if !vm.Ready(cfg) {
		err := fmt.Errorf("guacd アプライアンスが未作成です。`guacwin vm prepare` を実行してください")
		s.fail(s.guacd, err)
		return err
	}
	// An appliance built by an older GuacWin still runs that version's guest
	// init, so the network bring-up fixes and the temporary SSH would never
	// reach the user. Rebuild it once, and keep the old image if that fails
	// (offline machines can still start).
	if st := vm.Inspect(cfg); st.Stale {
		s.bus.Addf("[guacwin] アプライアンスが古いため作り直します (旧 %s / 新 %s)",
			orUnknownVersion(st.Version), st.WantVersion)
		s.setState(s.guacd, Starting, "guacd アプライアンスを更新しています")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		p := vm.Preparer{Cfg: cfg, Log: s.bus.Addf}
		if err := p.Prepare(ctx); err != nil {
			s.bus.Addf("[guacwin] アプライアンスの更新に失敗しました: %v (既存のイメージで続行します)", err)
		} else {
			s.bus.Addf("[guacwin] アプライアンスを更新しました (%s)", st.WantVersion)
		}
		cancel()
	}
	qemu := cfg.ResourcePath(cfg.VM.QemuExe)
	if _, err := os.Stat(qemu); err != nil {
		err := fmt.Errorf("QEMU が見つかりません: %s", qemu)
		s.fail(s.guacd, err)
		return err
	}
	version, err := vm.VerifyQemu(qemu)
	if err != nil {
		err = fmt.Errorf("%w\nruntime\\qemu に SDL3.dll とファームウェア (bios-256k.bin) があるか確認するか、scripts\\fetch-runtime.ps1 を再実行してください", err)
		s.fail(s.guacd, err)
		return err
	}
	s.bus.Addf("[guacwin] %s", version)

	detected := ""
	if cfg.VM.Accel == "auto" {
		detected = vm.DetectAccel(qemu)
	}
	plan := vm.AccelPlan(cfg.VM.Accel, detected)
	s.bus.Addf("[guacwin] ネットワーク: %s", cfg.NetworkSummary())
	// The single IP mode depends on an adapter QEMU can open. Check it here:
	// a name QEMU cannot match used to produce a five minute wait for DHCP.
	if err := s.tapPreflight(); err != nil {
		s.fail(s.guacd, err)
		return err
	}

	var lastErr error
	for i, accel := range plan {
		if err := s.launchQemu(qemu, accel); err != nil {
			return err
		}
		// In bridged DHCP mode the address is known only after the guest
		// configured its interface, so it is asked for over the control
		// channel (which works even when the guest network is broken).
		timeout := 300 * time.Second
		if i+1 < len(plan) {
			timeout = 90 * time.Second
		}
		if err := s.resolveGuestAddress(timeout); err != nil {
			lastErr = err
			if errors.Is(err, errProcessExited) {
				s.noteFailed(s.guacd, err)
				return err
			}
			s.fail(s.guacd, err)
			return err
		}
		addr := s.GuacdEndpoint()
		s.bus.Addf("[guacwin] guacd の応答を確認しています (%s)", addr)
		err := s.waitGuacd(addr, timeout, s.guacdProc())
		if err == nil {
			s.setState(s.guacd, Running, fmt.Sprintf("%s で guacd が応答中", addr))
			s.bus.Addf("[guacwin] guacd が応答しました (accel=%s, %s)", accel, addr)
			s.ProbeGuacdNow()
			return nil
		}
		lastErr = err
		if i+1 < len(plan) && errors.Is(err, errProcessExited) {
			// Some embedded Windows images and virtual machines have the WHPX
			// API but cannot use it. Retrying with TCG keeps Guacamole working
			// instead of stopping at "QEMU が終了しました".
			s.bus.Addf("[guacwin] accel=%s で QEMU を起動できませんでした。accel=tcg に切り替えて再試行します", accel)
			s.resetForRetry(s.guacd)
			continue
		}
		break
	}
	if hint := s.tapHint(); hint != "" {
		s.bus.Addf("[guacwin] %s", hint)
		if lastErr != nil {
			lastErr = fmt.Errorf("%w\n%s", lastErr, hint)
		}
	}
	if errors.Is(lastErr, errProcessExited) {
		// watch() already logged the exit and stored the detail; do not repeat
		// it, just stop the start sequence here.
		s.noteFailed(s.guacd, lastErr)
		return lastErr
	}
	s.fail(s.guacd, lastErr)
	return lastErr
}

// launchQemu starts the appliance once with one accelerator.
func (s *Supervisor) launchQemu(qemu, accel string) error {
	cfg := s.cfg
	s.mu.Lock()
	s.accel = accel
	s.mu.Unlock()

	s.bus.Addf("[guacwin] QEMU を起動します (accel=%s, %d MB, %d vCPU)", accel, cfg.VM.MemoryMB, cfg.VM.CPUs)
	s.setState(s.guacd, Starting, "QEMU を起動しています")

	w := logbus.NewWriter(s.bus, "guacd | ")
	tapLog := newQemuTapLog(w)
	s.ensureDebugPorts()
	s.mu.Lock()
	s.tapLog = tapLog
	s.mu.Unlock()
	s.mu.Lock()
	token := s.ctrlToken
	s.mu.Unlock()
	args := vm.ArgsWithToken(cfg, accel, token)
	p, err := platform.Start("qemu", cfg.VMDir(), os.Environ(), tapLog, tapLog, qemu, args...)
	if err != nil {
		s.fail(s.guacd, fmt.Errorf("QEMU を起動できません: %w", err))
		return err
	}
	s.mu.Lock()
	s.guacd.proc = p
	s.guacd.pid = p.PID()
	s.guacd.writer = w
	s.guacd.state = Starting
	s.guacd.detail = fmt.Sprintf("QEMU PID %d を起動しました", p.PID())
	s.mu.Unlock()
	s.bus.Addf("[guacwin] QEMU PID %d", p.PID())
	go s.watch(s.guacd, p, w)
	return nil
}

// resetForRetry clears the failed state a previous attempt left behind so the
// next accelerator starts from a clean "starting" state.
func (s *Supervisor) resetForRetry(c *component) {
	s.mu.Lock()
	c.state = Starting
	c.detail = "別のアクセラレータで再試行しています"
	c.pid = 0
	c.proc = nil
	c.since = time.Now()
	s.lastErr = ""
	s.mu.Unlock()
}

// checkUserMapping warns about connection names the Guacamole client cannot
// encode, and releases the security=nla that GuacWin 1.1.7 and older wrote into
// every new RDP connection.
//
// A server that does not accept NLA (xrdp, a Windows host with NLA off, macOS)
// closes such a connection in under a second with "Security negotiation failed
// (wrong security type?)". With the parameter gone, FreeRDP negotiates and still
// uses NLA whenever the server requires it, so nothing is lost where NLA does
// work. Any other explicit value (nla-ext, tls, rdp, vmconnect) is left alone.
func (s *Supervisor) checkUserMapping(cfg *config.Config) {
	m, err := guacxml.Load(cfg.UserMappingPath())
	if err != nil {
		return
	}
	for _, line := range m.NameIssueLines() {
		s.bus.Addf("[guacwin] 警告: %s", line)
	}
	changed := m.ReleasePinnedNLA()
	if len(changed) == 0 {
		return
	}
	if err := m.Save(cfg.UserMappingPath()); err != nil {
		s.bus.Addf("[guacwin] 警告: 接続 %s のセキュリティモードを既定に戻せませんでした: %v",
			strings.Join(changed, ", "), err)
		return
	}
	for _, name := range changed {
		s.bus.Addf("[guacwin] 接続 %q のセキュリティモードを NLA 固定から「既定 (サーバーとネゴシエーション)」に戻しました", name)
	}
}

func (s *Supervisor) startTomcat() error {
	cfg := s.cfg
	s.setState(s.tomcat, Starting, "Tomcat を準備しています")
	// A java.exe left behind by an earlier run keeps 38080 and 38005 busy; stop
	// it before Tomcat tries to bind.
	if err := s.clearStaleProcesses("java", []int{cfg.Tomcat.Port, cfg.TomcatHTTPPort(), cfg.Tomcat.ShutdownPort}); err != nil {
		s.fail(s.tomcat, err)
		return err
	}
	if err := tomcat.Prepare(cfg, func(f string, a ...any) { s.bus.Addf("[guacwin] "+f, a...) }); err != nil {
		s.fail(s.tomcat, err)
		return err
	}
	// guacamole.properties must name the guacd GuacWin runs. In NAT mode that is
	// 127.0.0.1:<host forward>; in bridged mode it is the appliance's own LAN
	// address. Without this a mode change left Guacamole dialling the old
	// address and every connection failed.
	if cfg.VM.Enabled {
		host, port := s.guacdEndpoint()
		changed, warning := tomcat.SyncGuacdEndpoint(cfg, host, port)
		if warning != "" {
			s.bus.Addf("[guacwin] 警告: %s", warning)
		}
		if changed {
			s.bus.Addf("[guacwin] guacamole.properties の guacd 接続先を %s:%d に更新しました", host, port)
		}
	}
	// The Guacamole client cannot encode a connection name with Japanese in it;
	// warn at every start so an existing user-mapping.xml is noticed even when
	// the console is never opened.
	s.checkUserMapping(cfg)
	cmd, err := tomcat.Command(cfg)
	if err != nil {
		s.fail(s.tomcat, err)
		return err
	}
	s.bus.Addf("[guacwin] Tomcat を起動します (port %d, heap %d MB)", cfg.Tomcat.Port, cfg.Tomcat.HeapMB)
	w := logbus.NewWriter(s.bus, "tomcat | ")
	p, err := platform.Start("tomcat", cmd.Dir, cmd.Env, w, w, cmd.Exe, cmd.Args...)
	if err != nil {
		s.fail(s.tomcat, fmt.Errorf("Tomcat を起動できません: %w", err))
		return err
	}
	s.mu.Lock()
	s.tomcat.proc = p
	s.tomcat.pid = p.PID()
	s.tomcat.writer = w
	s.tomcat.state = Starting
	s.tomcat.detail = fmt.Sprintf("java PID %d を起動しました", p.PID())
	s.mu.Unlock()
	s.bus.Addf("[guacwin] java PID %d", p.PID())
	go s.watch(s.tomcat, p, w)

	if err := s.startSessionGateway(cfg); err != nil {
		s.fail(s.tomcat, err)
		return err
	}
	return nil
}

// prepareSessionRules loads guacwin-session-timeouts.json, keeps
// api-session-timeout in step with it and decides the Tomcat port.
func (s *Supervisor) prepareSessionRules() (*session.Store, error) {
	store, err := s.cfg.SessionStore()
	if err != nil {
		// A broken file must not stop Guacamole: the standard rule still works.
		s.bus.Addf("[guacwin] 警告: セッション期限の設定を読み取れません (%v)。標準の設定で続行します", err)
	}
	if err := s.cfg.SyncSessionTimeout(store); err != nil {
		s.bus.Addf("[guacwin] 警告: guacamole.properties にセッション期限を書き込めません: %v", err)
	}
	if !store.RequiresGateway() {
		s.cfg.SetTomcatHTTPPort(0)
		s.bus.Addf("[guacwin] ログインセッションの期限: %s (全ユーザー共通)", standardLabel(store))
		return store, nil
	}
	internal := s.cfg.InternalTomcatPort()
	if internal == s.cfg.Tomcat.Port || internal < 1 || internal > 65535 {
		return store, fmt.Errorf("セッションゲートウェイ用の内部ポートを決められません (Tomcat ポート %d)", s.cfg.Tomcat.Port)
	}
	for _, taken := range []int{s.cfg.ConsolePort, s.cfg.Tomcat.ShutdownPort, s.cfg.VM.GuacdPort} {
		if internal == taken {
			return store, fmt.Errorf("セッションゲートウェイの内部ポート %d が他の設定と重なります。Tomcat ポートを変更してください", internal)
		}
	}
	s.cfg.SetTomcatHTTPPort(internal)
	s.bus.Addf("[guacwin] ログインセッションの期限: 標準 %s、個別設定 %d 人", standardLabel(store), len(store.Usernames()))
	s.bus.Addf("[guacwin] セッションゲートウェイ: %s -> Tomcat %d (個別期限を適用します)", s.cfg.SessionGatewayListen(), internal)
	return store, nil
}

func standardLabel(store *session.Store) string {
	if store.StandardMinutes() == 0 {
		return "無期限"
	}
	return fmt.Sprintf("%d 分", store.StandardMinutes())
}

// startSessionGateway opens the public port and forwards to Tomcat on the
// internal port when the rules need per-user enforcement.
func (s *Supervisor) startSessionGateway(cfg *config.Config) error {
	if cfg.TomcatHTTPPort() == cfg.Tomcat.Port {
		return nil
	}
	store, err := cfg.SessionStore()
	if err != nil {
		s.bus.Addf("[guacwin] 警告: セッション期限の設定を読み直せません: %v", err)
	}
	gw, err := guacproxy.New(guacproxy.Options{
		Listen: cfg.SessionGatewayListen(),
		Target: cfg.SessionGatewayTarget(),
		Rules:  store,
		Logf:   s.bus.Addf,
	})
	if err != nil {
		return err
	}
	if err := gw.Start(); err != nil {
		return err
	}
	s.mu.Lock()
	s.gw = gw
	s.mu.Unlock()
	return nil
}

// stopSessionGateway closes the public port again.
func (s *Supervisor) stopSessionGateway() {
	s.mu.Lock()
	gw := s.gw
	s.gw = nil
	s.mu.Unlock()
	if gw != nil {
		if err := gw.Close(); err != nil {
			s.bus.Addf("[guacwin] セッションゲートウェイの停止に失敗しました: %v", err)
		}
	}
}

// watch records an unexpected exit.
func (s *Supervisor) watch(c *component, p *platform.Process, w *logbus.Writer) {
	<-p.Done()
	w.Flush()
	s.mu.Lock()
	stopping := c.state == Stopping
	stillCurrent := c.proc == p
	if stillCurrent {
		c.proc = nil
	}
	s.mu.Unlock()
	if !stillCurrent {
		return
	}
	code := p.ExitCode()
	if stopping {
		s.setState(c, Stopped, "停止しました")
		s.bus.Addf("[guacwin] %s を停止しました (終了コード %d)", c.name, code)
		return
	}
	err := p.Err()
	detail := fmt.Sprintf("予期せず終了しました (終了コード %d)", code)
	if err != nil {
		detail = fmt.Sprintf("予期せず終了しました: %v", err)
	}
	s.bus.Addf("[guacwin] %s が%s", c.name, detail)
	s.mu.Lock()
	c.state = Failed
	c.detail = detail
	c.since = time.Now()
	s.lastErr = c.name + ": " + detail
	s.mu.Unlock()
}

func (s *Supervisor) stopAll() {
	s.bus.Addf("[guacwin] スタックを停止します")
	s.stopNetworkWatch()
	s.netMu.Lock()
	s.netState = NetworkState{}
	s.netMu.Unlock()
	// Close the temporary SSH before QEMU goes away, so the guest password
	// stops working and the Guacamole entry disappears with it.
	if s.debugActive() {
		if err := s.DisableDebugSSH(); err != nil {
			s.bus.Addf("[guacwin] 一時 SSH の後処理で警告: %v", err)
		}
	}
	// The gateway owns the public port; drop it first so a new start can bind
	// it again immediately.
	s.stopSessionGateway()
	s.cfg.SetTomcatHTTPPort(0)

	s.mu.Lock()
	tomcatProc := s.tomcat.proc
	guacdProc := s.guacd.proc
	s.mu.Unlock()

	if tomcatProc != nil && tomcatProc.Running() {
		s.setState(s.tomcat, Stopping, "Tomcat を停止しています")
		if err := tomcat.Shutdown(s.cfg, 3*time.Second); err != nil {
			s.bus.Addf("[guacwin] Tomcat の停止要求を送れませんでした (%v)。プロセスを終了します", err)
		}
		if err := tomcatProc.Stop(20 * time.Second); err != nil {
			s.bus.Addf("[guacwin] Tomcat の停止に失敗しました: %v", err)
		}
	}
	if guacdProc != nil && guacdProc.Running() {
		s.setState(s.guacd, Stopping, "QEMU を停止しています")
		if err := guacdProc.Stop(8 * time.Second); err != nil {
			s.bus.Addf("[guacwin] QEMU の停止に失敗しました: %v", err)
		}
	}

	s.mu.Lock()
	if s.tomcat.proc == nil {
		s.tomcat.state = Stopped
		s.tomcat.detail = "停止しています"
		s.tomcat.pid = 0
		s.tomcat.since = time.Now()
	}
	if s.guacd.proc == nil {
		s.guacd.state = Stopped
		s.guacd.detail = "停止しています"
		s.guacd.pid = 0
		s.guacd.since = time.Now()
	}
	s.mu.Unlock()
	s.bus.Addf("[guacwin] 停止しました")
}

// StopSync stops everything and waits (used on shutdown of the console).
func (s *Supervisor) StopSync(timeout time.Duration) {
	_ = s.Stop()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st := s.Status()
		if st.State == Stopped {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Status returns a consistent snapshot.
func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	comp := func(c *component) ComponentStatus {
		out := ComponentStatus{
			Key: c.key, Name: c.name, State: c.state, PID: c.pid, Detail: c.detail, Since: c.since,
		}
		if c.state == Running || c.state == Starting {
			out.Uptime = humanDuration(now.Sub(c.since))
		}
		return out
	}
	st := Status{
		Guacd:          comp(s.guacd),
		Tomcat:         comp(s.tomcat),
		GuacamoleURL:   s.cfg.GuacamoleURL(),
		ConsoleURL:     s.cfg.ConsoleURL(),
		GuacdAddr:      s.GuacdEndpoint(),
		NetworkMode:    s.cfg.NetworkModeValue(),
		GuestAddress:   s.GuestAddress(),
		Network:        s.NetworkState(),
		GuacdProbe:     s.probe,
		ApplianceReady: vm.Ready(s.cfg),
		RuntimeReady:   tomcat.Ready(s.cfg),
		Busy:           s.op,
		LastError:      s.lastErr,
		Accel:          s.accel,
		UpdatedAt:      now,
	}
	switch {
	case s.op == "stop":
		st.State = Stopping
	case s.op == "restart":
		st.State = Restarting
	case s.op != "":
		st.State = Starting
	case s.tomcat.state == Running && s.guacd.state == Running:
		st.State = Running
	case s.tomcat.state == Failed || s.guacd.state == Failed:
		st.State = Failed
	case s.tomcat.state == Starting || s.guacd.state == Starting:
		st.State = Starting
	default:
		st.State = Stopped
	}
	return st
}

func (s *Supervisor) guacdProc() *platform.Process {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.guacd.proc
}

func (s *Supervisor) tomcatProc() *platform.Process {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tomcat.proc
}

// errProcessExited means the supervised process died before it answered.
var errProcessExited = errors.New("プロセスが終了しました")

// waitTCPProcess waits until addr accepts a connection while the process p is
// still alive. A connection that succeeds because some other program holds the
// port is not enough: if p has exited, the wait fails at once with
// errProcessExited, and the caller reports the real reason instead of waiting
// out a five minute timeout.
func waitTCPProcess(addr string, timeout time.Duration, p *platform.Process) error {
	deadline := time.Now().Add(timeout)
	for {
		if p != nil && !p.Running() {
			return fmt.Errorf("%w: %s", errProcessExited, exitDetail(p))
		}
		conn, err := net.DialTimeout("tcp", addr, 1*time.Second)
		if err == nil {
			_ = conn.Close()
			// The port answered; make sure the answer came from a stack that is
			// still ours before declaring success.
			if p == nil || p.Running() {
				return nil
			}
			return fmt.Errorf("%w: %s", errProcessExited, exitDetail(p))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s で応答がありません (%.0f 秒待機)", addr, timeout.Seconds())
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// waitHTTPProcess is waitTCPProcess for an HTTP endpoint.
func waitHTTPProcess(url string, timeout time.Duration, p *platform.Process) error {
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(timeout)
	for {
		if p != nil && !p.Running() {
			return fmt.Errorf("%w: %s", errProcessExited, exitDetail(p))
		}
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 400 && (p == nil || p.Running()) {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s で応答がありません", url)
		}
		time.Sleep(time.Second)
	}
}

// exitDetail renders why a process ended.
func exitDetail(p *platform.Process) string {
	if p == nil {
		return "プロセスがありません"
	}
	if err := p.Err(); err != nil {
		return err.Error()
	}
	return fmt.Sprintf("終了コード %d", p.ExitCode())
}

// waitTCP polls addr until something listens on it (used for an external guacd).
func waitTCP(addr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, 1*time.Second)
		if err == nil {
			_ = conn.Close()
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func humanDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Seconds())
	switch {
	case sec < 60:
		return strconv.Itoa(sec) + " 秒"
	case sec < 3600:
		return fmt.Sprintf("%d 分 %d 秒", sec/60, sec%60)
	default:
		return fmt.Sprintf("%d 時間 %d 分", sec/3600, (sec%3600)/60)
	}
}
