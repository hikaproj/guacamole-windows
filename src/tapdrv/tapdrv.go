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
