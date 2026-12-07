package console

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"guacwin/src/config"
	"guacwin/src/consoleclient"
	"guacwin/src/logbus"
	"guacwin/src/supervisor"
)

// testServerWithMode starts a console with one bind mode. The listener and the
// recorded mode come from the same configuration the app uses.
func testServerWithMode(t *testing.T, mode string) (*Server, *config.Config, func()) {
	t.Helper()
	root := t.TempDir()
	cfg := config.Default(root)
	if err := cfg.SetConsoleBindMode(mode); err != nil {
		t.Fatal(err)
	}
	cfg.ConsolePort = freePort(t)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	bus := logbus.New(64)
	sup := supervisor.New(cfg, bus)
	srv, err := New(cfg, sup, bus)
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

// consoleRequest sends one request to the console. host replaces the Host
// header (the browser's address), headers add proxy headers and form is the
// POST body. It does not follow redirects: the status code of the form handler
// is what the test wants to see.
func consoleRequest(t *testing.T, cfg *config.Config, method, path, host string,
	headers map[string]string, form url.Values) *http.Response {
	t.Helper()
	var body io.Reader
	contentType := ""
	if form != nil {
		body = strings.NewReader(form.Encode())
		contentType = "application/x-www-form-urlencoded"
	}
	req, err := http.NewRequest(method, "http://"+cfg.ConsoleAddress()+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func closeBody(t *testing.T, resp *http.Response) {
	t.Helper()
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

func sessionForm(srv *Server, minutes string) url.Values {
	form := url.Values{}
	form.Set("token", srv.Token())
	form.Set("standardMinutes", minutes)
	return form
}

func standardMinutes(t *testing.T, cfg *config.Config) int {
	t.Helper()
	store, err := cfg.SessionStore()
	if err != nil {
		t.Fatal(err)
	}
	return store.Standard.Normalize().Minutes
}

// TestLoopbackModeAcceptsEveryNameOfThisComputer covers the report that a
// click in the console opened at http://127.0.0.1:38180 was refused as a
// request from another site. The three names of this computer are the same
// console: a browser tab opened on localhost, a bookmark on [::1], a local HTTP
// filter that rewrites Host to the machine name, and a page whose Origin names
// 127.0.0.1 while the Host header says localhost. All of them have to work, and
// another port or another machine still must not.
func TestLoopbackModeAcceptsEveryNameOfThisComputer(t *testing.T) {
	srv, cfg, stop := testServerWithMode(t, config.ConsoleBindLoopback)
	defer stop()

	port := strconv.Itoa(cfg.ConsolePort)
	hostname, _ := os.Hostname()
	cases := []struct {
		name    string
		host    string
		origin  string
		headers map[string]string
	}{
		{"127.0.0.1 page", "127.0.0.1:" + port, "http://127.0.0.1:" + port, nil},
		{"localhost page", "localhost:" + port, "http://localhost:" + port, nil},
		{"localhost page posting to 127.0.0.1", "127.0.0.1:" + port, "http://localhost:" + port, nil},
		{"127.0.0.1 page posting to localhost", "localhost:" + port, "http://127.0.0.1:" + port, nil},
		{"IPv6 loopback", "[::1]:" + port, "http://[::1]:" + port, nil},
		{"host name rewritten by a local filter", "127.0.0.1:" + port, "http://" + hostname + ":" + port, nil},
		{"Host rewritten to the host name", hostname + ":" + port, "http://127.0.0.1:" + port, nil},
		{"X-Forwarded-For alone", "127.0.0.1:" + port, "http://127.0.0.1:" + port, map[string]string{"X-Forwarded-For": "127.0.0.1"}},
	}
	for _, tc := range cases {
		headers := map[string]string{"Origin": tc.origin}
		for k, v := range tc.headers {
			headers[k] = v
		}
		resp := consoleRequest(t, cfg, http.MethodPost, "/session/save", tc.host, headers, sessionForm(srv, "42"))
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("%s: POST = %d, want 303", tc.name, resp.StatusCode)
		}
		closeBody(t, resp)
	}

	// A different port on this computer is a different site, and so is another
	// machine.
	for _, origin := range []string{
		"http://127.0.0.1:9",
		"http://192.168.1.99:" + port,
	} {
		resp := consoleRequest(t, cfg, http.MethodPost, "/session/save", "127.0.0.1:"+port,
			map[string]string{"Origin": origin}, sessionForm(srv, "15"))
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("Origin %q = %d, want 403", origin, resp.StatusCode)
		}
		closeBody(t, resp)
	}
	if got := standardMinutes(t, cfg); got == 15 {
		t.Fatal("a refused request must not change the session timeout")
	}
}

// TestLoopbackModeAcceptsNullOriginFromItsOwnPage covers the v1.1.5 report:
// "別のサイトからの操作は拒否しました (Origin が管理コンソールのアドレスと一致しません)
// 受信した Host: 127.0.0.1 Origin/Referer: null".
//
// A plain form post from the console's own page carries Origin: null (and no
// Referer) whenever the page's Referrer-Policy suppresses the origin, which the
// console did by sending no-referrer on every response. The form buttons have
// to work again, and a request that the browser itself marks as cross-site has
// to stay refused: that is the information the missing origin value removed.
func TestLoopbackModeAcceptsNullOriginFromItsOwnPage(t *testing.T) {
	srv, cfg, stop := testServerWithMode(t, config.ConsoleBindLoopback)
	defer stop()

	port := strconv.Itoa(cfg.ConsolePort)
	for _, tc := range []struct {
		name   string
		host   string
		header map[string]string
	}{
		{"form post, same-origin", "127.0.0.1:" + port, map[string]string{"Sec-Fetch-Site": "same-origin"}},
		{"form post, same-site", "127.0.0.1:" + port, map[string]string{"Sec-Fetch-Site": "same-site"}},
		{"opened from a bookmark", "127.0.0.1:" + port, map[string]string{"Sec-Fetch-Site": "none"}},
		{"browser without Sec-Fetch-Site", "127.0.0.1:" + port, nil},
		{"localhost, Origin null", "localhost:" + port, map[string]string{"Sec-Fetch-Site": "same-origin"}},
		{"IPv6 loopback, Origin null", "[::1]:" + port, map[string]string{"Sec-Fetch-Site": "same-origin"}},
	} {
		headers := map[string]string{"Origin": "null", "Referer": ""}
		for k, v := range tc.header {
			headers[k] = v
		}
		resp := consoleRequest(t, cfg, http.MethodPost, "/session/save", tc.host, headers, sessionForm(srv, "42"))
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("%s: POST = %d, want 303", tc.name, resp.StatusCode)
		}
		closeBody(t, resp)
	}

	// No Origin at all and no Referer (a command line tool, or a form post from
	// an old browser) is the same case.
	resp := consoleRequest(t, cfg, http.MethodPost, "/session/save", "127.0.0.1:"+port,
		nil, sessionForm(srv, "42"))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("no Origin/Referer = %d, want 303", resp.StatusCode)
	}
	closeBody(t, resp)

	// The browser says the request came from another site: refused, even with
	// the correct token and an Origin of null.
	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", "127.0.0.1:"+port,
		map[string]string{"Origin": "null", "Sec-Fetch-Site": "cross-site"}, sessionForm(srv, "15"))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site Origin null = %d, want 403", resp.StatusCode)
	}
	closeBody(t, resp)

	// A real Origin from another site stays refused, with or without the token.
	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", "127.0.0.1:"+port,
		map[string]string{"Origin": "http://evil.example", "Sec-Fetch-Site": "same-origin"}, sessionForm(srv, "15"))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin = %d, want 403", resp.StatusCode)
	}
	closeBody(t, resp)

	if got := standardMinutes(t, cfg); got == 15 {
		t.Fatal("a refused request must not change the session timeout")
	}
}

