// Package tapdrv installs the official OpenVPN TAP-Windows driver and lists
// the TAP adapters Windows has.
//
// The appliance can own a LAN address only through a TAP adapter, so the
// single IP mode is unusable until the driver is installed. GuacWin therefore
// downloads the signed installer OpenVPN publishes, checks its SHA-256 and runs
// it with /S. Nothing is bundled: the file is fetched from OpenVPN's own HTTPS
// server, which keeps the licence and the signature with its author.
package tapdrv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrUnsupported is returned where Windows is not present: there is no TAP
// driver to install and no adapter to list.
var ErrUnsupported = errors.New("TAP ドライバの導入と検出は Windows でのみ対応しています")

const (
	// DriverVersion names the release published by the OpenVPN project.
	DriverVersion = "9.24.7-I601-Win10"
	// DriverFileName is the file the official server serves.
	DriverFileName = "tap-windows-" + DriverVersion + ".exe"
	// DriverURL is OpenVPN's own download server (verified with curl -I:
	// HTTP 200, Content-Length 605592, Last-Modified 2022-09-07). It is also
	// linked from https://community.openvpn.net/Pages/Getting%20tap-windows.
	DriverURL = "https://build.openvpn.net/downloads/releases/" + DriverFileName
	// DriverSHA256 is the hash of that file, so a replaced or truncated
	// download is refused before anything is executed.
	DriverSHA256 = "1c44e77ab148ddfb174de8041100efc38c4f23500183faff88f9badac5782e3c"
	// DriverSize is the exact size of the official file.
	DriverSize = 605592
	// maxDownload bounds a download; the installer is about 600 KB.
	maxDownload = 20 << 20
)

// DefaultAdapterName is the connection name GuacWin gives a TAP adapter it has
// to rename.
//
// QEMU's Windows TAP backend (net/tap-win32.c) reads the connection name from
// the registry with RegQueryValueExA, which returns it in the system ANSI code
// page, and compares that with strcmp against the value from its command line,
// which Go passes as UTF-8. A name with Japanese characters ("イーサネット 2",
// "ローカル エリア接続") therefore never matches, QEMU prints
// "tap: Could not open 'イーサネット 2'" and the appliance gets no network, even
// though the adapter exists and its driver is fine. An ASCII name is the only
// form both sides agree on.
const DefaultAdapterName = "GuacWin-TAP"

// Adapter is one TAP adapter Windows reports.
type Adapter struct {
	// Name is the connection name (NetConnectionID), which is what QEMU's
	// ifname= expects and what the settings page shows.
	Name string `json:"name"`
	// Description is the driver name ("TAP-Windows Adapter V9").
	Description string `json:"description"`
	// DeviceID is the Windows device id, for diagnostics.
	DeviceID string `json:"deviceId,omitempty"`
	// Status is "Up", "Disconnected", ... when Windows reports it.
	Status string `json:"status,omitempty"`
}

