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
