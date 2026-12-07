package supervisor

import (
	"strings"
	"testing"

	"guacwin/src/config"
	"guacwin/src/tapdrv"
)

// bridgedConfig is a configuration in the single IP mode with one adapter name.
func bridgedConfig(t *testing.T, tap string) *config.Config {
	t.Helper()
	cfg := config.Default(t.TempDir())
	cfg.VM.NetworkMode = config.NetworkBridged
	cfg.VM.TapAdapter = tap
	cfg.VM.IPMode = config.IPModeDHCP
	return cfg
}

// TestEvaluateTAPAcceptsAWorkingAdapter covers the healthy case: the name is
// ASCII and Windows reports it as a member of a bridge.
func TestEvaluateTAPAcceptsAWorkingAdapter(t *testing.T) {
	cfg := bridgedConfig(t, "GuacWin-TAP")
	report := tapdrv.NetworkReport{
		Adapters:    []tapdrv.Adapter{{Name: "GuacWin-TAP", Description: "TAP-Windows Adapter V9"}},
		Bridges:     []string{"Network Bridge"},
		Members:     []string{"GuacWin-TAP", "Ethernet"},
		BridgeKnown: true,
	}
	if problems := evaluateTAP(cfg, report, nil); len(problems) != 0 {
		t.Fatalf("problems = %+v, want none", problems)
	}
}

// TestEvaluateTAPRejectsAJapaneseAdapterName covers the reason the single IP
// mode failed on Japanese Windows: the adapter existed and its driver worked,
// but QEMU's strcmp against the ANSI code page never matched the UTF-8 name.
func TestEvaluateTAPRejectsAJapaneseAdapterName(t *testing.T) {
	cfg := bridgedConfig(t, "イーサネット 2")
	report := tapdrv.NetworkReport{
		Adapters:    []tapdrv.Adapter{{Name: "イーサネット 2"}},
		Members:     []string{"イーサネット 2"},
		BridgeKnown: true,
	}
	problems := evaluateTAP(cfg, report, nil)
	if len(problems) == 0 {
		t.Fatal("a Japanese adapter name must be reported")
	}
	if !problems[0].Fatal {
		t.Fatalf("problem should stop the start: %+v", problems[0])
	}
	if !strings.Contains(problems[0].Message, tapdrv.DefaultAdapterName) {
		t.Fatalf("message should name the ASCII name to use: %s", problems[0].Message)
	}
}

// TestEvaluateTAPReportsMissingAdapterAndBridge covers the other two findings:
// a configured name Windows does not have, and an adapter that is not in a
// bridge (a warning: the person can still create the bridge).
func TestEvaluateTAPReportsMissingAdapterAndBridge(t *testing.T) {
	cfg := bridgedConfig(t, "TAP-Windows")
	report := tapdrv.NetworkReport{
		Adapters:    []tapdrv.Adapter{{Name: "GuacWin-TAP"}},
		Members:     []string{"GuacWin-TAP"},
		BridgeKnown: true,
	}
	problems := evaluateTAP(cfg, report, nil)
	if len(problems) != 1 || !problems[0].Fatal {
		t.Fatalf("problems = %+v", problems)
	}
	if !strings.Contains(problems[0].Message, "GuacWin-TAP") {
		t.Fatalf("message should list the detected adapter: %s", problems[0].Message)
	}

	cfg = bridgedConfig(t, "GuacWin-TAP")
	report = tapdrv.NetworkReport{
		Adapters:    []tapdrv.Adapter{{Name: "GuacWin-TAP"}},
		BridgeKnown: true,
	}
	problems = evaluateTAP(cfg, report, nil)
	if len(problems) != 1 || problems[0].Fatal {
		t.Fatalf("a missing bridge is a warning, got %+v", problems)
	}
	if !strings.Contains(problems[0].Message, "ブリッジ") {
		t.Fatalf("message should explain the bridge: %s", problems[0].Message)
	}

	// Without the bridge component (Windows 7 has no Get-NetAdapterBinding) an
	// empty member list says nothing, so no warning is invented.
	report = tapdrv.NetworkReport{Adapters: []tapdrv.Adapter{{Name: "GuacWin-TAP"}}}
	if problems = evaluateTAP(cfg, report, nil); len(problems) != 0 {
		t.Fatalf("an uncheckable bridge must not warn: %+v", problems)
	}
}

// TestEvaluateTAPHandlesEmptyConfiguration covers an upgrade from a broken
// install whose TAP name was saved empty, and a machine with no driver.
func TestEvaluateTAPHandlesEmptyConfiguration(t *testing.T) {
	cfg := bridgedConfig(t, "")
	problems := evaluateTAP(cfg, tapdrv.NetworkReport{}, nil)
	if len(problems) == 0 || !problems[0].Fatal {
		t.Fatalf("an empty name must be fatal, got %+v", problems)
	}

	cfg = bridgedConfig(t, "GuacWin-TAP")
	problems = evaluateTAP(cfg, tapdrv.NetworkReport{}, nil)
	if len(problems) != 1 || !problems[0].Fatal || !strings.Contains(problems[0].Message, "install-tap") {
		t.Fatalf("no adapter must be fatal and point at install-tap: %+v", problems)
	}
}

// TestQemuTapLogRemembersTheOpenFailure covers the QEMU line that explains a
// silent network failure, split across writes the way a pipe delivers it.
func TestQemuTapLogRemembersTheOpenFailure(t *testing.T) {
	var sink strings.Builder
	w := newQemuTapLog(&sink)
	for _, chunk := range []string{
		"qemu-system-x86_64: warning: TCG doesn't support requested feature\n",
		"tap: Could not open '",
		"イーサネット 2'\n",
		"qemu-system-x86_64: -netdev tap,id=net0,ifname=イーサネット 2: Device or resource busy\n",
	} {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.Failure(); !strings.Contains(got, "Could not open") {
		t.Fatalf("failure = %q", got)
	}
	if !strings.Contains(sink.String(), "Device or resource busy") {
		t.Fatal("every line still has to reach the log")
	}

	// A line that merely mentions tap without a failure is not a failure.
	quiet := newQemuTapLog(&strings.Builder{})
	_, _ = quiet.Write([]byte("tap: using ifname=GuacWin-TAP\n"))
	if got := quiet.Failure(); got != "" {
		t.Fatalf("failure = %q, want none", got)
	}
}

// TestTapHintNamesTheAdapterFix checks the guidance appended to a failed start.
func TestTapHintNamesTheAdapterFix(t *testing.T) {
	var sink strings.Builder
	s := &Supervisor{}
	s.tapLog = newQemuTapLog(&sink)
	_, _ = s.tapLog.Write([]byte("tap: Could not open 'イーサネット 2'\n"))
	hint := s.tapHint()
	if !strings.Contains(hint, "tap-rename") || !strings.Contains(hint, "半角") {
		t.Fatalf("hint = %q", hint)
	}
	empty := &Supervisor{}
	if got := empty.tapHint(); got != "" {
		t.Fatalf("hint without a failure = %q", got)
	}
}