// QEMUSafeName reports whether QEMU can open an adapter with this connection
// name: printable ASCII only, and no comma (the -netdev option separates its
// values with commas).
func QEMUSafeName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	if strings.Contains(name, ",") {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

// NetworkReport is everything the single IP mode needs to know about the
// Windows side: the TAP adapters, the network bridges, and which adapters are
// inside a bridge.
type NetworkReport struct {
	// Adapters are the TAP adapters Windows has.
	Adapters []Adapter `json:"adapters"`
	// Bridges are the names of Windows "Network Bridge" adapters.
	Bridges []string `json:"bridges,omitempty"`
	// Members are the adapters Windows has bound to the bridge component
	// (ms_bridge), i.e. the adapters a bridge is built from.
	Members []string `json:"bridgeMembers,omitempty"`
	// BridgeKnown is true when Windows could be asked about bridges at all
	// (Get-NetAdapterBinding exists, Windows 8 and later). Without it an empty
	// Members list means "not checked", not "not bridged".
	BridgeKnown bool `json:"bridgeKnown,omitempty"`
	// Problems lists parts Windows could not answer.
	Problems []string `json:"problems,omitempty"`
}

// Bridged reports whether name is bound to a bridge. A TAP adapter that is not
// in a bridge still lets QEMU start, but the appliance then has no way to the
// LAN: DHCP gets no answer and no traffic crosses.
func (r NetworkReport) Bridged(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, m := range r.Members {
		if strings.EqualFold(strings.TrimSpace(m), name) {
			return true
		}
	}
	return false
}

// ChooseAdapter picks the adapter the appliance should use.
//
// An adapter whose name QEMU can open wins; otherwise the first adapter is
// returned with rename=true, and SuggestedAdapterName says what to rename it
// to. An empty list returns nothing.
func ChooseAdapter(adapters []Adapter) (name string, rename bool) {
	if len(adapters) == 0 {
		return "", false
	}
	for _, a := range adapters {
		if QEMUSafeName(a.Name) {
			return a.Name, false
		}
	}
	return adapters[0].Name, true
}

// SuggestedAdapterName returns an ASCII connection name no adapter uses yet,
// starting at DefaultAdapterName.
func SuggestedAdapterName(adapters []Adapter) string {
	used := map[string]bool{}
	for _, a := range adapters {
		used[strings.ToLower(strings.TrimSpace(a.Name))] = true
	}
	if !used[strings.ToLower(DefaultAdapterName)] {
		return DefaultAdapterName
	}
	for i := 2; i < 100; i++ {
		candidate := fmt.Sprintf("%s-%d", DefaultAdapterName, i)
		if !used[strings.ToLower(candidate)] {
			return candidate
		}
	}
	return DefaultAdapterName
}

// Names renders the adapters as a comma separated list.
func Names(adapters []Adapter) string {
	names := make([]string, 0, len(adapters))
	for _, a := range adapters {
		if strings.TrimSpace(a.Name) != "" {
			names = append(names, a.Name)
		}
	}
	return strings.Join(names, ", ")
}

// Fetch downloads the official installer into dir (unless a verified copy is
// already there) and returns its path.
func Fetch(ctx context.Context, dir string) (string, error) {
	return FetchFrom(ctx, dir, DriverURL, DriverSHA256, nil)
}

// FetchFrom is Fetch with an explicit URL and hash, which the tests use with a
// local server.
func FetchFrom(ctx context.Context, dir, url, wantSHA string, client *http.Client) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("TAP ドライバの保存先がありません")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("保存先を作成できません: %w", err)
	}
	dst := filepath.Join(dir, filepath.Base(url))
	if ok, err := verifySHA256(dst, wantSHA); err == nil && ok {
		return dst, nil
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "GuacWin TAP driver installer")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("TAP ドライバをダウンロードできません: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("TAP ドライバをダウンロードできません: HTTP %d (%s)", resp.StatusCode, url)
	}
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxDownload))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if n == 0 {
		_ = os.Remove(tmp)
		return "", errors.New("TAP ドライバの応答が空でした")
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if ok, err := verifySHA256(dst, wantSHA); err != nil || !ok {
		_ = os.Remove(dst)
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("TAP ドライバの SHA-256 が一致しません (改ざんか破損の可能性があるため中止しました): %s", url)
	}
	return dst, nil
}

// VerifySHA256 checks a downloaded installer against the expected hash.
func VerifySHA256(path, want string) error {
	ok, err := verifySHA256(path, want)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("SHA-256 が一致しません")
	}
	return nil
}

func verifySHA256(path, want string) (bool, error) {
	if strings.TrimSpace(want) == "" {
		return false, errors.New("比較する SHA-256 がありません")
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want), nil
}

// InstallResult is what the elevated helper writes for its parent.
type InstallResult struct {
	OK       bool      `json:"ok"`
	Error    string    `json:"error,omitempty"`
	Adapters []Adapter `json:"adapters,omitempty"`
	Log      string    `json:"log,omitempty"`
	Path     string    `json:"path,omitempty"`
}

// InstallElevated installs installerPath and returns the adapters Windows then
// reports. The current process may be a normal user: the installer is then run
// through the UAC prompt by starting this executable again with
// "network install-tap --apply".
func InstallElevated(ctx context.Context, helperExe, installerPath, root, resultPath string, logf func(string, ...any)) (InstallResult, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if logf != nil {
		logf("TAP-Windows ドライバ %s を導入します (公式: %s)", DriverVersion, DriverURL)
	}
	res, err := installOrElevate(ctx, helperExe, installerPath, root, resultPath, logf)
	if err != nil {
		return res, err
	}
	adapters, listErr := WaitForAdapters(30 * time.Second)
	if listErr == nil {
		res.Adapters = adapters
	}
	if len(res.Adapters) > 0 {
		logf("TAP アダプターを検出しました: %s", Names(res.Adapters))
	} else if listErr == nil {
		logf("TAP ドライバは導入されましたが、アダプターが見つかりません。Windows の「ネットワーク接続」で TAP-Windows Adapter を確認してください")
	}
	return res, nil
}