// TestConsoleSendsSameOriginReferrerPolicy guards the cause of the null origin:
// a no-referrer policy makes Chrome and Edge send Origin: null on every plain
// form post, so the console must never go back to it.
func TestConsoleSendsSameOriginReferrerPolicy(t *testing.T) {
	_, cfg, stop := testServerWithMode(t, config.ConsoleBindLoopback)
	defer stop()

	resp := consoleRequest(t, cfg, http.MethodGet, "/settings", cfg.ConsoleAddress(), nil, nil)
	defer closeBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /settings = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("Referrer-Policy = %q, want same-origin", got)
	}
	// Every form and the fetch() calls are allowed by this policy: the console's
	// own page is the only thing it may post to.
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") {
		t.Fatalf("Content-Security-Policy lost form-action: %q", csp)
	}
}

// TestLoopbackModeRefusesForeignHostAndProxyHeaders covers the strictest mode:
// only a browser on this computer may reach the console, and a request that
// carries proxy headers did not come from one.
func TestLoopbackModeRefusesForeignHostAndProxyHeaders(t *testing.T) {
	srv, cfg, stop := testServerWithMode(t, config.ConsoleBindLoopback)
	defer stop()

	resp := consoleRequest(t, cfg, http.MethodGet, "/api/status", "evil.example:38180", nil, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Host = %d, want 403", resp.StatusCode)
	}
	closeBody(t, resp)

	resp = consoleRequest(t, cfg, http.MethodGet, "/api/status", cfg.ConsoleAddress(),
		map[string]string{"X-Forwarded-Host": "guac.example.com"}, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("X-Forwarded-Host in loopback mode = %d, want 403", resp.StatusCode)
	}
	closeBody(t, resp)

	resp = consoleRequest(t, cfg, http.MethodGet, "/api/status", cfg.ConsoleAddress(), nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("local request = %d, want 200", resp.StatusCode)
	}
	closeBody(t, resp)

	// A POST from another site (mismatching Origin) is refused even with the
	// correct token.
	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", cfg.ConsoleAddress(),
		map[string]string{"Origin": "http://evil.example"}, sessionForm(srv, "45"))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin = %d, want 403", resp.StatusCode)
	}
	closeBody(t, resp)
	if got := standardMinutes(t, cfg); got == 45 {
		t.Fatal("a refused request must not change the session timeout")
	}

	// The same POST from the console's own page works.
	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", cfg.ConsoleAddress(),
		map[string]string{"Origin": cfg.ConsoleURL()[:len(cfg.ConsoleURL())-1]}, sessionForm(srv, "45"))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("same-origin POST = %d, want 303", resp.StatusCode)
	}
	closeBody(t, resp)
	if got := standardMinutes(t, cfg); got != 45 {
		t.Fatalf("standard timeout = %d, want 45", got)
	}
}

