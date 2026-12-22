package console

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	report, err := tapdrv.Network()
	answer := tapAnswer(report, err)
	if err != nil && !errors.Is(err, tapdrv.ErrUnsupported) {
		answer["ok"] = false
	}
	writeJSON(w, answer)
}

// tapAnswer describes the adapters for the settings page: the names, the name
// QEMU can actually open, and whether the adapter is inside a bridge.
func tapAnswer(report tapdrv.NetworkReport, err error) map[string]any {
	chosen, needsRename := tapdrv.ChooseAdapter(report.Adapters)
	answer := map[string]any{
		"ok":            true,
		"adapters":      report.Adapters,
		"names":         tapdrv.Names(report.Adapters),
		"first":         chosen,
		"qemuSafe":      chosen != "" && !needsRename,
		"suggestedName": tapdrv.SuggestedAdapterName(report.Adapters),
		"bridges":       report.Bridges,
		"bridgeMembers": report.Members,
		"bridged":       report.Bridged(chosen),
		"bridgeKnown":   report.BridgeKnown,
		"problems":      report.Problems,
		"driver":        tapDriverView(),
	}
	if err != nil {
		answer["error"] = err.Error()
		answer["ok"] = errors.Is(err, tapdrv.ErrUnsupported)
	}
	if needsRename && chosen != "" {
		answer["warning"] = "TAP アダプター名「" + chosen + "」は日本語などの文字を含むため QEMU が開けません。「半角の名前に変更」を押すと " +
			tapdrv.SuggestedAdapterName(report.Adapters) + " に変更します"
	}
	return answer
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
	report, listErr := tapdrv.Network()
	// Windows names a new adapter after the system language ("イーサネット 2"
	// on a Japanese Windows), and QEMU cannot open such a name. Rename it here,
	// while the UAC prompt the install already needed is still fresh, so the
	// page ends with a name that works.
	if name, needsRename := tapdrv.ChooseAdapter(report.Adapters); needsRename {
		target := tapdrv.SuggestedAdapterName(report.Adapters)
		s.bus.Addf("[guacwin] TAP アダプター名 %q は QEMU が開けません。%q に変更します", name, target)
		if _, err := tapdrv.RenameElevated(ctx, exe, name, target, resultPath+"-rename", s.bus.Addf); err != nil {
			if errors.Is(err, platform.ErrUACCancelled) {
				s.bus.Addf("[guacwin] UAC がキャンセルされたため、TAP アダプター名は変更していません")
			} else {
				s.bus.Addf("[guacwin] TAP アダプター名を変更できませんでした: %v", err)
			}
		} else {
			if refreshed, rerr := tapdrv.Network(); rerr == nil {
				report = refreshed
			}
		}
	}
	answer := tapAnswer(report, listErr)
	answer["log"] = res.Log
	if len(report.Adapters) == 0 {
		answer["warning"] = "ドライバは導入されましたが、TAP アダプターがまだ見つかりません。Windows の「ネットワーク接続」で TAP-Windows Adapter を確認してください"
	}
	writeJSON(w, answer)
}

// handleTapRename renames a TAP adapter whose connection name QEMU cannot open
// (a Japanese name) to a free ASCII name, through the UAC prompt when the
// console is not privileged.
func (s *Server) handleTapRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}
	report, listErr := tapdrv.Network()
	if listErr != nil && !errors.Is(listErr, tapdrv.ErrUnsupported) {
		writeJSONStatus(w, http.StatusBadGateway, map[string]any{"ok": false, "error": listErr.Error()})
		return
	}
	oldName := strings.TrimSpace(r.FormValue("name"))
	if oldName == "" {
		oldName, _ = tapdrv.ChooseAdapter(report.Adapters)
	}
	newName := strings.TrimSpace(r.FormValue("newName"))
	if newName == "" {
		newName = tapdrv.SuggestedAdapterName(report.Adapters)
	}
	if oldName == "" {
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "TAP アダプターが見つかりません"})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	target := newName
	before := report.Bridged(oldName)
	dir := filepath.Join(s.cfg.Abs(s.cfg.DataDir), "tap")
	resultPath := filepath.Join(dir, fmt.Sprintf("rename-%d.json", time.Now().UnixNano()))
	res, err := tapdrv.RenameElevated(ctx, exe, oldName, target, resultPath, s.bus.Addf)
	_ = os.Remove(resultPath)
	if err != nil {
		if errors.Is(err, platform.ErrUACCancelled) {
			writeJSONStatus(w, http.StatusConflict, map[string]any{"ok": false, "error": "UAC がキャンセルされました。TAP アダプター名は変更していません"})
			return
		}
		writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = res
	refreshed, rerr := tapdrv.Network()
	if rerr != nil {
		writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": rerr.Error()})
		return
	}
	answer := tapAnswer(refreshed, nil)
	answer["ok"] = true
	answer["renamed"] = map[string]any{"old": oldName, "new": target}
	answer["bridgedBefore"] = before
	// The bridge is bound to the adapter, not to its name, so a rename keeps
	// it; report what Windows says now either way.
	answer["bridged"] = refreshed.Bridged(target)
	s.bus.Addf("[guacwin] TAP アダプター名を %q から %q に変更しました。設定画面の TAP アダプター名も確認してください", oldName, target)
	writeJSON(w, answer)
}
