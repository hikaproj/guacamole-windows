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
// utf8Prefix makes the PowerShell child write UTF-8 regardless of the console
// code page. Without it an adapter called "イーサネット 2" arrives as the bytes
// of code page 932, which Go reads as broken characters and which QEMU cannot
// match either.
const utf8Prefix = `$ErrorActionPreference='SilentlyContinue';` +
	`try { [Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false) } catch {};` +
	`$OutputEncoding=[System.Text.UTF8Encoding]::new($false);`

const adaptersScript = utf8Prefix +
	`$filter='TAP-Windows|TAP-Win32|Wintun|OpenVPN';` +
	`$list=@();` +
	`if (Get-Command Get-NetAdapter -ErrorAction SilentlyContinue) {` +
	`  $list = @(Get-NetAdapter -IncludeHidden | Where-Object { $_.InterfaceDescription -match $filter } | Select-Object @{N='NetConnectionID';E={$_.Name}},@{N='Name';E={$_.InterfaceDescription}},@{N='Status';E={[string]$_.Status}});` +
	`};` +
	`if ($list.Count -eq 0) {` +
	`  if (Get-Command Get-CimInstance -ErrorAction SilentlyContinue) {` +
	`    $list = @(Get-CimInstance -ClassName Win32_NetworkAdapter | Where-Object { $_.NetConnectionID -and $_.Name -match $filter } | Select-Object NetConnectionID,Name,DeviceID);` +
	`  } else {` +
	`    $list = @(Get-WmiObject -Class Win32_NetworkAdapter | Where-Object { $_.NetConnectionID -and $_.Name -match $filter } | Select-Object NetConnectionID,Name,DeviceID);` +
	`  };` +
	`};` +
	`ConvertTo-Json -InputObject @($list) -Compress`

const reportScript = utf8Prefix +
	`$filter='TAP-Windows|TAP-Win32|Wintun|OpenVPN';` +
	`$list=@();` +
	`if (Get-Command Get-NetAdapter -ErrorAction SilentlyContinue) {` +
	`  $list = @(Get-NetAdapter -IncludeHidden | Where-Object { $_.InterfaceDescription -match $filter } | Select-Object @{N='NetConnectionID';E={$_.Name}},@{N='Name';E={$_.InterfaceDescription}},@{N='Status';E={[string]$_.Status}});` +
	`};` +
	`if ($list.Count -eq 0) {` +
	`  if (Get-Command Get-CimInstance -ErrorAction SilentlyContinue) {` +
	`    $list = @(Get-CimInstance -ClassName Win32_NetworkAdapter | Where-Object { $_.NetConnectionID -and $_.Name -match $filter } | Select-Object NetConnectionID,Name,DeviceID);` +
	`  } else {` +
	`    $list = @(Get-WmiObject -Class Win32_NetworkAdapter | Where-Object { $_.NetConnectionID -and $_.Name -match $filter } | Select-Object NetConnectionID,Name,DeviceID);` +
	`  };` +
	`};` +
	`$bridges=@();` +
	`$members=@();` +
	`if (Get-Command Get-NetAdapter -ErrorAction SilentlyContinue) {` +
	`  $bridges = @(Get-NetAdapter -IncludeHidden | Where-Object { $_.InterfaceDescription -match 'Multiplexor|Bridge' -or $_.Name -match 'Bridge|ブリッジ' } | Select-Object -ExpandProperty Name);` +
	`};` +
	`$known = [bool](Get-Command Get-NetAdapterBinding -ErrorAction SilentlyContinue);` +
	`if ($known) {` +
	`  $members = @(Get-NetAdapterBinding -ComponentID ms_bridge | Where-Object { $_.Enabled } | Select-Object -ExpandProperty Name);` +
	`};` +
	`ConvertTo-Json -Compress -Depth 4 -InputObject ([pscustomobject]@{` +
	`  adapters=@($list); bridges=@($bridges); bridgeMembers=@($members); bridgeKnown=$known })`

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

