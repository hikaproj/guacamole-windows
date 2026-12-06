// Package guacproxy is the GuacWin session gateway.
//
// Apache Guacamole 1.6.0 expires auth tokens with one global timeout, which is
// fine as long as every user follows the standard. When the console stores
// individual rules (package session), api-session-timeout is raised to the
// longest rule so Guacamole never ends a longer session early, and this small
// loopback gateway enforces each user's own limit:
//
//	browser -> 127.0.0.1:<public port>  (the URL users already have)
//	              gateway             -> 127.0.0.1:<internal port> (Tomcat)
//
// The gateway knows which user a token belongs to from the /api/tokens answer
// at login, considers a request activity, keeps a session with an open
// WebSocket tunnel alive (a connected desktop is not idle), and answers 401 once
// the limit is reached. Guacamole's own client checks "HEAD api/session"
// periodically, so the login screen comes back by itself; the token is also
// revoked at Tomcat so the session is really gone.
//
// Nothing else is touched: the request and response bodies are streamed through
// unchanged, including the WebSocket tunnel and file transfers.
package guacproxy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"guacwin/src/session"
)

// Options configures the gateway.
type Options struct {
	// Listen is the public address, e.g. 127.0.0.1:38080.
	Listen string
	// Target is the Tomcat base URL, e.g. http://127.0.0.1:39080.
	Target *url.URL
	// Rules is the per-user rule set. It is read on every request, so a rule
	// saved in the console applies without a restart for new activity.
	Rules *session.Store
	// Logf receives one line per expiry and per gateway problem.
	Logf func(string, ...any)
	// Now is time.Now in production and a fake clock in tests.
	Now func() time.Time
}

// Server is the running gateway.
type Server struct {
	opts  Options
	proxy *httputil.ReverseProxy

	mu       sync.Mutex
	sessions map[string]*entry
	apiBase  string

	ln     net.Listener
	http   *http.Server
	closed chan struct{}
}

type entry struct {
	user   string
	last   time.Time
	openWS int
}

// New builds a gateway. It does not listen yet.
func New(opts Options) (*Server, error) {
	if opts.Listen == "" {
		return nil, errors.New("待ち受けアドレスがありません")
	}
	if opts.Target == nil || opts.Target.Host == "" {
		return nil, errors.New("転送先がありません")
	}
	if opts.Rules == nil {
		opts.Rules = session.NewStore(60)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	s := &Server{opts: opts, sessions: map[string]*entry{}, closed: make(chan struct{})}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(opts.Target)
			pr.SetXForwarded()
			// The Guacamole client builds absolute URLs from the Host header;
			// keep the public one so the browser stays on the public port.
			pr.Out.Host = pr.In.Host
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.opts.Logf("[guacwin] セッションゲートウェイ: 転送に失敗しました: %v", err)
			http.Error(w, "Guacamole に接続できません", http.StatusBadGateway)
		},
	}
	s.proxy = rp
	return s, nil
}

// Addr returns the address the gateway listens on after Start.
func (s *Server) Addr() string {
	if s.ln == nil {
		return s.opts.Listen
	}
	return s.ln.Addr().String()
}

// Start opens the listening socket and serves in the background.
func (s *Server) Start() error {
	ln, err := net.Listen("tcp", s.opts.Listen)
	if err != nil {
		return fmt.Errorf("セッションゲートウェイを %s で起動できません: %w", s.opts.Listen, err)
	}
	s.ln = ln
	s.http = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 20 * time.Second,
	}
	go func() {
		err := s.http.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.opts.Logf("[guacwin] セッションゲートウェイが停止しました: %v", err)
		}
		close(s.closed)
	}()
	go s.janitor()
	return nil
}

// Close stops the gateway.
func (s *Server) Close() error {
	if s.http == nil {
		return nil
	}
	err := s.http.Close()
	<-s.closed
	s.http = nil
	return err
}

// janitor forgets tokens nobody used for a day, so a long running service does
// not keep every login of the week in memory.
func (s *Server) janitor() {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			cutoff := s.opts.Now().Add(-24 * time.Hour)
			s.mu.Lock()
			for token, e := range s.sessions {
				if e.openWS == 0 && e.last.Before(cutoff) {
					delete(s.sessions, token)
				}
			}
			s.mu.Unlock()
		case <-s.closed:
			return
		}
	}
}

// ServeHTTP is the gateway entry point.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := requestToken(r)

	if token != "" {
		if s.expired(token) {
			s.deny(w, r, token)
			return
		}
		s.touch(token)
		if isUpgrade(r) {
			defer s.closeWS(token)
			s.openWS(token)
		}
	}

	if isLogin(r) {
		// Remember the deployment path (/guacamole/) so a revocation can be
		// addressed correctly whatever context path the user configured.
		if base := strings.TrimSuffix(r.URL.Path, "api/tokens"); base != "" {
			s.mu.Lock()
			s.apiBase = base
			s.mu.Unlock()
		}
		cw := &captureWriter{ResponseWriter: w, max: 1 << 20}
		s.proxy.ServeHTTP(cw, r)
		s.learn(cw.buffer.Bytes())
		return
	}

	s.proxy.ServeHTTP(w, r)
}

