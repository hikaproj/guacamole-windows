package guacproxy

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"guacwin/src/session"
)

// clock is a settable clock for the gateway.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// backend is a Tomcat stand-in: it answers a login, any API call, and records
// token revocations.
type backend struct {
	mu      sync.Mutex
	revoked []string
	login   func(w http.ResponseWriter)
}

func newBackend(t *testing.T) (*backend, *httptest.Server) {
	b := &backend{}
	mux := http.NewServeMux()
	tokens := func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authToken":    "token-alice",
				"username":     "alice",
				"dataSource":   "default",
				"authProvider": "default",
			})
		case http.MethodDelete:
			token := strings.TrimPrefix(r.URL.Path, "/guacamole/api/tokens/")
			b.mu.Lock()
			b.revoked = append(b.revoked, token)
			b.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		}
	}
	mux.HandleFunc("/guacamole/api/tokens", tokens)
	mux.HandleFunc("/guacamole/api/tokens/", tokens)
	mux.HandleFunc("/guacamole/api/session", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/guacamole/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "INDEX")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return b, srv
}

func startGateway(t *testing.T, target string, rules *session.Store, clk *clock) (*Server, string) {
	t.Helper()
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	srv, err := New(Options{Listen: addr, Target: u, Rules: rules, Now: clk.Now})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, addr
}

