package supervisor

import (
	"strings"
	"testing"

	"guacwin/src/config"
	"guacwin/src/guacxml"
	"guacwin/src/logbus"
)

// TestCheckUserMappingReleasesPinnedNLA covers the v1.1.8 upgrade path: a
// user-mapping.xml written by an older GuacWin loses the security=nla it never
// asked for, and the change is logged with the connection name.
func TestCheckUserMappingReleasesPinnedNLA(t *testing.T) {
	cfg := config.Default(t.TempDir())
	m := guacxml.Default()
	m.Users[0].Connections[0].Set("security", "nla")
	m.Users[0].Connections[0].Name = "Office-PC"
	if err := m.Save(cfg.UserMappingPath()); err != nil {
		t.Fatalf("save: %v", err)
	}

	bus := logbus.New(50)
	s := &Supervisor{bus: bus}
	s.checkUserMapping(cfg)

	reloaded, err := guacxml.Load(cfg.UserMappingPath())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := reloaded.Users[0].Connections[0].Get("security"); got != "" {
		t.Fatalf("security が残っています: %q", got)
	}
	if got := reloaded.Users[0].Connections[0].Get("hostname"); got == "" {
		t.Fatal("hostname が消えました")
	}

	var logged strings.Builder
	for _, line := range bus.Tail(50) {
		logged.WriteString(line.Text)
		logged.WriteString("\n")
	}
	if !strings.Contains(logged.String(), "Office-PC") {
		t.Fatalf("変更がログに出ていません: %s", logged.String())
	}

	// The second start must not touch the file again.
	s.checkUserMapping(cfg)
	var again strings.Builder
	for _, line := range bus.Tail(50) {
		again.WriteString(line.Text)
	}
	if strings.Count(again.String(), "Office-PC") != 1 {
		t.Fatalf("2 回目にも書き換えています: %s", again.String())
	}
}