// requestToken returns the auth token exactly where Guacamole looks for it: the
// Guacamole-Token header first, then the token query parameter.
func requestToken(r *http.Request) string {
	if token := r.Header.Get("Guacamole-Token"); token != "" {
		return token
	}
	return r.URL.Query().Get("token")
}

func isLogin(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasSuffix(strings.TrimRight(r.URL.Path, "/"), "/api/tokens")
}

func isUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

// tokenOwner returns the user a token belongs to, or "" when the gateway did
// not see the login (a session that started before a restart).
func (s *Server) tokenOwner(token string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.sessions[token]; ok {
		return e.user
	}
	return ""
}

func (s *Server) ruleFor(token string) session.Rule {
	return s.opts.Rules.Effective(s.tokenOwner(token))
}

// expired reports whether the token has been idle past its user's limit. A
// token the gateway has not seen before (a session that existed before the
// gateway started, which cannot normally happen because Tomcat restarts with
// it) is accepted and tracked from now on; Guacamole's own timeout covers the
// time before that.
func (s *Server) expired(token string) bool {
	now := s.opts.Now()
	s.mu.Lock()
	e, ok := s.sessions[token]
	if !ok {
		s.sessions[token] = &entry{last: now}
		s.mu.Unlock()
		return false
	}
	if e.openWS > 0 {
		s.mu.Unlock()
		return false
	}
	last := e.last
	user := e.user
	s.mu.Unlock()
	return s.opts.Rules.Effective(user).Expired(last, now)
}

func (s *Server) touch(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.sessions[token]
	if !ok {
		e = &entry{}
		s.sessions[token] = e
	}
	e.last = s.opts.Now()
}

func (s *Server) openWS(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.sessions[token]
	if !ok {
		e = &entry{}
		s.sessions[token] = e
	}
	e.openWS++
	e.last = s.opts.Now()
}

func (s *Server) closeWS(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.sessions[token]; ok {
		if e.openWS > 0 {
			e.openWS--
		}
		e.last = s.opts.Now()
	}
}

// learn records the token and user of a successful login.
func (s *Server) learn(body []byte) {
	if len(body) == 0 {
		return
	}
	var result struct {
		AuthToken string `json:"authToken"`
		Username  string `json:"username"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.AuthToken == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.sessions[result.AuthToken]
	if !ok {
		e = &entry{}
		s.sessions[result.AuthToken] = e
	}
	e.user = result.Username
	e.last = s.opts.Now()
	s.opts.Logf("[guacwin] セッションを追跡します (ユーザー %q, 期限 %s)", result.Username,
		s.opts.Rules.Effective(result.Username).Label(s.opts.Rules.StandardMinutes()))
}

// deny answers 401 so the Guacamole client returns to the login screen, and
// revokes the token at Tomcat so the session is gone for real.
func (s *Server) deny(w http.ResponseWriter, r *http.Request, token string) {
	user := s.tokenOwner(token)
	if user == "" {
		user = "?"
	}
	s.opts.Logf("[guacwin] セッションの期限が切れました (ユーザー %q)。再ログインしてください", user)
	go s.revoke(token)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"message":"セッションの期限が切れました。もう一度ログインしてください。","statusCode":401}`))
}

func (s *Server) revoke(token string) {
	s.mu.Lock()
	base := s.apiBase
	s.mu.Unlock()
	if base == "" {
		base = "/"
	}
	target := strings.TrimRight(s.opts.Target.String(), "/") + base + "api/tokens/" + url.PathEscape(token)
	req, err := http.NewRequest(http.MethodDelete, target, nil)
	if err != nil {
		return
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		s.opts.Logf("[guacwin] 期限切れのセッションを破棄できませんでした: %v", err)
		return
	}
	_ = resp.Body.Close()
	s.mu.Lock()
	delete(s.sessions, token)
	s.mu.Unlock()
}

// captureWriter records the first bytes of a response while passing everything
// through unchanged. Only used for /api/tokens, whose answer is small JSON.
type captureWriter struct {
	http.ResponseWriter
	buffer bytes.Buffer
	max    int
}

func (c *captureWriter) Write(p []byte) (int, error) {
	if room := c.max - c.buffer.Len(); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		c.buffer.Write(p[:room])
	}
	return c.ResponseWriter.Write(p)
}

func (c *captureWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack is needed so a WebSocket upgrade on /api/tokens would still work.
func (c *captureWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := c.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijacking not supported")
	}
	return h.Hijack()
}

var _ io.Writer = (*captureWriter)(nil)
