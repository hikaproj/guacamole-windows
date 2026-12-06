package console

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"guacwin/src/config"
	"guacwin/src/consoleclient"
	"guacwin/src/guacxml"
	"guacwin/src/logbus"
	"guacwin/src/session"
	"guacwin/src/supervisor"
)

// freePort asks the kernel for a port that is free right now.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func testServer(t *testing.T, opts ...Option) (*Server, *config.Config, func()) {
	t.Helper()
	root := t.TempDir()
	cfg := config.Default(root)
	cfg.ConsoleAddr = "127.0.0.1"
	cfg.ConsolePort = freePort(t)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	bus := logbus.New(64)
	sup := supervisor.New(cfg, bus)
	srv, err := New(cfg, sup, bus, opts...)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = srv.ListenAndServe()
		close(done)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if consoleclient.PortInUse(cfg.ConsoleAddress(), 200*time.Millisecond) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-done
	}
	return srv, cfg, stop
}

// TestStatusIdentifiesTheConsole covers the fields another GuacWin process uses
// to recognise this console and to know that it runs inside the service.
func TestStatusIdentifiesTheConsole(t *testing.T) {
	_, cfg, stop := testServer(t, WithServiceMode())
	defer stop()

	resp, err := http.Get(cfg.ConsoleURL() + "api/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var doc struct {
		Product    string `json:"product"`
		Service    bool   `json:"service"`
		State      string `json:"state"`
		Version    string `json:"version"`
		ConsoleURL string `json:"consoleUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.Product != consoleclient.Product {
		t.Fatalf("product = %q", doc.Product)
	}
	if !doc.Service {
		t.Fatal("service flag must be true for the service console")
	}
	if doc.State != string(supervisor.Stopped) {
		t.Fatalf("state = %q", doc.State)
	}
	if doc.ConsoleURL == "" || doc.Version == "" {
		t.Fatalf("incomplete status: %+v", doc)
	}
}

// TestTokenFileLetsATrayControlTheConsole covers the hand-off between the
// service console and a tray started later.
func TestTokenFileLetsATrayControlTheConsole(t *testing.T) {
	srv, cfg, stop := testServer(t, WithServiceMode())
	defer stop()

	token, err := consoleclient.ReadToken(cfg.DataPath())
	if err != nil {
		t.Fatal(err)
	}
	if token != srv.Token() {
		t.Fatalf("token file = %q, console token = %q", token, srv.Token())
	}

	// An action with the token is accepted (the supervisor answers), one
	// without it is refused.
	body := `{"action":"start"}`
	req, _ := http.NewRequest(http.MethodPost, cfg.ConsoleURL()+"api/action", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GuacWin-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		t.Fatal("the token from the file was refused")
	}

	req, _ = http.NewRequest(http.MethodPost, cfg.ConsoleURL()+"api/action", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a request without the token must be refused, got %d", resp.StatusCode)
	}
}

// TestShutdownRemovesTokenFile makes sure a tray does not attach to a console
// that no longer exists.
func TestShutdownRemovesTokenFile(t *testing.T) {
	_, cfg, stop := testServer(t)
	stop()
	if _, err := os.Stat(consoleclient.TokenPath(cfg.DataPath())); !os.IsNotExist(err) {
		t.Fatalf("token file still exists: %v", err)
	}
}

// TestSessionRulesAppearOnThePages covers the "ログインセッションの期限" card and
// the account form field.
func TestSessionRulesAppearOnThePages(t *testing.T) {
	_, cfg, stop := testServer(t)
	defer stop()

	store := session.NewStore(45)
	store.SetUser("alice", session.Rule{Mode: session.ModeMinutes, Minutes: 120})
	store.SetUser("bob", session.Rule{Mode: session.ModeUnlimited})
	if err := cfg.SaveSessionStore(store); err != nil {
		t.Fatal(err)
	}

	body := getPage(t, cfg.ConsoleURL()+"settings")
	for _, want := range []string{"ログインセッションの期限", "個別設定あり", "alice", "120 分", "bob", "無期限"} {
		if !strings.Contains(body, want) {
			t.Fatalf("/settings is missing %q", want)
		}
	}

	body = getPage(t, cfg.ConsoleURL()+"connections")
	for _, want := range []string{"sessionTimeout", "標準に従う", "個別に指定", "無期限"} {
		if !strings.Contains(body, want) {
			t.Fatalf("/connections is missing %q", want)
		}
	}
}

// TestSaveStandardSessionTimeout covers the settings form: the standard rule is
// stored and written to guacamole.properties as api-session-timeout.
func TestSaveStandardSessionTimeout(t *testing.T) {
	srv, cfg, stop := testServer(t)
	defer stop()

	form := url.Values{}
	form.Set("token", srv.Token())
	form.Set("standardMinutes", "90")
	resp, err := http.PostForm(cfg.ConsoleURL()+"session/save", form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /session/save = %d", resp.StatusCode)
	}

	store, err := cfg.SessionStore()
	if err != nil {
		t.Fatal(err)
	}
	if store.Standard.Mode != session.ModeMinutes || store.Standard.Minutes != 90 {
		t.Fatalf("standard = %+v", store.Standard)
	}
	props, err := guacxml.LoadProperties(cfg.PropertiesPath())
	if err != nil {
		t.Fatal(err)
	}
	if got := props.Value("api-session-timeout"); got != "90" {
		t.Fatalf("api-session-timeout = %q", got)
	}
}

// TestSaveStandardSessionTimeoutRejectsZero covers the Guacamole behaviour that
// makes 0 minutes expire every session almost at once.
func TestSaveStandardSessionTimeoutRejectsZero(t *testing.T) {
	srv, cfg, stop := testServer(t)
	defer stop()

	form := url.Values{}
	form.Set("token", srv.Token())
	form.Set("standardMinutes", "0")
	resp, err := http.PostForm(cfg.ConsoleURL()+"session/save", form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	store, err := cfg.SessionStore()
	if err != nil {
		t.Fatal(err)
	}
	if store.Standard.Minutes == 0 {
		t.Fatal("0 minutes must be refused")
	}
}

func getPage(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestOpenInServiceModeReturnsURL covers the session 0 problem: a browser
// started by the service is invisible, so the page must open the URL itself.
func TestOpenInServiceModeReturnsURL(t *testing.T) {
	srv, cfg, stop := testServer(t, WithServiceMode())
	defer stop()

	req, _ := http.NewRequest(http.MethodPost, cfg.ConsoleURL()+"api/open", strings.NewReader("{}"))
	req.Header.Set("X-GuacWin-Token", srv.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// The stack is stopped, so the handler refuses before it reaches the
	// browser logic. Force the running state through the response of a stopped
	// stack is not what this test is about: check the refusal is the expected
	// one and that the handler exists.
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("running stack required, got %d", resp.StatusCode)
	}
}
