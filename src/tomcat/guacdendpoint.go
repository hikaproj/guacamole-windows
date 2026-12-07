package tomcat

import (
	"strconv"
	"strings"

	"guacwin/src/config"
	"guacwin/src/guacxml"
)

// SyncGuacdEndpoint keeps guacd-hostname / guacd-port in guacamole.properties in
// step with the appliance GuacWin actually runs.
//
// The file is created once and then owned by the user, so it is only rewritten
// while its values still look like the ones GuacWin manages (loopback names, the
// usual guacd ports, or the address of the appliance itself). A file that points
// at some other machine is left alone and the caller gets a warning instead: the
// user may deliberately be using an external guacd.
func SyncGuacdEndpoint(cfg *config.Config, host string, port int) (changed bool, warning string) {
	if host == "" || port <= 0 {
		return false, ""
	}
	path := cfg.PropertiesPath()
	props, err := guacxml.LoadProperties(path)
	if err != nil {
		return false, "guacamole.properties を読み取れません: " + err.Error()
	}
	currentHost := strings.Trim(strings.TrimSpace(props.Value("guacd-hostname")), "[]")
	currentPort := strings.TrimSpace(props.Value("guacd-port"))
	managed := currentHost == "" ||
		currentHost == "127.0.0.1" || currentHost == "localhost" || currentHost == "::1" ||
		currentHost == host || currentHost == cfg.VM.IPAddress || currentHost == "10.0.2.15"
	if !managed {
		return false, "guacamole.properties の guacd-hostname は " + currentHost +
			" です。GuacWin のアプライアンス (" + host + ") を使う場合は設定画面から変更してください"
	}
	wantPort := strconv.Itoa(port)
	if currentHost == host && currentPort == wantPort {
		return false, ""
	}
	props.Set("guacd-hostname", host)
	props.Set("guacd-port", wantPort)
	if err := props.Save(); err != nil {
		return false, "guacamole.properties を保存できません: " + err.Error()
	}
	return true, ""
}
