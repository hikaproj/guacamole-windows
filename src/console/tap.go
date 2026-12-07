package console

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"guacwin/src/platform"
	"guacwin/src/tapdrv"
)

// This file is the single IP mode's missing half: the TAP adapter the appliance
// needs. The settings page can detect what Windows already has and install the
// official OpenVPN driver with one button, instead of telling the user to find
// a download and a connection name on their own.

// tapDriverView is what the page shows about the download and what the command
// line prints, so both can be checked against OpenVPN's server.
func tapDriverView() map[string]any {
	return map[string]any{
		"version":  tapdrv.DriverVersion,
		"url":      tapdrv.DriverURL,
		"sha256":   tapdrv.DriverSHA256,
		"fileName": tapdrv.DriverFileName,
	}
}

// handleTapAdapters answers with the TAP adapters Windows reports. It is a GET
// because the page polls it after an install; adapter names are not secret and
// the console already serves this machine's status without a token.
func (s *Server) handleTapAdapters(w http.ResponseWriter, r *http.Request) {
	adapters, err := tapdrv.Adapters()
	answer := map[string]any{
		"ok":       err == nil || errors.Is(err, tapdrv.ErrUnsupported),
		"adapters": adapters,
		"names":    tapdrv.Names(adapters),
		"driver":   tapDriverView(),
	}
	if err != nil {
		answer["error"] = err.Error()
		if !errors.Is(err, tapdrv.ErrUnsupported) {
			answer["ok"] = false
		}
	}
	writeJSON(w, answer)
}

// handleTapInstall downloads OpenVPN's signed installer, checks its SHA-256 and
// runs it silently. When the console is not privileged the install goes through
// the UAC prompt ("runas"), which is why this handler can wait for minutes.
func (s *Server) handleTapInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	dir := filepath.Join(s.cfg.Abs(s.cfg.DataDir), "tap")
	s.bus.Addf("[guacwin] OpenVPN 公式の TAP-Windows ドライバを取得しています (%s)", tapdrv.DriverURL)
	installer, err := tapdrv.Fetch(ctx, dir)
	if err != nil {
		s.bus.Addf("[guacwin] TAP ドライバを取得できませんでした: %v", err)
		writeJSONStatus(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.bus.Addf("[guacwin] TAP ドライバを取得しました (SHA-256 一致): %s", installer)

	exe, err := os.Executable()
	if err != nil {
		writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	resultPath := filepath.Join(dir, fmt.Sprintf("install-%d.json", time.Now().UnixNano()))
	res, err := tapdrv.InstallElevated(ctx, exe, installer, s.cfg.Root, resultPath, s.bus.Addf)
	_ = os.Remove(resultPath)
	if err != nil {
		if errors.Is(err, platform.ErrUACCancelled) {
			s.bus.Addf("[guacwin] UAC がキャンセルされたため、TAP ドライバは導入していません")
			writeJSONStatus(w, http.StatusConflict, map[string]any{
				"ok":    false,
				"error": "UAC がキャンセルされました。TAP ドライバは導入していません",
			})
			return
		}
		s.bus.Addf("[guacwin] TAP ドライバの導入に失敗しました: %v", err)
		writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	adapters, listErr := tapdrv.Adapters()
	answer := map[string]any{
		"ok":       true,
		"adapters": adapters,
		"names":    tapdrv.Names(adapters),
		"driver":   tapDriverView(),
		"log":      res.Log,
	}
	if listErr != nil {
		answer["warning"] = listErr.Error()
	}
	if len(adapters) == 0 {
		answer["warning"] = "ドライバは導入されましたが、TAP アダプターがまだ見つかりません。Windows の「ネットワーク接続」で TAP-Windows Adapter を確認してください"
	}
	writeJSON(w, answer)
}
