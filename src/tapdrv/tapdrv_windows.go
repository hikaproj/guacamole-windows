//go:build windows

package tapdrv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"guacwin/src/platform"
)

// adaptersScript asks Windows which TAP adapters exist. Get-NetAdapter is the
// modern API; a machine without it (or with an empty answer) falls back to
// Get-CimInstance, then to Get-WmiObject on Windows 7.
const adaptersScript = `$ErrorActionPreference='SilentlyContinue';` +
	`$filter='TAP-Windows|TAP-Win32|Wintun|OpenVPN';` +
	`$list=@();` +
	`if (Get-Command Get-NetAdapter -ErrorAction SilentlyContinue) {` +
	`  $list = Get-NetAdapter -IncludeHidden | Where-Object { $_.InterfaceDescription -match $filter } | Select-Object @{N='NetConnectionID';E={$_.Name}},@{N='Name';E={$_.InterfaceDescription}},@{N='Status';E={$_.Status}};` +
	`};` +
	`if (-not $list) {` +
	`  if (Get-Command Get-CimInstance -ErrorAction SilentlyContinue) {` +
	`    $list = Get-CimInstance -ClassName Win32_NetworkAdapter | Where-Object { $_.NetConnectionID -and $_.Name -match $filter } | Select-Object NetConnectionID,Name,DeviceID;` +
	`  } else {` +
	`    $list = Get-WmiObject -Class Win32_NetworkAdapter | Where-Object { $_.NetConnectionID -and $_.Name -match $filter } | Select-Object NetConnectionID,Name,DeviceID;` +
	`  };` +
	`};` +
	`$list | ConvertTo-Json -Compress`

// Adapters lists the TAP adapters Windows currently has, using the connection
// name QEMU's ifname= expects.
func Adapters() ([]Adapter, error) {
	exe, err := powerShell()
	if err != nil {
		return nil, err
	}
	var out, errBuf bytes.Buffer
	p, err := platform.Start("tap-adapters", "", os.Environ(), &out, &errBuf, exe,
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", adaptersScript)
	if err != nil {
		return nil, fmt.Errorf("TAP アダプターを列挙できません: %w", err)
	}
	if !p.Wait(30 * time.Second) {
		_ = p.Kill()
		return nil, errors.New("TAP アダプターの列挙が時間内に終わりませんでした")
	}
	if p.ExitCode() != 0 {
		detail := strings.TrimSpace(errBuf.String())
		if detail == "" {
			detail = fmt.Sprintf("終了コード %d", p.ExitCode())
		}
		return nil, fmt.Errorf("TAP アダプターを列挙できません: %s", detail)
	}
	text := strings.TrimSpace(strings.TrimPrefix(out.String(), "\ufeff"))
	return ParseAdaptersJSON([]byte(text))
}

// PowerShellexe finds the PowerShell Windows ships with.
func powerShell() (string, error) {
	if root := os.Getenv("SystemRoot"); root != "" {
		candidate := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate, nil
		}
	}
	for _, name := range []string{"powershell.exe", "powershell"} {
		if path, err := lookPath(name); err == nil {
			return path, nil
		}
	}
	return "", errors.New("Windows PowerShell が見つかりません")
}

// lookPath is exec.LookPath, kept separate so Adapters has one error path.
func lookPath(name string) (string, error) {
	for _, dir := range strings.Split(os.Getenv("PATH"), string(os.PathListSeparator)) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s が見つかりません", name)
}