// Network reads the adapters, the bridges and the bridge bindings in one
// PowerShell call, so the settings page and `guacwin doctor` can say whether
// the TAP adapter is actually part of a bridge.
func Network() (NetworkReport, error) {
	exe, err := powerShell()
	if err != nil {
		return NetworkReport{}, err
	}
	var out, errBuf bytes.Buffer
	p, err := platform.Start("tap-report", "", os.Environ(), &out, &errBuf, exe,
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", reportScript)
	if err != nil {
		return NetworkReport{}, fmt.Errorf("TAP アダプターを列挙できません: %w", err)
	}
	if !p.Wait(30 * time.Second) {
		_ = p.Kill()
		return NetworkReport{}, errors.New("TAP アダプターの列挙が時間内に終わりませんでした")
	}
	if p.ExitCode() != 0 {
		detail := strings.TrimSpace(errBuf.String())
		if detail == "" {
			detail = fmt.Sprintf("終了コード %d", p.ExitCode())
		}
		return NetworkReport{}, fmt.Errorf("TAP アダプターを列挙できません: %s", detail)
	}
	text := strings.TrimSpace(strings.TrimPrefix(out.String(), "\ufeff"))
	report, err := ParseNetworkReportJSON([]byte(text))
	if err != nil {
		return NetworkReport{}, err
	}
	return report, nil
}

// RenameAdapter changes the connection name Windows shows, which is the name
// QEMU's ifname= has to match. Rename-NetAdapter needs administrator rights and
// refuses a name another adapter already uses, so the caller suggests an unused
// ASCII name (SuggestedAdapterName) and reports the failure text.
func RenameAdapter(oldName, newName string) error {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" {
		return errors.New("変更前と変更後の TAP アダプター名が必要です")
	}
	if strings.EqualFold(oldName, newName) {
		return nil
	}
	if !QEMUSafeName(newName) {
		return fmt.Errorf("新しい TAP アダプター名は半角英数字にしてください (QEMU は日本語の名前を開けません): %q", newName)
	}
	if !platform.IsAdmin() && !platform.RunningAsSystem() {
		return platform.ErrElevationRequired
	}
	exe, err := powerShell()
	if err != nil {
		return err
	}
	script := `$ErrorActionPreference='Stop'; ` +
		`Rename-NetAdapter -Name '` + strings.ReplaceAll(oldName, `'`, `''`) + `' -NewName '` +
		strings.ReplaceAll(newName, `'`, `''`) + `' -ErrorAction Stop; 'ok'`
	var out, errBuf bytes.Buffer
	p, err := platform.Start("tap-rename", "", os.Environ(), &out, &errBuf, exe,
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	if err != nil {
		return fmt.Errorf("TAP アダプターの名前を変更できません: %w", err)
	}
	if !p.Wait(30 * time.Second) {
		_ = p.Kill()
		return errors.New("TAP アダプターの名前変更が時間内に終わりませんでした")
	}
	if p.ExitCode() != 0 {
		detail := strings.TrimSpace(errBuf.String())
		if detail == "" {
			detail = fmt.Sprintf("終了コード %d", p.ExitCode())
		}
		return fmt.Errorf("TAP アダプター %q の名前を %q に変更できません: %s", oldName, newName, detail)
	}
	// Confirm with the list Windows reports, not with the command's word.
	adapters, err := Adapters()
	if err != nil {
		return err
	}
	for _, a := range adapters {
		if strings.EqualFold(a.Name, newName) {
			return nil
		}
	}
	return fmt.Errorf("TAP アダプターの名前変更を確認できませんでした (変更後 %q が見つかりません)", newName)
}

// RenameElevated renames the adapter, asking for administrator rights through
// the UAC prompt when this process does not have them.
func RenameElevated(ctx context.Context, helperExe, oldName, newName, resultPath string, logf func(string, ...any)) (RenameResult, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if platform.IsAdmin() || platform.RunningAsSystem() {
		if err := RenameAdapter(oldName, newName); err != nil {
			return RenameResult{Error: err.Error()}, err
		}
		adapters, _ := Adapters()
		logf("TAP アダプターの名前を %q から %q に変更しました (QEMU が開ける半角の名前です)", oldName, newName)
		return RenameResult{OK: true, Adapters: adapters}, nil
	}
	if strings.TrimSpace(helperExe) == "" {
		return RenameResult{}, errors.New("管理者権限で実行するプログラムの場所が分かりません")
	}
	if strings.TrimSpace(resultPath) == "" {
		resultPath = filepath.Join(os.TempDir(), fmt.Sprintf("guacwin-tap-rename-%d.json", time.Now().UnixNano()))
	}
	_ = os.Remove(resultPath)
	args := []string{"network", "tap-rename", "--apply", "--old", oldName, "--new", newName, "--result", resultPath}
	logf("TAP アダプターの名前変更には管理者権限が必要です。UAC の確認が表示されたら「はい」を押してください")
	code, runErr := platform.RunElevated(helperExe, args, 5*time.Minute)
	res, readErr := ReadRenameResult(resultPath)
	_ = os.Remove(resultPath)
	if errors.Is(runErr, platform.ErrUACCancelled) {
		return RenameResult{}, platform.ErrUACCancelled
	}
	if runErr != nil {
		return RenameResult{}, runErr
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

// ReadRenameResult reads the JSON the elevated helper wrote.
func ReadRenameResult(path string) (RenameResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return RenameResult{}, err
	}
	var res RenameResult
	if err := json.Unmarshal(data, &res); err != nil {
		return RenameResult{}, err
	}
	return res, nil
}

// WriteRenameResult writes the JSON the parent reads back after the UAC prompt.
func WriteRenameResult(path string, res RenameResult) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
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
