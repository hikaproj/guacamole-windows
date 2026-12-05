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
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"guacwin/src/config"
	"guacwin/src/logbus"
	"guacwin/src/platform"
	"guacwin/src/tomcat"
	"guacwin/src/vm"
)

// State is the lifecycle state of a component or of the whole stack.
type State string

const (
	Stopped  State = "stopped"
	Starting State = "starting"
	Running  State = "running"
	Stopping State = "stopping"
	Failed   State = "error"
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
	s.bus.Addf("[guacwin] スタックを起動します")
	if err := s.cfg.EnsureDirs(); err != nil {
		s.fail(s.guacd, err)
		return
	}

	// 1. guacd appliance
	if err := s.startGuacd(); err != nil {
		return
	}
	addr := s.cfg.GuacdAddress()
	s.bus.Addf("[guacwin] guacd の待ち受けを確認しています (%s)", addr)
	wait := 300 * time.Second // 初回起動では guacamole-server の導入に時間がかかる
	if !waitTCP(addr, wait, s.guacdDone()) {
		s.fail(s.guacd, fmt.Errorf("%s で応答がありません (%.0f 秒待機)", addr, wait.Seconds()))
		return
	}
	s.setState(s.guacd, Running, fmt.Sprintf("127.0.0.1:%d で待ち受け中", s.cfg.VM.GuacdPort))
	s.bus.Addf("[guacwin] guacd が応答しました")

	// 2. Tomcat
	if err := s.startTomcat(); err != nil {
		return
	}
	url := s.cfg.GuacamoleURL()
	s.bus.Addf("[guacwin] Guacamole の応答を確認しています (%s)", url)
	if !waitHTTP(url, 240*time.Second, s.tomcatDone()) {
		s.fail(s.tomcat, fmt.Errorf("%s で応答がありません", url))
		return
	}
	s.setState(s.tomcat, Running, "Guacamole を配信中: "+url)
	s.bus.Addf("[guacwin] 起動が完了しました: %s", url)
}

func (s *Supervisor) startGuacd() error {
	cfg := s.cfg
	if !cfg.VM.Enabled {
		addr := cfg.GuacdAddress()
		if waitTCP(addr, 3*time.Second, nil) {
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

	accel := cfg.VM.Accel
	if accel == "auto" {
		accel = vm.DetectAccel(qemu)
	}
	s.mu.Lock()
	s.accel = accel
	s.mu.Unlock()

	s.bus.Addf("[guacwin] QEMU を起動します (accel=%s, %d MB, %d vCPU)", accel, cfg.VM.MemoryMB, cfg.VM.CPUs)
	s.setState(s.guacd, Starting, "QEMU を起動しています")

	w := logbus.NewWriter(s.bus, "guacd | ")
	args := vm.Args(cfg, accel)
	p, err := platform.Start("qemu", cfg.VMDir(), os.Environ(), w, w, qemu, args...)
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

func (s *Supervisor) startTomcat() error {
	cfg := s.cfg
	s.setState(s.tomcat, Starting, "Tomcat を準備しています")
	if err := tomcat.Prepare(cfg, func(f string, a ...any) { s.bus.Addf("[guacwin] "+f, a...) }); err != nil {
		s.fail(s.tomcat, err)
		return err
	}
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
	return nil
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
		GuacdAddr:      s.cfg.GuacdAddress(),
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

func (s *Supervisor) guacdDone() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.guacd.proc == nil {
		return nil
	}
	return s.guacd.proc.Done()
}

func (s *Supervisor) tomcatDone() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tomcat.proc == nil {
		return nil
	}
	return s.tomcat.proc.Done()
}

// waitTCP polls addr until something listens on it.
func waitTCP(addr string, timeout time.Duration, abort <-chan struct{}) bool {
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, 1*time.Second)
		if err == nil {
			_ = conn.Close()
			return true
		}
		if abort != nil {
			select {
			case <-abort:
				return false
			default:
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// waitHTTP polls url until it answers with any 2xx/3xx status.
func waitHTTP(url string, timeout time.Duration, abort <-chan struct{}) bool {
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(timeout)
	for {
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 400 {
				return true
			}
		}
		if abort != nil {
			select {
			case <-abort:
				return false
			default:
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Second)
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
