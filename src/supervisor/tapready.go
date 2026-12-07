package supervisor

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"

	"guacwin/src/config"
	"guacwin/src/tapdrv"
)

// This file checks the Windows side of the single IP mode before QEMU is
// started.
//
// Without the check the failure is silent and late: QEMU starts, its tap
// backend cannot open the adapter, the guest never gets an address, and the
// start ends five minutes later with "アプライアンスが DHCP のアドレスを取得
// できませんでした" — which blames DHCP for a name mismatch. The reasons that
// actually happen on Windows are checked here, each with the command that fixes
// it.

// tapProblem is one finding about the configured TAP adapter. Fatal means QEMU
// cannot use the adapter at all, so starting would only wait for a network that
// can never appear; a warning is something the person should still fix, but the
// start is worth trying (a bridge can be built while the appliance runs, and a
// machine may have a bridge that could not be detected).
type tapProblem struct {
	Fatal   bool
	Message string
}

// evaluateTAP judges the configured adapter against what Windows reports.
func evaluateTAP(cfg *config.Config, report tapdrv.NetworkReport, listErr error) []tapProblem {
	name := ""
	if cfg != nil {
		name = strings.TrimSpace(cfg.VM.TapAdapter)
	}
	suggested := tapdrv.SuggestedAdapterName(report.Adapters)

	if name == "" {
		if len(report.Adapters) > 0 {
			return []tapProblem{{Fatal: true, Message: fmt.Sprintf(
				"単独 IP モードの TAP アダプター名が空です。検出した TAP アダプター: %s。設定画面か 'guacwin network bridged --tap \"%s\" --ip-mode dhcp' で指定してください",
				tapdrv.Names(report.Adapters), report.Adapters[0].Name)}}
		}
		return []tapProblem{{Fatal: true, Message: "単独 IP モードの TAP アダプター名が空です。" +
			"TAP ドライバを導入し ('guacwin network install-tap')、設定画面で TAP アダプター名を指定してください"}}
	}

	var problems []tapProblem
	if !tapdrv.QEMUSafeName(name) {
		problems = append(problems, tapProblem{Fatal: true, Message: fmt.Sprintf(
			"TAP アダプター名 %q は日本語などの文字を含むため QEMU が開けません "+
				"(QEMU は接続名を ANSI コードページで読み取り、UTF-8 の引数と比較するため一致しません)。"+
				"'guacwin network tap-rename' で %q に変更し、設定の TAP アダプター名も同じ名前にしてください",
			name, suggested)})
	}

	found := false
	switch {
	case listErr == nil && len(report.Adapters) == 0:
		problems = append(problems, tapProblem{Fatal: true, Message: "TAP アダプターが 1 つも見つかりません。" +
			"'guacwin network install-tap' で OpenVPN 公式の TAP-Windows ドライバを導入してください"})
	case listErr == nil:
		for _, a := range report.Adapters {
			if strings.EqualFold(strings.TrimSpace(a.Name), name) {
				found = true
				break
			}
		}
		if !found {
			problems = append(problems, tapProblem{Fatal: true, Message: fmt.Sprintf(
				"設定の TAP アダプター %q が見つかりません。検出した TAP アダプター: %s。"+
					"設定画面の TAP アダプター名を検出した名前に合わせてください", name, tapdrv.Names(report.Adapters))})
		}
	case listErr != nil && !errorsIsUnsupported(listErr):
		problems = append(problems, tapProblem{Message: fmt.Sprintf("TAP アダプターを検出できませんでした: %v", listErr)})
	}

	// The bridge warning only makes sense for an adapter that exists and only
	// when Windows could be asked about bridges at all (Windows 8 and later).
	if listErr == nil && found && report.BridgeKnown && !report.Bridged(name) {
		problems = append(problems, tapProblem{Message: fmt.Sprintf(
			"TAP アダプター %q は Windows のネットワーク ブリッジに入っていません。"+
				"このままでは QEMU は起動してもアプライアンスが LAN に出られず、DHCP の応答もありません。"+
				"「ネットワーク接続」(ncpa.cpl) で TAP アダプターと物理 NIC を選び、「ブリッジ接続」にしてください",
			name)})
	}
	return problems
}

// errorsIsUnsupported keeps the ErrUnsupported check out of the caller while
// letting evaluateTAP stay free of the errors package's name.
func errorsIsUnsupported(err error) bool {
	return err != nil && err == tapdrv.ErrUnsupported
}

// tapPreflight asks Windows about the configured adapter and reports what it
// found. A fatal problem stops the start with the reason, because waiting for a
// network QEMU cannot reach only wastes the five minute timeout.
func (s *Supervisor) tapPreflight() error {
	cfg := s.cfg
	if !cfg.VM.Enabled || !cfg.Bridged() {
		return nil
	}
	if err := cfg.Validate(); err != nil {
		s.bus.Addf("[guacwin] 単独 IP モードの設定に問題があります: %v", err)
		return err
	}
	report, err := tapdrv.Network()
	var fatal error
	for _, p := range evaluateTAP(cfg, report, err) {
		if p.Fatal {
			s.bus.Addf("[guacwin] %s", p.Message)
			if fatal == nil {
				fatal = fmt.Errorf("%s", p.Message)
			}
			continue
		}
		s.bus.Addf("[guacwin] 注意: %s", p.Message)
	}
	return fatal
}

// qemuTapLog forwards QEMU's output to the console log and remembers the last
// line in which QEMU said it could not open the TAP adapter
// ("tap: Could not open 'イーサネット 2'"). QEMU keeps running after that line
// (the VM simply has no network), so the line is the only evidence of why the
// appliance never gets an address.
type qemuTapLog struct {
	inner io.Writer

	mu   sync.Mutex
	line string
	rest []byte
}

// newQemuTapLog wraps the console log writer.
func newQemuTapLog(inner io.Writer) *qemuTapLog {
	return &qemuTapLog{inner: inner}
}

func (w *qemuTapLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	data := append(w.rest, p...)
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSpace(string(data[:i]))
		data = data[i+1:]
		if isTAPFailure(line) {
			w.line = line
		}
	}
	w.rest = data
	if len(w.rest) > 4096 {
		w.rest = w.rest[len(w.rest)-4096:]
	}
	w.mu.Unlock()
	return w.inner.Write(p)
}

// Failure returns the last TAP failure line, or an empty string.
func (w *qemuTapLog) Failure() string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.line
}

// isTAPFailure reports whether a QEMU output line says the tap backend could not
// open its adapter.
func isTAPFailure(line string) bool {
	lower := strings.ToLower(line)
	if !strings.Contains(lower, "could not open") && !strings.Contains(lower, "failed to open") {
		return false
	}
	return strings.Contains(lower, "tap")
}

// tapHint explains a tap open failure QEMU reported, so the console log and the
// error message point at the adapter name instead of at DHCP.
func (s *Supervisor) tapHint() string {
	s.mu.Lock()
	w := s.tapLog
	s.mu.Unlock()
	line := w.Failure()
	if line == "" {
		return ""
	}
	if line != "" && strings.Contains(line, "\\") {
		// Keep a Windows path readable in the log line.
		line = strings.ReplaceAll(line, "\\", "\\")
	}
	return fmt.Sprintf("QEMU が TAP アダプターを開けませんでした: %s\n"+
		"接続名が半角英数字か確認してください (日本語の名前は QEMU が開けません)。"+
		"'guacwin network tap-adapters' で検出した名前を設定し、必要なら 'guacwin network tap-rename' で変更してください", line)
}