// TestLoopbackProxyModeAcceptsForwardedRequests covers mode 2: the socket stays
// on loopback, and a local reverse proxy may tell the console which host and
// scheme the browser used.
func TestLoopbackProxyModeAcceptsForwardedRequests(t *testing.T) {
	srv, cfg, stop := testServerWithMode(t, config.ConsoleBindLoopbackProxy)
	defer stop()

	proxyHeaders := map[string]string{
		"X-Forwarded-Host":  "guac.example.com",
		"X-Forwarded-Proto": "https",
		"X-Forwarded-For":   "203.0.113.7",
	}
	resp := consoleRequest(t, cfg, http.MethodGet, "/api/status", cfg.ConsoleAddress(), proxyHeaders, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("proxied GET = %d, want 200", resp.StatusCode)
	}
	var doc struct {
		ConsoleBind   string `json:"consoleBind"`
		ConsoleListen string `json:"consoleListen"`
		ConsoleURL    string `json:"consoleUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if doc.ConsoleBind != config.ConsoleBindLoopbackProxy {
		t.Fatalf("consoleBind = %q", doc.ConsoleBind)
	}
	if !strings.HasPrefix(doc.ConsoleListen, "127.0.0.1:") {
		t.Fatalf("proxy mode must keep the socket on loopback, listen = %q", doc.ConsoleListen)
	}
	if !strings.HasPrefix(doc.ConsoleURL, "http://127.0.0.1:") {
		t.Fatalf("consoleUrl must stay the client URL, got %q", doc.ConsoleURL)
	}

	// An HTTPS terminating proxy: the form POST carries the https Origin and
	// the forwarded host, which must pass.
	headers := map[string]string{
		"X-Forwarded-Host":  "guac.example.com",
		"X-Forwarded-Proto": "https",
		"Origin":            "https://guac.example.com",
	}
	resp = consoleRequest(t, cfg, http.MethodPost, "/settings/save", cfg.ConsoleAddress(), headers, func() url.Values {
		f := url.Values{}
		f.Set("token", srv.Token())
		f.Set("consoleBind", config.ConsoleBindLoopbackProxy)
		f.Set("tomcatPort", "38080")
		f.Set("shutdownPort", "38005")
		f.Set("guacdPort", "34822")
		f.Set("heapMB", "768")
		f.Set("memoryMB", "512")
		f.Set("cpus", "2")
		f.Set("autoStartMode", "none")
		return f
	}())
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("proxied settings POST = %d, want 303", resp.StatusCode)
	}
	closeBody(t, resp)

	// The RFC 7239 Forwarded header works the same way.
	headers = map[string]string{
		"Forwarded": `for=203.0.113.7;proto=https;host=guac.example.com`,
		"Origin":    "https://guac.example.com",
	}
	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", cfg.ConsoleAddress(), headers, sessionForm(srv, "90"))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("Forwarded header POST = %d, want 303", resp.StatusCode)
	}
	closeBody(t, resp)
	if got := standardMinutes(t, cfg); got != 90 {
		t.Fatalf("standard timeout = %d, want 90", got)
	}

	// A different site still cannot drive it.
	headers = map[string]string{
		"Forwarded": `for=203.0.113.7;proto=https;host=guac.example.com`,
		"Origin":    "https://evil.example",
	}
	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", cfg.ConsoleAddress(), headers, sessionForm(srv, "15"))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin through the proxy = %d, want 403", resp.StatusCode)
	}
	closeBody(t, resp)

	// Without forwarding headers the direct rules apply: a foreign Host is
	// still refused (DNS rebinding), loopback is accepted.
	resp = consoleRequest(t, cfg, http.MethodGet, "/api/status", "guac.example.com", nil, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("direct foreign Host = %d, want 403", resp.StatusCode)
	}
	closeBody(t, resp)
	resp = consoleRequest(t, cfg, http.MethodGet, "/api/status", cfg.ConsoleAddress(), nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("direct loopback request = %d, want 200", resp.StatusCode)
	}
	closeBody(t, resp)
}

// TestAllModeAcceptsLANHostAndMatchingOrigin covers mode 3: the browser opens
// http://<LAN IP>:38180/, so Host and Origin carry that address.
func TestAllModeAcceptsLANHostAndMatchingOrigin(t *testing.T) {
	srv, cfg, stop := testServerWithMode(t, config.ConsoleBindAll)
	defer stop()

	lanHost := "192.168.1.50:38180"
	resp := consoleRequest(t, cfg, http.MethodGet, "/api/status", lanHost, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("LAN Host = %d, want 200", resp.StatusCode)
	}
	var doc struct {
		ConsoleBind   string `json:"consoleBind"`
		ConsoleListen string `json:"consoleListen"`
		ConsoleURL    string `json:"consoleUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if doc.ConsoleBind != config.ConsoleBindAll {
		t.Fatalf("consoleBind = %q", doc.ConsoleBind)
	}
	if !strings.HasPrefix(doc.ConsoleListen, "0.0.0.0:") {
		t.Fatalf("listen = %q, want 0.0.0.0", doc.ConsoleListen)
	}
	if !strings.HasPrefix(doc.ConsoleURL, "http://127.0.0.1:") {
		t.Fatalf("consoleUrl must stay 127.0.0.1, got %q", doc.ConsoleURL)
	}

	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", lanHost,
		map[string]string{"Origin": "http://" + lanHost}, sessionForm(srv, "35"))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("LAN POST = %d, want 303", resp.StatusCode)
	}
	closeBody(t, resp)
	if got := standardMinutes(t, cfg); got != 35 {
		t.Fatalf("standard timeout = %d, want 35", got)
	}

	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", lanHost,
		map[string]string{"Origin": "http://192.168.1.99:38180"}, sessionForm(srv, "15"))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin in all mode = %d, want 403", resp.StatusCode)
	}
	closeBody(t, resp)

	// The tray and scripts send no Origin; the run token is still required, so
	// a request with it is accepted.
	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", lanHost, nil, sessionForm(srv, "25"))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("token-only POST = %d, want 303", resp.StatusCode)
	}
	closeBody(t, resp)

	resp = consoleRequest(t, cfg, http.MethodPost, "/session/save", lanHost, nil, url.Values{"standardMinutes": {"45"}})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST without token = %d, want 403", resp.StatusCode)
	}
	closeBody(t, resp)
}