// verifyAuthenticode asks Windows whether the downloaded file carries a valid
// signature. The SHA-256 pin already proves the file is the one OpenVPN
// published; the signature check adds the publisher's own guarantee.
//
// NotSigned and HashMismatch are definitive (the file is not what its signature
// claims) and stop the install. Other statuses can be environmental on a
// machine without the root certificates, so they are reported as a warning
// because the pinned hash still matched.
func verifyAuthenticode(path string, logf func(string, ...any)) error {
	exe, err := powerShell()
	if err != nil {
		logf("署名を確認できません (PowerShell なし): %v", err)
		return nil
	}
	script := `$s = Get-AuthenticodeSignature -LiteralPath '` + strings.ReplaceAll(path, `'`, `''`) + `'; ` +
		`if ($s.Status -eq 'Valid') { 'Valid|' + $s.SignerCertificate.Subject } else { [string]$s.Status }`
	var out bytes.Buffer
	p, err := platform.Start("tap-signature", "", os.Environ(), &out, &out, exe,
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	if err != nil {
		logf("署名を確認できません: %v", err)
		return nil
	}
	if !p.Wait(30 * time.Second) {
		_ = p.Kill()
		logf("署名の確認が時間内に終わりませんでした")
		return nil
	}
	status := strings.TrimSpace(strings.TrimPrefix(out.String(), "\ufeff"))
	switch {
	case strings.HasPrefix(status, "Valid|"):
		logf("署名を確認しました: %s", strings.TrimPrefix(status, "Valid|"))
		return nil
	case status == "NotSigned" || status == "HashMismatch":
		return fmt.Errorf("TAP-Windows ドライバの署名が不正です (%s)。導入を中止しました", status)
	default:
		logf("署名の状態: %s (SHA-256 は一致しているため続行します)", status)
		return nil
	}
}

// InstallDirect runs the official installer with /S. The process must hold
// administrator rights; InstallElevated is what asks for them.
func InstallDirect(ctx context.Context, installerPath string, logf func(string, ...any)) (InstallResult, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if st, err := os.Stat(installerPath); err != nil || st.IsDir() {
		return InstallResult{}, fmt.Errorf("TAP ドライバのインストーラーがありません: %s", installerPath)
	}
	if !platform.IsAdmin() && !platform.RunningAsSystem() {
		return InstallResult{}, platform.ErrElevationRequired
	}
	if err := verifyAuthenticode(installerPath, logf); err != nil {
		return InstallResult{}, err
	}
	logf("TAP-Windows ドライバをサイレント インストールしています (/S)")
	var out bytes.Buffer
	p, err := platform.Start("tap-install", filepath.Dir(installerPath), os.Environ(), &out, &out,
		installerPath, "/S")
	if err != nil {
		return InstallResult{}, fmt.Errorf("TAP ドライバのインストーラーを起動できません: %w", err)
	}
	done := make(chan struct{})
	go func() {
		p.Wait(10 * time.Minute)
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		_ = p.Kill()
		return InstallResult{}, ctx.Err()
	}
	if code := p.ExitCode(); code != 0 {
		detail := strings.TrimSpace(out.String())
		if detail != "" {
			logf("%s", detail)
		}
		return InstallResult{}, fmt.Errorf("TAP ドライバのインストールに失敗しました (終了コード %d)", code)
	}
	logf("TAP-Windows ドライバのインストールが完了しました")
	return InstallResult{OK: true, Path: installerPath}, nil
}

// installOrElevate installs directly when this process is privileged and
// otherwise starts this executable again through the UAC prompt.
func installOrElevate(ctx context.Context, helperExe, installerPath, root, resultPath string, logf func(string, ...any)) (InstallResult, error) {
	if platform.IsAdmin() || platform.RunningAsSystem() {
		return InstallDirect(ctx, installerPath, logf)
	}
	if strings.TrimSpace(helperExe) == "" {
		return InstallResult{}, errors.New("管理者権限で実行するプログラムの場所が分かりません")
	}
	if strings.TrimSpace(resultPath) == "" {
		resultPath = filepath.Join(os.TempDir(), fmt.Sprintf("guacwin-tap-%d.json", time.Now().UnixNano()))
	}
	_ = os.Remove(resultPath)
	args := []string{"network", "install-tap", "--apply", "--file", installerPath, "--result", resultPath}
	if root != "" {
		args = append(args, "--root", root)
	}
	logf("TAP ドライバの導入には管理者権限が必要です。UAC の確認が表示されたら「はい」を押してください")
	code, runErr := platform.RunElevated(helperExe, args, 10*time.Minute)
	res, readErr := ReadResult(resultPath)
	_ = os.Remove(resultPath)
	if errors.Is(runErr, platform.ErrUACCancelled) {
		return InstallResult{}, platform.ErrUACCancelled
	}
	if runErr != nil {
		return InstallResult{}, runErr
	}
	if readErr == nil && !res.OK {
		if res.Error != "" {
			return res, errors.New(res.Error)
		}
		return res, fmt.Errorf("管理者権限の処理が失敗しました (終了コード %d)", code)
	}
	if code != 0 {
		if res.Error != "" {
			return res, errors.New(res.Error)
		}
		return res, fmt.Errorf("管理者権限の処理が失敗しました (終了コード %d)", code)
	}
	return res, nil
}

// ReadResult reads the JSON the elevated helper wrote.
func ReadResult(path string) (InstallResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return InstallResult{}, err
	}
	var res InstallResult
	if err := json.Unmarshal(data, &res); err != nil {
		return InstallResult{}, err
	}
	return res, nil
}

// WriteResult writes the JSON the parent reads back after the UAC prompt.
func WriteResult(path string, res InstallResult) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
