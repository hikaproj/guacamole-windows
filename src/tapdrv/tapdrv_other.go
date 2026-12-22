//go:build !windows

package tapdrv

import (
	"context"
	"encoding/json"
	"os"
	"strings"
)

// Adapters lists TAP adapters; there are none outside Windows.
func Adapters() ([]Adapter, error) { return nil, ErrUnsupported }

// Network inspects the Windows network for the single IP mode; nothing exists
// outside Windows.
func Network() (NetworkReport, error) { return NetworkReport{}, ErrUnsupported }

// RenameAdapter changes a TAP adapter's connection name; not possible outside
// Windows.
func RenameAdapter(oldName, newName string) error { return ErrUnsupported }

// RenameElevated is RenameAdapter through the UAC prompt; not possible outside
// Windows.
func RenameElevated(ctx context.Context, helperExe, oldName, newName, resultPath string, logf func(string, ...any)) (RenameResult, error) {
	return RenameResult{}, ErrUnsupported
}

// ReadRenameResult reads the helper's JSON file (used by tests on Linux).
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

// WriteRenameResult writes the helper's JSON file.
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

// InstallDirect installs the driver; not possible outside Windows.
func InstallDirect(ctx context.Context, installerPath string, logf func(string, ...any)) (InstallResult, error) {
	return InstallResult{}, ErrUnsupported
}

func installOrElevate(ctx context.Context, helperExe, installerPath, root, resultPath string, logf func(string, ...any)) (InstallResult, error) {
	return InstallResult{}, ErrUnsupported
}

// ReadResult reads the helper's JSON file (used by tests on Linux).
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

// WriteResult writes the helper's JSON file.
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