func login(t *testing.T, gw string) string {
	t.Helper()
	resp, err := http.Post("http://"+gw+"/guacamole/api/tokens", "application/x-www-form-urlencoded",
		strings.NewReader("username=alice&password=secret"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		AuthToken string `json:"authToken"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body.AuthToken
}

func getWithToken(t *testing.T, gw, token string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodHead, "http://"+gw+"/guacamole/api/session", nil)
	req.Header.Set("Guacamole-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestPassThroughWithoutRules(t *testing.T) {
	_, backendSrv := newBackend(t)
	srv, gw := startGateway(t, backendSrv.URL, session.NewStore(60), &clock{t: time.Now()})
	if srv.Addr() != gw {
		t.Fatalf("Addr = %q, want %q", srv.Addr(), gw)
	}
	resp, err := http.Get("http://" + gw + "/guacamole/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "INDEX" {
		t.Fatalf("got %d %q", resp.StatusCode, body)
	}
}

func TestLoginIsLearnedAndUserRuleApplies(t *testing.T) {
	_, backendSrv := newBackend(t)
	rules := session.NewStore(60)
	rules.SetUser("alice", session.Rule{Mode: session.ModeMinutes, Minutes: 30})
	clk := &clock{t: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	_, gw := startGateway(t, backendSrv.URL, rules, clk)

	token := login(t, gw)
	if token != "token-alice" {
		t.Fatalf("token = %q", token)
	}

	// 29 minutes later the session is still usable.
	clk.Add(29 * time.Minute)
	if code := getWithToken(t, gw, token); code != http.StatusNoContent {
		t.Fatalf("status after 29 minutes = %d", code)
	}

	// 31 minutes of inactivity after the last request: refused.
	clk.Add(31 * time.Minute)
	if code := getWithToken(t, gw, token); code != http.StatusUnauthorized {
		t.Fatalf("status after 31 minutes = %d, want 401", code)
	}
}

func TestStandardRuleAppliesToOtherUsers(t *testing.T) {
	_, backendSrv := newBackend(t)
	rules := session.NewStore(10)
	rules.SetUser("someone-else", session.Rule{Mode: session.ModeMinutes, Minutes: 240})
	clk := &clock{t: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	_, gw := startGateway(t, backendSrv.URL, rules, clk)

	token := login(t, gw) // alice has no override: the 10 minute standard applies
	clk.Add(11 * time.Minute)
	if code := getWithToken(t, gw, token); code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 from the standard rule", code)
	}
}

func TestUnlimitedUserIsNeverExpired(t *testing.T) {
	_, backendSrv := newBackend(t)
	rules := session.NewStore(5)
	rules.SetUser("alice", session.Rule{Mode: session.ModeUnlimited})
	clk := &clock{t: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	_, gw := startGateway(t, backendSrv.URL, rules, clk)

	token := login(t, gw)
	clk.Add(48 * time.Hour)
	if code := getWithToken(t, gw, token); code != http.StatusNoContent {
		t.Fatalf("status = %d, want the unlimited user to stay logged in", code)
	}
}

func TestExpiredTokenIsRevokedAtTomcat(t *testing.T) {
	be, backendSrv := newBackend(t)
	rules := session.NewStore(60)
	rules.SetUser("alice", session.Rule{Mode: session.ModeMinutes, Minutes: 1})
	clk := &clock{t: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	_, gw := startGateway(t, backendSrv.URL, rules, clk)

	token := login(t, gw)
	clk.Add(2 * time.Minute)
	if code := getWithToken(t, gw, token); code != http.StatusUnauthorized {
		t.Fatalf("status = %d", code)
	}
	// revocation runs in the background
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		be.mu.Lock()
		found := len(be.revoked) == 1 && be.revoked[0] == token
		be.mu.Unlock()
		if found {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the expired token was not revoked at Tomcat")
}

func TestQueryParameterTokenIsAccepted(t *testing.T) {
	_, backendSrv := newBackend(t)
	rules := session.NewStore(60)
	rules.SetUser("alice", session.Rule{Mode: session.ModeMinutes, Minutes: 5})
	clk := &clock{t: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	_, gw := startGateway(t, backendSrv.URL, rules, clk)

	token := login(t, gw)
	clk.Add(6 * time.Minute)
	resp, err := http.Head("http://" + gw + "/guacamole/api/session?token=" + token)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

// TestOpenTunnelKeepsTheSessionAlive covers a connected desktop: while the
// WebSocket tunnel is open the user is not idle, so the session must survive
// its idle limit.
func TestOpenTunnelKeepsTheSessionAlive(t *testing.T) {
	// Backend that completes a WebSocket handshake and holds it open briefly.
	mux := http.NewServeMux()
	mux.HandleFunc("/guacamole/api/tokens", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"authToken": "token-alice", "username": "alice"})
	})
	mux.HandleFunc("/guacamole/api/session", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/guacamole/websocket-tunnel", func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", 500)
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			return
		}
		_, _ = buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = buf.Flush()
		time.Sleep(800 * time.Millisecond)
		_ = conn.Close()
	})
	upgraderSrv := httptest.NewServer(mux)
	defer upgraderSrv.Close()

	rules := session.NewStore(60)
	rules.SetUser("alice", session.Rule{Mode: session.ModeMinutes, Minutes: 1})
	clk := &clock{t: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	_, gw := startGateway(t, upgraderSrv.URL, rules, clk)

	token := login(t, gw)

	u, _ := url.Parse("http://" + gw)
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /guacamole/websocket-tunnel?token=%s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n", token, u.Host)
	br := bufio.NewReader(conn)
	line, err := br.ReadString('\n')
	if err != nil || !strings.Contains(line, "101") {
		t.Fatalf("websocket handshake failed: %q %v", line, err)
	}

	// Well past the one minute limit, but the tunnel is open.
	clk.Add(10 * time.Minute)
	if code := getWithToken(t, gw, token); code != http.StatusNoContent {
		t.Fatalf("status while the tunnel is open = %d, want 204", code)
	}

	// After the tunnel closes, the idle limit applies again. Wait for the
	// backend to drop the connection so the gateway has seen the close.
	_ = conn.Close()
	time.Sleep(1200 * time.Millisecond)
	clk.Add(2 * time.Minute)
	if code := getWithToken(t, gw, token); code != http.StatusUnauthorized {
		t.Fatalf("status after the tunnel closed = %d, want 401", code)
	}
}