// WaitForAdapters polls until Windows reports a TAP adapter. A freshly
// installed driver takes a few seconds to create its adapter.
func WaitForAdapters(timeout time.Duration) ([]Adapter, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		adapters, err := Adapters()
		if err == nil && len(adapters) > 0 {
			return adapters, nil
		}
		if err != nil {
			lastErr = err
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, nil
		}
		time.Sleep(time.Second)
	}
}

// RenameResult is what the elevated rename helper writes for its parent.
type RenameResult struct {
	OK       bool      `json:"ok"`
	Error    string    `json:"error,omitempty"`
	Adapters []Adapter `json:"adapters,omitempty"`
	Log      string    `json:"log,omitempty"`
}

// ParseNetworkReportJSON reads what the Windows report script prints: an object
// with adapters, bridges and bridge members. PowerShell turns a one item array
// into a single object, so both forms are accepted, and a plain adapter array
// from Get-CimInstance is understood as well.
func ParseNetworkReportJSON(data []byte) (NetworkReport, error) {
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(data)), "\ufeff"))
	if text == "" || text == "null" {
		return NetworkReport{}, nil
	}
	if strings.HasPrefix(text, "[") {
		adapters, err := ParseAdaptersJSON([]byte(text))
		if err != nil {
			return NetworkReport{}, err
		}
		return NetworkReport{Adapters: adapters}, nil
	}
	var raw struct {
		Adapters      json.RawMessage `json:"adapters"`
		Bridges       json.RawMessage `json:"bridges"`
		BridgeMembers json.RawMessage `json:"bridgeMembers"`
		BridgeKnown   bool            `json:"bridgeKnown"`
	}
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return NetworkReport{}, err
	}
	report := NetworkReport{}
	adapters, err := ParseAdaptersJSON(raw.Adapters)
	if err != nil {
		return NetworkReport{}, err
	}
	report.Adapters = adapters
	if report.Bridges, err = parseStringList(raw.Bridges); err != nil {
		return NetworkReport{}, err
	}
	if report.Members, err = parseStringList(raw.BridgeMembers); err != nil {
		return NetworkReport{}, err
	}
	report.BridgeKnown = raw.BridgeKnown || len(report.Members) > 0 || len(report.Bridges) > 0
	return report, nil
}

// parseStringList accepts a JSON string, an array of strings, or null.
func parseStringList(data []byte) ([]string, error) {
	text := strings.TrimSpace(string(data))
	if text == "" || text == "null" {
		return nil, nil
	}
	var list []string
	if strings.HasPrefix(text, "[") {
		if err := json.Unmarshal([]byte(text), &list); err != nil {
			return nil, err
		}
	} else {
		var one string
		if err := json.Unmarshal([]byte(text), &one); err != nil {
			return nil, err
		}
		list = []string{one}
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out, nil
}

// ParseAdaptersJSON reads the JSON Get-CimInstance prints. It accepts a single
// object, an array, or null.
func ParseAdaptersJSON(data []byte) ([]Adapter, error) {
	text := strings.TrimSpace(string(data))
	if text == "" || text == "null" {
		return nil, nil
	}
	type raw struct {
		NetConnectionID string `json:"NetConnectionID"`
		Name            string `json:"Name"`
		DeviceID        string `json:"DeviceID"`
		Status          string `json:"Status"`
	}
	var list []raw
	if strings.HasPrefix(text, "[") {
		if err := json.Unmarshal([]byte(text), &list); err != nil {
			return nil, err
		}
	} else {
		var one raw
		if err := json.Unmarshal([]byte(text), &one); err != nil {
			return nil, err
		}
		list = append(list, one)
	}
	out := make([]Adapter, 0, len(list))
	for _, item := range list {
		name := strings.TrimSpace(item.NetConnectionID)
		if name == "" {
			continue
		}
		out = append(out, Adapter{
			Name:        name,
			Description: strings.TrimSpace(item.Name),
			DeviceID:    strings.TrimSpace(item.DeviceID),
			Status:      strings.TrimSpace(item.Status),
		})
	}
	return out, nil
}

// MatchesTAP reports whether an adapter description looks like a TAP or Wintun
// adapter, so a filter can be shared by the scripts and the tests.
func MatchesTAP(description string) bool {
	lower := strings.ToLower(description)
	for _, word := range []string{"tap-windows", "tap-win32", "wintun", "openvpn"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}