// TestLogStreamHeadersSurviveAProxy covers the SSE headers a buffering proxy
// would otherwise hold back.
func TestLogStreamHeadersSurviveAProxy(t *testing.T) {
	_, cfg, stop := testServerWithMode(t, config.ConsoleBindLoopbackProxy)
	defer stop()

	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "http://"+cfg.ConsoleAddress()+"/api/logs", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-Host", "guac.example.com")
	req.Header.Set("X-Forwarded-Proto", "https")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("content type = %q", got)
	}
	if got := resp.Header.Get("X-Accel-Buffering"); got != "no" {
		t.Fatalf("X-Accel-Buffering = %q, want no", got)
	}
	if got := resp.Header.Get("Cache-Control"); !strings.Contains(got, "no-cache") {
		t.Fatalf("Cache-Control = %q", got)
	}
}

// TestSettingsPageShowsBindModesAndSavesChoice covers the WebUI card: the three
// modes are described, and saving one updates guacwin.json.
func TestSettingsPageShowsBindModesAndSavesChoice(t *testing.T) {
	srv, cfg, stop := testServerWithMode(t, config.ConsoleBindLoopback)
	defer stop()

	body := getPage(t, cfg.ConsoleURL()+"settings")
	for _, want := range []string{
		"管理コンソールの公開範囲",
		"127.0.0.1 (ローカルのみ)",
		"127.0.0.1 (内部でのプロキシ許可)",
		"0.0.0.0 (全インターフェース)",
		`name="consoleBind"`,
		"再起動",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("/settings に %q がありません", want)
		}
	}

	form := url.Values{}
	form.Set("token", srv.Token())
	form.Set("consoleBind", config.ConsoleBindAll)
	form.Set("tomcatPort", "38080")
	form.Set("shutdownPort", "38005")
	form.Set("guacdPort", "34822")
	form.Set("heapMB", "768")
	form.Set("memoryMB", "512")
	form.Set("cpus", "2")
	form.Set("autoStartMode", "none")
	resp := consoleRequest(t, cfg, http.MethodPost, "/settings/save", cfg.ConsoleAddress(), nil, form)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("save = %d, want 303", resp.StatusCode)
	}
	closeBody(t, resp)

	reloaded, err := config.Load(cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.ConsoleBindModeValue(); got != config.ConsoleBindAll {
		t.Fatalf("saved mode = %q", got)
	}
	if got := reloaded.ConsoleListenAddress(); !strings.HasPrefix(got, "0.0.0.0:") {
		t.Fatalf("saved listen = %q", got)
	}
	// The running listener keeps the old mode until a restart, and the page
	// says so.
	body = getPage(t, cfg.ConsoleURL()+"settings")
	if !strings.Contains(body, "再起動で反映") {
		t.Fatal("a saved mode that is not live must ask for a restart")
	}
}
