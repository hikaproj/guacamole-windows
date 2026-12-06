package platform

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AutoStartAppName is the small desktop program that manages the Windows
// service and the automatic start. Both installers put it beside guacwin.exe.
const AutoStartAppName = "guacwin-autostart.exe"

// FindAutoStartApp looks for the settings program next to exePath and, when the
// caller runs as guacwin-tray.exe, next to guacwin.exe in the same folder.
func FindAutoStartApp(exePath string) (string, error) {
	dir := filepath.Dir(exePath)
	candidate := filepath.Join(dir, AutoStartAppName)
	if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
		return candidate, nil
	}
	return "", fmt.Errorf("%s が %s にありません。インストール版には付属しています", AutoStartAppName, dir)
}

// OpenAutoStartApp starts the settings program for the installation at root. The
// program asks for administrator rights in its own manifest, so Windows shows
// the usual UAC confirmation.
func OpenAutoStartApp(exePath, root string) error {
	path, err := FindAutoStartApp(exePath)
	if err != nil {
		return err
	}
	args := []string{}
	if root != "" {
		args = append(args, "--root", root)
	}
	return OpenElevated(path, args...)
}

// AutoStartApplyResult is the outcome the command line helper reports.
//
// The management console applies the per-user half itself, but the machine half
// runs in a separate process that Windows starts with the UAC prompt. That
// process has no console the user can read, so it writes this document into a
// file the console passes with --result and exits with 0 (ok), 1 (failed) or
// 3 (administrator rights were missing).
type AutoStartApplyResult struct {
	OK            bool   `json:"ok"`
	Mode          string `json:"mode"`
	DelaySeconds  int    `json:"delaySeconds"`
	Scope         string `json:"scope"`
	Administrator bool   `json:"administrator"`
	System        bool   `json:"system"`
	Log           string `json:"log,omitempty"`
	Error         string `json:"error,omitempty"`
}

// WriteAutoStartApplyResult writes the result document atomically, creating the
// folder when it does not exist yet. An empty path means "nobody asked for it".
func WriteAutoStartApplyResult(path string, res AutoStartApplyResult) error {
	if path == "" {
		return nil
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ReadAutoStartApplyResult reads a result document written by a helper process.
func ReadAutoStartApplyResult(path string) (AutoStartApplyResult, error) {
	var res AutoStartApplyResult
	data, err := os.ReadFile(path)
	if err != nil {
		return res, err
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return res, err
	}
	return res, nil
}

// QuoteWindowsArgs joins arguments into one Windows command line, following the
// rules CommandLineToArgvW (and every C runtime) uses: an argument is quoted
// only when it needs it, and backslashes are doubled before a quote or at the
// end of a quoted argument so paths such as C:\Program Files\ survive.
//
// It lives outside the Windows-only files so the quoting can be tested wherever
// the project is built.
func QuoteWindowsArgs(args []string) string {
	parts := make([]string, 0, len(args))
	for _, arg := range args {
		parts = append(parts, quoteWindowsArg(arg))
	}
	return strings.Join(parts, " ")
}

func quoteWindowsArg(arg string) string {
	if arg != "" && !strings.ContainsAny(arg, " \t\n\v\"") {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for _, r := range arg {
		switch r {
		case '\\':
			backslashes++
			b.WriteByte('\\')
		case '"':
			// Every backslash that precedes a quote is doubled, and the quote
			// itself is escaped.
			for i := 0; i < backslashes; i++ {
				b.WriteByte('\\')
			}
			backslashes = 0
			b.WriteString(`\"`)
		default:
			backslashes = 0
			b.WriteRune(r)
		}
	}
	// Backslashes at the end would otherwise escape the closing quote.
	for i := 0; i < backslashes; i++ {
		b.WriteByte('\\')
	}
	b.WriteByte('"')
	return b.String()
}
