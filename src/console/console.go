// Package console is the local web management console of GuacWin.
//
// It binds to loopback only, renders server-side HTML from embedded templates,
// streams the child process output over Server-Sent Events and edits the two
// Guacamole configuration files through small forms.
package console

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"guacwin/assets"
	"guacwin/src/config"
	"guacwin/src/consoleclient"
	"guacwin/src/guacxml"
	"guacwin/src/logbus"
	"guacwin/src/netcheck"
	"guacwin/src/platform"
	"guacwin/src/session"
	"guacwin/src/supervisor"
	"guacwin/src/tapdrv"
	"guacwin/src/tomcat"
	"guacwin/src/version"
	"guacwin/src/vm"
)

//go:embed templates/*.html static/* monaco
var content embed.FS

// Server is the management console.
type Server struct {
	cfg   *config.Config
	sup   *supervisor.Supervisor
	bus   *logbus.Bus
	token string
	// bindMode is the mode the listener was opened with. The settings page
	// compares it with the saved mode, so a change can say "restart to apply".
	bindMode string
	// service is true when the console runs inside the Windows service. A
	// browser started from session 0 would be invisible to the user, so the
	// pages then return the Guacamole URL instead of opening it themselves.
	service bool
	// proxiedOnce logs the first request that arrives through a trusted
	// reverse proxy, so the log shows the forwarded host and client once
	// without printing a line per request.
	proxiedOnce sync.Once
	pages       map[string]*template.Template
	mux         *http.ServeMux
	srv         *http.Server
}

// Option customises the console at construction time.
type Option func(*Server)

// WithServiceMode marks the console as the one running inside the Windows
// service: it is managed over the loopback port and cannot open a browser on
// the user's desktop (the service has no desktop).
func WithServiceMode() Option {
	return func(s *Server) { s.service = true }
}

// New builds the console. It does not start listening.
func New(cfg *config.Config, sup *supervisor.Supervisor, bus *logbus.Bus, opts ...Option) (*Server, error) {
	s := &Server{
		cfg:      cfg,
		sup:      sup,
		bus:      bus,
		token:    randomToken(),
		bindMode: cfg.ConsoleBindModeValue(),
		pages:    map[string]*template.Template{},
		mux:      http.NewServeMux(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	funcs := template.FuncMap{
		"icon":          func(name string) template.HTML { return template.HTML(assets.SVG(name)) },
		"stateLabel":    stateLabel,
		"stateClass":    stateClass,
		"protocolName":  guacxml.ProtocolLabel,
		"autoStartName": autoStartModeName,
		"int":           func(i int) string { return strconv.Itoa(i) },
		"pct": func(part, total float64) string {
			if total <= 0 {
				return "0"
			}
			v := part / total * 100
			return strconv.FormatFloat(v, 'f', 0, 64)
		},
		"datetime":  func(t time.Time) string { return t.Format("2006-01-02 15:04:05") },
		"clock":     func(t time.Time) string { return t.Format("15:04:05") },
		"lower":     strings.ToLower,
		"add":       func(a, b int) int { return a + b },
		"same":      func(a, b any) bool { return fmt.Sprint(a) == fmt.Sprint(b) },
		"fieldsAll": func(c guacxml.Connection) []fieldView { return fieldViews(c) },
		"customParams": func(c guacxml.Connection) string {
			var lines []string
			for _, pr := range c.Params {
				if !guacxml.KnownParam(c.Protocol, pr.Name) {
					lines = append(lines, pr.Name+"="+pr.Value)
				}
			}
			return strings.Join(lines, "\n")
		},
		"newFields": func() []fieldView { return fieldViews(guacxml.Connection{}) },
		"fval":      func(values map[string]string, name string) string { return values[name] },
		"groupOpen": func(g guacxml.FieldGroup, values map[string]string) bool {
			if g.Open {
				return true
			}
			for _, f := range g.Fields {
				if values[f.Name] != "" {
					return true
				}
			}
			return false
		},
		"groupMarked": func(g guacxml.FieldGroup, values map[string]string) bool {
			for _, f := range g.Fields {
				if values[f.Name] != "" {
					return true
				}
			}
			return false
		},
	}
	names := []string{"dashboard", "connections", "settings", "properties", "xml", "logs", "about"}
	for _, name := range names {
		tpl, err := template.New("layout").Funcs(funcs).ParseFS(content,
			"templates/layout.html", "templates/fields.html", "templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("テンプレート %s を読み込めません: %w", name, err)
		}
		s.pages[name] = tpl
	}
	s.routes()
	return s, nil
}

func randomToken() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "guacwin"
	}
	return hex.EncodeToString(buf)
}

// URL returns the address the console listens on.
func (s *Server) URL() string { return s.cfg.ConsoleURL() }

// Token is the per-run form token (exposed for the tray to open an authorised URL).
func (s *Server) Token() string { return s.token }

func (s *Server) routes() {
	staticFS, _ := fs.Sub(content, "static")
	s.mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))
	monacoFS, _ := fs.Sub(content, "monaco")
	s.mux.Handle("/static/monaco/", http.StripPrefix("/static/monaco/", http.FileServer(http.FS(monacoFS))))
	s.mux.HandleFunc("/icons/", s.handleIcon)
	s.mux.HandleFunc("/api/status", s.handleStatus)
	s.mux.HandleFunc("/api/debug-ssh", s.handleDebugSSH)
	s.mux.HandleFunc("/api/net-diag", s.handleNetDiag)
	s.mux.HandleFunc("/api/tap-adapters", s.handleTapAdapters)
	s.mux.HandleFunc("/api/tap-install", s.handleTapInstall)
	s.mux.HandleFunc("/api/tap-rename", s.handleTapRename)
	s.mux.HandleFunc("/api/guacd-probe", s.handleGuacdProbe)
	s.mux.HandleFunc("/api/logs", s.handleLogStream)
	s.mux.HandleFunc("/api/action", s.handleAction)
	s.mux.HandleFunc("/api/open", s.handleOpen)
	s.mux.HandleFunc("/connections/save", s.handleSaveConnection)
	s.mux.HandleFunc("/connections/delete", s.handleDeleteConnection)
	s.mux.HandleFunc("/connections/rename", s.handleRenameConnection)
	s.mux.HandleFunc("/connections/fix-loopback", s.handleFixLoopbackConnections)
	s.mux.HandleFunc("/connections/check", s.handleCheckConnection)
	s.mux.HandleFunc("/account/save", s.handleSaveAccount)
	s.mux.HandleFunc("/accounts/add", s.handleAddAccount)
	s.mux.HandleFunc("/accounts/delete", s.handleDeleteAccount)
	s.mux.HandleFunc("/settings/save", s.handleSaveSettings)
	s.mux.HandleFunc("/session/save", s.handleSaveSession)
	s.mux.HandleFunc("/settings/autostart/apply", s.handleApplyAutoStart)
	s.mux.HandleFunc("/settings/autostart/app", s.handleOpenAutoStartApp)
	s.mux.HandleFunc("/properties/save", s.handleSaveProperties)
	s.mux.HandleFunc("/api/user-mapping-xml", s.handleUserMappingXML)
	s.mux.HandleFunc("/logs", s.handleLogsPage)
	s.mux.HandleFunc("/connections", s.handleConnectionsPage)
	s.mux.HandleFunc("/settings", s.handleSettingsPage)
	s.mux.HandleFunc("/properties", s.handlePropertiesPage)
	s.mux.HandleFunc("/xml", s.handleXMLPage)
	s.mux.HandleFunc("/about", s.handleAboutPage)
	s.mux.HandleFunc("/", s.handleDashboard)
}

// handler wraps everything with security headers and routing.
func (s *Server) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// same-origin keeps the referrer inside this console and never sends it
		// to another site. The Origin check that made a no-referrer policy break
		// every form is gone since v1.1.7, but same-origin is still the right
		// default for these pages.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; worker-src 'self' blob:; form-action 'self'; frame-ancestors 'none'")
		// The Origin / Referer / Sec-Fetch-Site and Host checks are gone since
		// v1.1.7: a browser, a local HTTP filter and a reverse proxy all put
		// different values there, and every one of them was a false 403. The
		// bind address and the per-run token below are what protect the
		// console now.
		origin := s.resolveOrigin(r)
		if origin.Proxied {
			s.proxiedOnce.Do(func() {
				s.bus.Addf("[guacwin] リバースプロキシ経由のアクセスを受け付けました (host=%s, proto=%s, client=%s)",
					origin.Host, origin.Proto, origin.Client)
			})
		}
		s.mux.ServeHTTP(w, r)
	})
}

// ListenAndServe starts the HTTP server and blocks.
//
// The per-run token is written to the data directory before the socket is
// opened, so a tray or a second console that starts a moment later can send
// requests to this one instead of starting a second stack.
func (s *Server) ListenAndServe() error {
	s.srv = &http.Server{
		Addr:              s.cfg.ConsoleListenAddress(),
		Handler:           s.handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ln, err := net.Listen("tcp", s.cfg.ConsoleListenAddress())
	if err != nil {
		return fmt.Errorf("管理コンソールを %s で起動できません: %w", s.cfg.ConsoleListenAddress(), err)
	}
	s.writeTokenFile()
	return s.srv.Serve(ln)
}

// writeTokenFile stores the form token for the tray and for a second console.
// A failure to write it is not fatal: the console itself still works, and a
// later start simply reports that it could not control the running one.
func (s *Server) writeTokenFile() {
	path := consoleclient.TokenPath(s.cfg.DataPath())
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.bus.Addf("[guacwin] 管理コンソールのトークンを書き込めません: %v", err)
		return
	}
	if err := os.WriteFile(path, []byte(s.token+"\n"), 0o600); err != nil {
		s.bus.Addf("[guacwin] 管理コンソールのトークンを書き込めません: %v", err)
	}
}

// Shutdown stops the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.srv == nil {
		return nil
	}
	err := s.srv.Shutdown(ctx)
	// Nobody can control a stopped console: drop the token so a tray that
	// starts later does not try to attach to it.
	_ = os.Remove(consoleclient.TokenPath(s.cfg.DataPath()))
	return err
}

// ---------------------------------------------------------------- pages

type pageData struct {
	Page      string
	Title     string
	Token     string
	Version   string
	Commit    string
	Status    supervisor.Status
	Config    *config.Config
	Appliance vm.Status
	Mapping   *guacxml.Mapping
	Account   *guacxml.User
	// Accounts is every <authorize> in user-mapping.xml. Account is the one
	// the page currently edits (the ?account= query, or the first account).
	Accounts   []guacxml.User
	NameIssues []guacxml.NameIssue
	Notice     string
	Problem    string
	Logs       []logbus.Line
	Now        time.Time
	Hostname   string
	Protocols  []string
	Catalog    []guacxml.Protocol

	PropertyCatalog []guacxml.Property
	PropertyValues  map[string]string
	ExtraProperties string

	XMLPath     string
	UserMapping string

	// AutoStart is the mode the settings page shows (the saved mode, or what
	// the service / startup shortcut currently says) plus the OS side state.
	AutoStartMode  string
	AutoStartDelay int
	AutoStartState platform.AutoStartState
	// AutoStartOS is what Windows currently does. When it is not the saved
	// mode, AutoStartNeedsApply asks the page to offer "管理者権限で適用".
	AutoStartOS             autoStartStatus
	AutoStartNeedsApply     bool
	AutoStartNeedsElevation bool
	AutoStartPrivileged     bool
	// AutoStartAppAvailable reports that guacwin-autostart.exe sits next to the
	// launcher, so the settings page can offer to open it.
	AutoStartAppAvailable bool

	// Session describes the login session expiry rules (standard plus the
	// per-user overrides) for the settings and connections pages.
	Session sessionView
	// LoopbackUses lists connections whose host is the local machine, which
	// the guacd appliance cannot reach as written.
	LoopbackUses []guacxml.LoopbackUse
	// AccountSessionMode and AccountSessionMinutes are the rule of the account
	// the connections page edits.
	AccountSessionMode    string
	AccountSessionMinutes int

	// Console describes where the management console listens and how this
	// request reached it, for the settings card that picks the bind mode.
	Console consoleView

	// DebugSSH is the temporary SSH server state inside the appliance.
	DebugSSH supervisor.DebugSSH
	// SSNetwork describes the
	// appliance's network mode (NAT or a single LAN address) for the settings
	// and dashboard cards.
	Network networkView
	// ApplianceStale is true when the cached appliance was built by an older
	// GuacWin and still runs the old guest init.
	ApplianceStale bool
	// TapDriverVersion names the official OpenVPN TAP-Windows release the
	// settings page offers to install.
	TapDriverVersion string
}

// networkView feeds the "guacd アプライアンスのネットワーク" card.
type networkView struct {
	Mode         string
	Bridged      bool
	Summary      string
	IPMode       string
	TapAdapter   string
	IPAddress    string
	PrefixLength int
	Netmask      string
	Gateway      string
	DNS          string
	MacAddress   string
	GuacdAddr    string
	GuestAddress string
	SSHEndpoint  string

	// Live is the appliance's own report of its network: the address it holds
	// right now, the gateway and DNS it actually uses. LiveIP is empty until
	// the guest has answered (the page shows "取得中..." then).
	LiveIP      string
	LivePrefix  int
	LiveCIDR    string
	LiveGateway string
	LiveDNS     string
	LiveIface   string
	LiveMode    string
	LiveSource  string
	LiveUpdated string
	LiveError   string
}

// consoleView feeds the "管理コンソールの公開範囲" card.
type consoleView struct {
	// Mode is the saved mode; RunningMode is the one the listener uses, so a
	// change can show "restart to apply".
	Mode         string
	RunningMode  string
	RunningLabel string
	Label        string
	Listen       string
	URL          string
	LANURLs      []string
	// RequestHost / RequestProto / Proxied describe this request: through a
	// reverse proxy the browser's host differs from 127.0.0.1.
	RequestHost  string
	RequestProto string
	Proxied      bool
	// NeedsRestart is true when the saved mode differs from the running one.
	NeedsRestart bool
}

// sessionView feeds the "ログインセッションの期限" card and the account form.
type sessionView struct {
	StandardMode    string
	StandardMinutes int
	ServerMinutes   int
	Gateway         bool
	Users           []sessionRow
	// StandardLabel is the human readable standard ("60 分" / "無期限").
	StandardLabel string
}

type sessionRow struct {
	Username string
	Label    string
	Mode     string
	Minutes  int
}

// liveUpdatedLabel renders when the address was last read from the guest.
func liveUpdatedLabel(st supervisor.NetworkState) string {
	if st.Updated.IsZero() {
		return ""
	}
	return st.Updated.Format("15:04:05")
}

// fieldView feeds templates/fields.html: one protocol's parameter groups with
// the values a connection already has (or the protocol defaults).
type fieldView struct {
	Protocol string
	Label    string
	Active   bool
	Values   map[string]string
	Groups   []guacxml.FieldGroup
}

func fieldViews(conn guacxml.Connection) []fieldView {
	out := make([]fieldView, 0, len(guacxml.Catalog()))
	for _, p := range guacxml.Catalog() {
		vals := map[string]string{}
		for _, pr := range guacxml.DefaultParams(p.ID) {
			vals[pr.Name] = pr.Value
		}
		active := conn.Protocol == p.ID
		if conn.Protocol == "" {
			active = p.ID == "rdp"
		}
		if conn.Protocol == p.ID {
			for _, pr := range conn.Params {
				vals[pr.Name] = pr.Value
			}
		}
		out = append(out, fieldView{
			Protocol: p.ID,
			Label:    p.Label,
			Active:   active,
			Values:   vals,
			Groups:   p.Groups,
		})
	}
	return out
}

func (s *Server) base(r *http.Request, page, title string) pageData {
	m, err := guacxml.Load(s.cfg.UserMappingPath())
	problem := ""
	if err != nil {
		problem = err.Error()
		m = guacxml.Default()
	}
	account := m.PrimaryUser()
	if wanted := strings.TrimSpace(r.URL.Query().Get("account")); wanted != "" {
		if u := m.User(wanted); u != nil {
			account = u
		} else if problem == "" {
			problem = fmt.Sprintf("アカウント %q が見つかりません。先頭のアカウントを表示しています", wanted)
		}
	}
	hostname, _ := os.Hostname()
	props, propErr := guacxml.LoadProperties(s.cfg.PropertiesPath())
	values := map[string]string{}
	extra := ""
	if propErr != nil {
		if problem == "" {
			problem = propErr.Error()
		}
	} else {
		known := map[string]bool{}
		for _, p := range guacxml.PropertiesCatalog() {
			known[p.Name] = true
			values[p.Name] = props.Value(p.Name)
		}
		var lines []string
		for name, value := range props.All() {
			if !known[name] {
				lines = append(lines, name+": "+value)
			}
		}
		sort.Strings(lines)
		extra = strings.Join(lines, "\n")
	}
	mappingText := ""
	if data, err := os.ReadFile(s.cfg.UserMappingPath()); err == nil {
		mappingText = string(data)
	}
	// Reading the service and startup folder costs a few processes, so only the
	// pages that show the setting ask for it.
	autoState := platform.AutoStartState{}
	autoMode := s.cfg.AutoStartMode
	autoStatus := autoStartStatus{OSMode: config.AutoStartNone}
	if page == "settings" || page == "dashboard" {
		autoState = platform.InspectAutoStart()
		autoStatus = inspectAutoStartStatus(s.cfg, autoState)
		if autoMode == "" {
			autoMode = autoStatus.OSMode
		}
	}
	sessionRules, sessionErr := s.cfg.SessionStore()
	if sessionErr != nil && problem == "" {
		problem = sessionErr.Error()
	}
	view := sessionView{StandardLabel: "60 分", StandardMode: session.ModeMinutes, StandardMinutes: 60}
	if sessionRules != nil {
		view.StandardMode = sessionRules.Standard.Normalize().Mode
		view.StandardMinutes = sessionRules.Standard.Normalize().Minutes
		view.ServerMinutes = sessionRules.ServerMinutes()
		view.Gateway = sessionRules.RequiresGateway()
		view.StandardLabel = standardRuleLabel(sessionRules)
		for _, name := range sessionRules.Usernames() {
			rule, _ := sessionRules.Rule(name)
			view.Users = append(view.Users, sessionRow{
				Username: name,
				Label:    rule.Normalize().Label(sessionRules.StandardMinutes()),
				Mode:     rule.Normalize().Mode,
				Minutes:  rule.Normalize().Minutes,
			})
		}
	}
	consoleInfo := consoleView{
		Mode:         s.cfg.ConsoleBindModeValue(),
		RunningMode:  s.bindMode,
		RunningLabel: config.ConsoleBindModeLabel(s.bindMode),
		Label:        config.ConsoleBindModeLabel(s.cfg.ConsoleBindModeValue()),
		Listen:       s.cfg.ConsoleListenAddress(),
		URL:          s.cfg.ConsoleURL(),
		LANURLs:      s.cfg.ConsoleLANURLs(),
		RequestHost:  r.Host,
		RequestProto: "http",
		NeedsRestart: s.cfg.ConsoleBindModeValue() != s.bindMode,
	}
	origin := s.resolveOrigin(r)
	consoleInfo.RequestHost = origin.Host
	consoleInfo.RequestProto = origin.Proto
	consoleInfo.Proxied = origin.Proxied
	accountMode := session.ModeStandard
	accountMinutes := 0
	if sessionRules != nil && account != nil {
		if rule, ok := sessionRules.Rule(account.Username); ok {
			accountMode = rule.Normalize().Mode
			accountMinutes = rule.Normalize().Minutes
		}
	}
	appliance := vm.Inspect(s.cfg)
	// The pages show the last report from the appliance and keep it current
	// through the status poll; rendering must not wait for the serial channel.
	live := s.sup.NetworkState()
	return pageData{
		Page:                    page,
		Title:                   title,
		Token:                   s.token,
		Version:                 version.Version,
		Commit:                  version.Commit,
		Status:                  s.sup.Status(),
		Config:                  s.cfg,
		Appliance:               appliance,
		Mapping:                 m,
		Account:                 account,
		Accounts:                m.Users,
		NameIssues:              m.NameIssues(),
		Problem:                 problem,
		Now:                     time.Now(),
		Hostname:                hostname,
		Protocols:               guacxml.Protocols(),
		Catalog:                 guacxml.Catalog(),
		PropertyCatalog:         guacxml.PropertiesCatalog(),
		PropertyValues:          values,
		ExtraProperties:         extra,
		XMLPath:                 s.cfg.UserMappingPath(),
		UserMapping:             mappingText,
		AutoStartMode:           autoMode,
		AutoStartDelay:          s.cfg.AutoStartDelaySeconds,
		AutoStartState:          autoState,
		AutoStartOS:             autoStatus,
		AutoStartNeedsApply:     autoStatus.NeedsApply,
		AutoStartNeedsElevation: autoStatus.NeedsElevation,
		AutoStartPrivileged:     autoStatus.Privileged,
		AutoStartAppAvailable:   autoStartAppAvailable(),
		LoopbackUses:            m.LoopbackConnections(),
		Session:                 view,
		AccountSessionMode:      accountMode,
		AccountSessionMinutes:   accountMinutes,
		Console:                 consoleInfo,
		DebugSSH:                s.sup.DebugSSHStatus(),
		Network: networkView{
			Mode:         s.cfg.NetworkModeValue(),
			Bridged:      s.cfg.Bridged(),
			Summary:      s.cfg.NetworkSummary(),
			IPMode:       s.cfg.IPModeValue(),
			TapAdapter:   s.cfg.VM.TapAdapter,
			IPAddress:    s.cfg.VM.IPAddress,
			PrefixLength: s.cfg.VM.PrefixLength,
			Netmask:      s.cfg.VM.Netmask,
			Gateway:      s.cfg.VM.Gateway,
			DNS:          s.cfg.VM.DNS,
			MacAddress:   s.cfg.VM.MacAddress,
			GuacdAddr:    s.sup.GuacdEndpoint(),
			GuestAddress: s.sup.GuestAddress(),
			SSHEndpoint:  s.sup.SSHEndpointString(),
			LiveIP:       live.Address,
			LivePrefix:   live.Prefix,
			LiveCIDR:     live.CIDR(),
			LiveGateway:  live.Gateway,
			LiveDNS:      live.DNSList(),
			LiveIface:    live.Interface,
			LiveMode:     live.Mode,
			LiveSource:   live.Source,
			LiveUpdated:  liveUpdatedLabel(live),
			LiveError:    live.Error,
		},
		ApplianceStale:   appliance.Stale,
		TapDriverVersion: tapdrv.DriverVersion,
	}
}

func (s *Server) render(w http.ResponseWriter, page string, data pageData) {
	tpl, ok := s.pages[page]
	if !ok {
		http.Error(w, "unknown page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tpl.ExecuteTemplate(w, "layout.html", data); err != nil {
		// The response may already be partially written; log instead of crashing.
		s.bus.Addf("[guacwin] テンプレート %s の描画に失敗しました: %v", page, err)
	}
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data := s.base(r, "dashboard", "ダッシュボード")
	data.Logs = s.bus.Tail(120)
	data.Notice, data.Problem = flash(r, data.Problem)
	s.render(w, "dashboard", data)
}

func (s *Server) handleConnectionsPage(w http.ResponseWriter, r *http.Request) {
	data := s.base(r, "connections", "接続")
	data.Notice, data.Problem = flash(r, data.Problem)
	s.render(w, "connections", data)
}

func (s *Server) handleSettingsPage(w http.ResponseWriter, r *http.Request) {
	data := s.base(r, "settings", "設定")
	data.Notice, data.Problem = flash(r, data.Problem)
	s.render(w, "settings", data)
}

func (s *Server) handlePropertiesPage(w http.ResponseWriter, r *http.Request) {
	data := s.base(r, "properties", "Guacamole 設定")
	data.Notice, data.Problem = flash(r, data.Problem)
	s.render(w, "properties", data)
}

func (s *Server) handleXMLPage(w http.ResponseWriter, r *http.Request) {
	data := s.base(r, "xml", "XML エディタ")
	data.Notice, data.Problem = flash(r, data.Problem)
	s.render(w, "xml", data)
}

func (s *Server) handleLogsPage(w http.ResponseWriter, r *http.Request) {
	data := s.base(r, "logs", "ログ")
	data.Logs = s.bus.Tail(400)
	s.render(w, "logs", data)
}

func (s *Server) handleAboutPage(w http.ResponseWriter, r *http.Request) {
	data := s.base(r, "about", "このソフトウェアについて")
	s.render(w, "about", data)
}

// ---------------------------------------------------------------- api

// statusDocument is the /api/status answer: the supervisor snapshot plus the
// fields that let another GuacWin process recognise this console (product and
// version) and know whether it may act on its behalf (service).
type statusDocument struct {
	supervisor.Status
	Product string `json:"product"`
	Version string `json:"version"`
	Service bool   `json:"service"`
	// ConsoleBind is the mode the running console was started with and
	// ConsoleListen the interface it binds. They let a settings page (or a
	// script) see that a saved mode still waits for a restart.
	ConsoleBind   string `json:"consoleBind"`
	ConsoleListen string `json:"consoleListen"`
	// DebugSSH is the temporary SSH state inside the appliance, so the page can
	// show it live without reloading.
	DebugSSH supervisor.DebugSSH `json:"debugSsh"`
	// NetworkMode, GuestAddress and GuacdProbe describe how Guacamole reaches
	// guacd in the running mode. Network is the appliance's own report (the IP
	// it holds now, its gateway and DNS) and is what the pages show live.
	NetworkMode  string                `json:"networkMode"`
	GuestAddress string                `json:"guestAddress,omitempty"`
	SSHEndpoint  string                `json:"sshEndpoint"`
	GuacdProbe   supervisor.GuacdProbe `json:"guacdProbe"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	// The dashboard polls this every two seconds. The guest address is read at
	// most once every few seconds so the serial channel is not flooded while
	// still following a renewed DHCP lease.
	s.sup.RefreshNetworkStateAsync(5 * time.Second)
	writeJSON(w, statusDocument{
		Status:        s.sup.Status(),
		Product:       consoleclient.Product,
		Version:       version.Version,
		Service:       s.service,
		ConsoleBind:   s.bindMode,
		ConsoleListen: s.cfg.ConsoleListenAddress(),
		DebugSSH:      s.sup.DebugSSHStatus(),
		NetworkMode:   s.cfg.NetworkModeValue(),
		GuestAddress:  s.sup.GuestAddress(),
		SSHEndpoint:   s.sup.SSHEndpointString(),
		GuacdProbe:    s.sup.LastGuacdProbe(),
	})
}

func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}
	if s.sup.Status().State != supervisor.Running {
		writeJSONStatus(w, http.StatusConflict, map[string]any{"ok": false, "error": "起動していません"})
		return
	}
	// A browser started by a Windows service lives in session 0, where nobody
	// can see it. Return the URL and let the page open it in the user's own
	// session instead.
	if s.service {
		writeJSON(w, map[string]any{"ok": true, "url": s.cfg.GuacamoleURL(), "external": true})
		return
	}
	if err := platform.OpenBrowser(s.cfg.GuacamoleURL()); err != nil {
		writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "url": s.cfg.GuacamoleURL()})
}

// handleGuacdProbe answers with a real Guacamole handshake against the guacd
// endpoint, so "Guacamole につながらない" has a visible cause: either guacd
// answers (and the problem is elsewhere) or the dashboard shows why it does not.
func (s *Server) handleGuacdProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}
	probe := s.sup.ProbeGuacdNow()
	writeJSON(w, map[string]any{"ok": probe.OK, "guacdProbe": probe, "guacdAddr": s.sup.GuacdEndpoint()})
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "リクエストが不正です"})
		return
	}
	var err error
	switch req.Action {
	case "start":
		if s.cfg.VM.Enabled && !vm.Ready(s.cfg) {
			err = errors.New("guacd アプライアンスが未作成です。先に「アプライアンスを取得」を実行してください")
			break
		}
		if !tomcat.Ready(s.cfg) {
			err = errors.New("Tomcat / JRE / guacamole.war が見つかりません。scripts\\fetch-runtime.ps1 を実行してください")
			break
		}
		err = s.sup.Start()
	case "stop":
		err = s.sup.Stop()
	case "restart":
		err = s.sup.Restart()
	case "prepare-vm":
		go func() {
			p := vm.Preparer{Cfg: s.cfg, Log: s.bus.Addf, Force: false}
			if err := p.Prepare(context.Background()); err != nil {
				s.bus.Addf("[guacwin] アプライアンスの作成に失敗しました: %v", err)
			} else {
				s.bus.Addf("[guacwin] アプライアンスを作成しました")
			}
		}()
	case "prepare-tomcat":
		err = tomcat.Prepare(s.cfg, func(f string, a ...any) { s.bus.Addf("[guacwin] "+f, a...) })
	default:
		err = fmt.Errorf("不明な操作です: %q", req.Action)
	}
	if err != nil {
		writeJSONStatus(w, http.StatusConflict, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "state": s.sup.Status().State})
}

func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	tail := 0
	if v := r.URL.Query().Get("tail"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 2000 {
			tail = n
		}
	}
	send := func(l logbus.Line) bool {
		payload, err := json.Marshal(map[string]any{
			"seq":  l.Seq,
			"t":    l.Time.Format("15:04:05"),
			"text": l.Text,
		})
		if err != nil {
			return true
		}
		// The id lets EventSource send Last-Event-ID when it reconnects, so the
		// next connection replays only what the browser missed.
		if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", l.Seq, payload); err != nil {
			return false
		}
		return true
	}
	// No history unless asked for: the page is built with the tail it shows, and
	// replaying the buffer here would print every line twice. A reconnecting
	// client says which line it saw last and gets only the newer ones.
	history := s.bus.Tail(tail)
	if v := r.URL.Query().Get("since"); v != "" {
		if seq, err := strconv.ParseUint(v, 10, 64); err == nil {
			history = s.bus.Since(seq)
		}
	}
	if id := strings.TrimSpace(r.Header.Get("Last-Event-ID")); id != "" {
		if seq, err := strconv.ParseUint(id, 10, 64); err == nil {
			history = s.bus.Since(seq)
		}
	}
	for _, l := range history {
		if !send(l) {
			return
		}
	}
	flusher.Flush()

	ch, cancel := s.bus.Subscribe()
	defer cancel()

	keep := time.NewTicker(20 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case l, ok := <-ch:
			if !ok {
				return
			}
			if !send(l) {
				return
			}
			flusher.Flush()
		case <-keep.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/icons/"), ".svg")
	data := assets.SVG(name)
	if data == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(data)
}

// ---------------------------------------------------------------- forms

// handleSaveConnection writes one connection of the selected account. The
// account comes from the hidden field every connection form carries, so editing
// an account never touches the connections of another one.
func (s *Server) handleSaveConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/connections", "フォームを読み取れませんでした", true)
		return
	}
	m, err := guacxml.Load(s.cfg.UserMappingPath())
	if err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	user, accErr := resolveAccount(m, r.FormValue("account"))
	if accErr != nil {
		redirect(w, r, "/connections", accErr.Error(), true)
		return
	}

	idx := -1
	if v := r.FormValue("index"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			idx = n
		}
	}
	var previous *guacxml.Connection
	if idx >= 0 && idx < len(user.Connections) {
		prev := user.Connections[idx]
		previous = &prev
	}

	protocol := strings.ToLower(strings.TrimSpace(r.FormValue("protocol")))
	if protocol == "" {
		protocol = "rdp"
	}
	conn := guacxml.Connection{Name: r.FormValue("name"), Protocol: protocol}

	// Only parameters that belong to the selected protocol are accepted from
	// the per-field inputs; a hidden fieldset of another protocol is ignored.
	known := map[string]bool{}
	for _, f := range guacxml.Fields(protocol) {
		known[f.Name] = true
	}
	for key, values := range r.PostForm {
		if !strings.HasPrefix(key, "param.") {
			continue
		}
		name := strings.TrimSpace(strings.TrimPrefix(key, "param."))
		if !known[name] || len(values) == 0 {
			continue
		}
		value := strings.TrimSpace(values[0])
		if value == "" {
			conn.Delete(name)
			continue
		}
		conn.Set(name, value)
	}

	// Custom or extension specific parameters, one per line (key=value or
	// key: value). They are stored verbatim so nothing is ever dropped.
	for _, line := range strings.Split(r.FormValue("extra"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, found := strings.Cut(line, "=")
		if !found {
			k, v, found = strings.Cut(line, ":")
		}
		if !found {
			continue
		}
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		conn.Set(k, strings.TrimSpace(v))
	}

	// An empty password field keeps the stored password on an edit.
	if conn.Get("password") == "" && previous != nil && strings.EqualFold(previous.Protocol, protocol) {
		if old := previous.Get("password"); old != "" {
			conn.Set("password", old)
		}
	}
	conn.Sanitise()
	// guacd runs inside the QEMU appliance: 127.0.0.1 there is the appliance
	// itself, not this PC. Point such a connection at the host alias so the
	// connection the user just typed actually works.
	rewroteHost := false
	if s.cfg.VM.Enabled {
		rewroteHost = conn.RewriteLoopbackHost()
	}
	if err := conn.Validate(); err != nil {
		redirectAccount(w, r, "/connections", user.Username, err.Error(), true)
		return
	}
	if user.ConnectionNameTaken(conn.Name, idx) {
		redirectAccount(w, r, "/connections", user.Username,
			fmt.Sprintf("接続名 %q はこのアカウントで既に使われています", conn.Name), true)
		return
	}

	if idx >= 0 && idx < len(user.Connections) {
		user.Connections[idx] = conn
	} else {
		user.Connections = append(user.Connections, conn)
	}
	if err := m.Save(s.cfg.UserMappingPath()); err != nil {
		redirectAccount(w, r, "/connections", user.Username, err.Error(), true)
		return
	}
	s.bus.Addf("[guacwin] 接続 %q を保存しました (アカウント %q / 再読み込みで反映されます)", conn.Name, user.Username)
	notice := "接続を保存しました"
	if rewroteHost {
		notice = "接続を保存しました。接続先 127.0.0.1 は、guacd から見たこの PC の " + guacxml.GuestHostAlias + " に変換しました"
		s.bus.Addf("[guacwin] 接続先 127.0.0.1 を %s に変換しました (guacd は QEMU 内で動作するため)", guacxml.GuestHostAlias)
	}
	redirectAccount(w, r, "/connections", user.Username, notice, false)
}

// handleSaveProperties writes guacamole.properties while keeping comments and
// properties the console does not know about.
func (s *Server) handleSaveProperties(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/properties", "フォームを読み取れませんでした", true)
		return
	}
	props, err := guacxml.LoadProperties(s.cfg.PropertiesPath())
	if err != nil {
		redirect(w, r, "/properties", err.Error(), true)
		return
	}
	previousSessionTimeout := strings.TrimSpace(props.Value("api-session-timeout"))
	for _, p := range guacxml.PropertiesCatalog() {
		value := strings.TrimSpace(r.FormValue("prop." + p.Name))
		if p.Type == "checkbox" {
			if r.FormValue("prop."+p.Name) != "" {
				value = "true"
			} else {
				value = ""
			}
		}
		if p.Type == "number" && value != "" {
			n, convErr := strconv.Atoi(value)
			if convErr != nil || n < 0 {
				redirect(w, r, "/properties", p.Label+" は 0 以上の整数で入力してください", true)
				return
			}
			if p.Name == "guacd-port" && (n < 1 || n > 65535) {
				redirect(w, r, "/properties", "guacd のポートは 1〜65535 で入力してください", true)
				return
			}
		}
		if p.Name == "api-session-timeout" && value != previousSessionTimeout {
			// The generic properties page changed the standard session
			// timeout. Keep the rules file (the source of truth for the
			// per-user rules and for the value written back to this property)
			// in step with it.
			if n, convErr := strconv.Atoi(value); convErr == nil && n >= 1 {
				if store, storeErr := s.cfg.SessionStore(); storeErr == nil {
					store.Standard = session.Rule{Mode: session.ModeMinutes, Minutes: n}
					if saveErr := s.cfg.SaveSessionStore(store); saveErr != nil {
						s.bus.Addf("[guacwin] 警告: セッション期限の設定を更新できません: %v", saveErr)
					}
				}
			}
		}
		props.Set(p.Name, value)
	}
	for _, line := range strings.Split(r.FormValue("extra"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, found := strings.Cut(line, ":")
		if !found {
			k, v, found = strings.Cut(line, "=")
		}
		if !found {
			redirect(w, r, "/properties", "その他のプロパティは「名前: 値」の形式で入力してください: "+line, true)
			return
		}
		props.Set(strings.TrimSpace(k), strings.TrimSpace(v))
	}
	// Validate the resulting port before touching either file, so a conflict
	// never leaves guacamole.properties and guacwin.json out of step.
	proposed := *s.cfg
	if v := strings.TrimSpace(props.Value("guacd-port")); v != "" {
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 1 || n > 65535 {
			redirect(w, r, "/properties", "guacd のポートは 1〜65535 で入力してください", true)
			return
		}
		proposed.VM.GuacdPort = n
	}
	if err := proposed.Validate(); err != nil {
		redirect(w, r, "/properties", err.Error(), true)
		return
	}
	if err := props.Save(); err != nil {
		redirect(w, r, "/properties", err.Error(), true)
		return
	}
	s.cfg.VM.GuacdPort = proposed.VM.GuacdPort
	if err := s.cfg.Save(); err != nil {
		redirect(w, r, "/properties", err.Error(), true)
		return
	}
	s.bus.Addf("[guacwin] guacamole.properties を保存しました (反映には再起動が必要です)")
	redirect(w, r, "/properties", "Guacamole の設定を保存しました。反映するには再起動してください", false)
}

// handleUserMappingXML serves and replaces the raw user-mapping.xml used by the
// Monaco editor.
func (s *Server) handleUserMappingXML(w http.ResponseWriter, r *http.Request) {
	path := s.cfg.UserMappingPath()
	switch r.Method {
	case http.MethodGet:
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			m := guacxml.Default()
			body, marshalErr := xml.MarshalIndent(m, "", "  ")
			if marshalErr != nil {
				writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": marshalErr.Error()})
				return
			}
			data = append([]byte(xml.Header), body...)
		} else if err != nil {
			writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "path": path, "xml": string(data)})
	case http.MethodPost:
		if !s.checkToken(r) {
			writeJSONStatus(w, http.StatusForbidden, map[string]any{"ok": false, "error": "invalid token"})
			return
		}
		var req struct {
			XML string `json:"xml"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
			writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "リクエストを読み取れませんでした"})
			return
		}
		text := strings.TrimSpace(req.XML)
		if text == "" {
			writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "XML が空です"})
			return
		}
		var doc guacxml.Mapping
		if err := xml.Unmarshal([]byte(text), &doc); err != nil {
			writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "XML が正しくありません: " + err.Error()})
			return
		}
		if len(doc.Users) == 0 {
			writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "authorize 要素が 1 つもありません。保存するとログインできなくなります"})
			return
		}
		for i := range doc.Users {
			if strings.TrimSpace(doc.Users[i].Username) == "" {
				writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "error": fmt.Sprintf("%d 番目の authorize に username がありません", i+1)})
				return
			}
		}
		seenNames := map[string]int{}
		for i := range doc.Users {
			key := strings.ToLower(strings.TrimSpace(doc.Users[i].Username))
			if prev, dup := seenNames[key]; dup {
				writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false,
					"error": fmt.Sprintf("ユーザー名 %q が %d 番目と %d 番目で重複しています", doc.Users[i].Username, prev, i+1)})
				return
			}
			seenNames[key] = i + 1
		}
		// Keep a copy of the previous file rather than replacing it blindly.
		if old, err := os.ReadFile(path); err == nil && len(old) > 0 {
			if err := os.WriteFile(path+".bak", old, 0o600); err != nil {
				writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "バックアップを作成できません: " + err.Error()})
				return
			}
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(text+"\n"), 0o600); err != nil {
			writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := os.Rename(tmp, path); err != nil {
			writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.bus.Addf("[guacwin] user-mapping.xml を XML エディタから保存しました (以前の内容は .bak に残しています)")
		warning := ""
		if m, loadErr := guacxml.Load(path); loadErr == nil {
			if issues := m.NameIssues(); len(issues) > 0 {
				names := make([]string, 0, len(issues))
				for _, issue := range issues {
					names = append(names, issue.Name)
				}
				warning = fmt.Sprintf("%d 件の接続名に半角英数字以外の文字があります (%s)。「接続」画面で修正してください。このままだと Guacamole のログイン後に画面が止まります",
					len(issues), strings.Join(names, ", "))
			}
		}
		writeJSON(w, map[string]any{"ok": true, "path": path, "warning": warning})
	default:
		http.Error(w, "GET or POST only", http.StatusMethodNotAllowed)
	}
}

// handleFixLoopbackConnections rewrites every connection that still names the
// host's loopback address, so existing entries work with the appliance.
func (s *Server) handleFixLoopbackConnections(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !s.cfg.VM.Enabled {
		redirect(w, r, "/connections", "guacd アプライアンスが無効のため変換は不要です", true)
		return
	}
	m, err := guacxml.Load(s.cfg.UserMappingPath())
	if err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	changed := m.RewriteLoopbackHosts()
	if len(changed) == 0 {
		redirect(w, r, "/connections", "変換する接続はありません", false)
		return
	}
	if err := m.Save(s.cfg.UserMappingPath()); err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	for _, name := range changed {
		s.bus.Addf("[guacwin] 接続先を %s に変換しました: %s", guacxml.GuestHostAlias, name)
	}
	redirect(w, r, "/connections", fmt.Sprintf("%d 件の接続先を %s に変換しました。Guacamole を再読み込みすると反映されます", len(changed), guacxml.GuestHostAlias), false)
}

func (s *Server) handleDeleteConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/connections", "フォームを読み取れませんでした", true)
		return
	}
	m, err := guacxml.Load(s.cfg.UserMappingPath())
	if err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	user, accErr := resolveAccount(m, r.FormValue("account"))
	if accErr != nil {
		redirect(w, r, "/connections", accErr.Error(), true)
		return
	}
	idx, err := strconv.Atoi(r.FormValue("index"))
	if err != nil || idx < 0 || idx >= len(user.Connections) {
		redirect(w, r, "/connections", "削除する接続が見つかりません", true)
		return
	}
	name := user.Connections[idx].Name
	user.Connections = append(user.Connections[:idx], user.Connections[idx+1:]...)
	if err := m.Save(s.cfg.UserMappingPath()); err != nil {
		redirectAccount(w, r, "/connections", user.Username, err.Error(), true)
		return
	}
	s.bus.Addf("[guacwin] 接続 %q を削除しました (アカウント %q)", name, user.Username)
	redirectAccount(w, r, "/connections", user.Username, "接続を削除しました", false)
}

// handleCheckConnection answers "why does this connection not open" from the
// management console, without a browser session and without a password.
//
// A VNC server names the authentication types it accepts in the first exchange
// of the protocol, before any password is sent, so the page can say whether
// Guacamole can speak one of them. That is the difference between "VNC does not
// connect" and "this server only offers RealVNC's RSA-AES, switch it to a VNC
// password" - the first sentence left people guessing, the second tells them
// what to change.
func (s *Server) handleCheckConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/connections", "フォームを読み取れませんでした", true)
		return
	}
	m, err := guacxml.Load(s.cfg.UserMappingPath())
	if err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	user, accErr := resolveAccount(m, r.FormValue("account"))
	if accErr != nil {
		redirect(w, r, "/connections", accErr.Error(), true)
		return
	}
	idx, err := strconv.Atoi(r.FormValue("index"))
	if err != nil || idx < 0 || idx >= len(user.Connections) {
		redirect(w, r, "/connections", "確認する接続が見つかりません", true)
		return
	}
	c := user.Connections[idx]
	host := c.Get("hostname")
	portText := c.Get("port")
	if portText == "" {
		portText = guacxml.DefaultPort(c.Protocol)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || host == "" {
		redirectAccount(w, r, "/connections", user.Username,
			fmt.Sprintf("接続 %q のホスト名またはポートが正しくありません", c.Name), true)
		return
	}

	timeout := netcheck.DefaultTimeout
	// 10.0.2.2 is QEMU's name for the Windows host. The management console runs
	// on that host, so a connection aimed at this PC is checked at 127.0.0.1;
	// probing 10.0.2.2 from Windows would look at an address that only exists
	// inside the appliance and report a working connection as unreachable.
	probeHost, probeNote := host, ""
	if host == "10.0.2.2" {
		probeHost = "127.0.0.1"
		probeNote = " (10.0.2.2 = この PC として 127.0.0.1 を確認)"
	}
	var rep netcheck.Report
	if c.Protocol == "vnc" {
		rep = netcheck.VNC(probeHost, port, timeout)
	} else {
		rep = netcheck.TCP(probeHost, port, timeout)
	}
	msg := fmt.Sprintf("%s (%s:%d)%s: %s", c.Name, host, port, probeNote, rep.Verdict)
	if rep.Detail != "" && !strings.Contains(msg, rep.Detail) {
		msg += " " + rep.Detail
	}
	s.bus.Addf("[guacwin] 接続診断 %q (%s:%d): %s", c.Name, host, port, rep.Verdict)
	redirectAccount(w, r, "/connections", user.Username, msg, !rep.OK)
}

// handleRenameConnection changes only the name of one connection. It is used by
// the warning card that lists names the Guacamole client cannot encode, so a
// rename never rewrites parameters the user did not touch.
func (s *Server) handleRenameConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/connections", "フォームを読み取れませんでした", true)
		return
	}
	m, err := guacxml.Load(s.cfg.UserMappingPath())
	if err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	account := strings.TrimSpace(r.FormValue("account"))
	user, accErr := resolveAccount(m, account)
	if accErr != nil {
		redirect(w, r, "/connections", accErr.Error(), true)
		return
	}
	idx, err := strconv.Atoi(r.FormValue("index"))
	if err != nil {
		redirectAccount(w, r, "/connections", user.Username, "接続名を変更する接続が見つかりません", true)
		return
	}
	old := ""
	if c := user.Connection(idx); c != nil {
		old = c.Name
	}
	if err := user.RenameConnection(idx, r.FormValue("name")); err != nil {
		redirectAccount(w, r, "/connections", user.Username, err.Error(), true)
		return
	}
	if err := m.Save(s.cfg.UserMappingPath()); err != nil {
		redirectAccount(w, r, "/connections", user.Username, err.Error(), true)
		return
	}
	s.bus.Addf("[guacwin] 接続名 %q を %q に変更しました (アカウント %q)", old, user.Connections[idx].Name, user.Username)
	redirectAccount(w, r, "/connections", user.Username, "接続名を変更しました", false)
}

// handleSaveAccount updates the username, password or password encoding of the
// selected account. An empty password keeps the stored one, because the console
// cannot show it again.
func (s *Server) handleSaveAccount(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/connections", "フォームを読み取れませんでした", true)
		return
	}
	m, err := guacxml.Load(s.cfg.UserMappingPath())
	if err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	account := strings.TrimSpace(r.FormValue("account"))
	user, accErr := resolveAccount(m, account)
	if accErr != nil {
		redirect(w, r, "/connections", accErr.Error(), true)
		return
	}
	oldName := user.Username
	rule, ruleErr := parseSessionRule(r)
	if ruleErr != nil {
		redirectAccount(w, r, "/connections", user.Username, ruleErr.Error(), true)
		return
	}
	if err := m.RenameUser(user, r.FormValue("username")); err != nil {
		redirectAccount(w, r, "/connections", user.Username, err.Error(), true)
		return
	}
	pw := r.FormValue("password")
	encoding := strings.ToLower(strings.TrimSpace(r.FormValue("encoding")))
	if encoding == "" {
		encoding = "plain"
	}
	if pw != "" {
		if len([]rune(pw)) < 8 {
			redirectAccount(w, r, "/connections", user.Username, "パスワードは 8 文字以上にしてください", true)
			return
		}
		user.SetPassword(pw, encoding)
	} else if encoding != strings.ToLower(user.Encoding) {
		// The password field is empty but the storage format changed. A plain
		// password can be hashed without asking for it again; a hash cannot be
		// turned back into plaintext.
		switch {
		case encoding == "sha256":
			user.SetPassword(user.Password, "sha256")
		case strings.EqualFold(user.Encoding, "sha256"):
			redirectAccount(w, r, "/connections", user.Username,
				"SHA-256 から平文には戻せません。新しいパスワードを入力してください", true)
			return
		default:
			user.Encoding = "plain"
		}
	}
	if err := m.Save(s.cfg.UserMappingPath()); err != nil {
		redirectAccount(w, r, "/connections", user.Username, err.Error(), true)
		return
	}
	if err := s.saveAccountSessionRule(oldName, user.Username, rule); err != nil {
		redirectAccount(w, r, "/connections", user.Username, err.Error(), true)
		return
	}
	s.bus.Addf("[guacwin] アカウント %q のログイン情報を保存しました", user.Username)
	redirectAccount(w, r, "/connections", user.Username, "ログイン情報を保存しました", false)
}

// saveAccountSessionRule stores the session rule of one account, moving it when
// the account was renamed.
func (s *Server) saveAccountSessionRule(oldName, newName string, rule session.Rule) error {
	store, err := s.cfg.SessionStore()
	if err != nil {
		s.bus.Addf("[guacwin] 警告: セッション期限の設定を読み取れません: %v", err)
	}
	if oldName != "" && !strings.EqualFold(oldName, newName) {
		store.DeleteUser(oldName)
	}
	store.SetUser(newName, rule)
	if err := s.cfg.SaveSessionStore(store); err != nil {
		return fmt.Errorf("セッション期限を保存できません: %v", err)
	}
	if rule.Mode != session.ModeStandard {
		s.bus.Addf("[guacwin] アカウント %q のセッション期限: %s (反映には再起動が必要です)", newName, rule.Label(store.StandardMinutes()))
	}
	return nil
}

// handleAddAccount appends a new <authorize> block with no connections.
func (s *Server) handleAddAccount(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/connections", "フォームを読み取れませんでした", true)
		return
	}
	m, err := guacxml.Load(s.cfg.UserMappingPath())
	if err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	pw := r.FormValue("password")
	if len([]rune(pw)) < 8 {
		redirect(w, r, "/connections", "パスワードは 8 文字以上にしてください", true)
		return
	}
	user, err := m.AddUser(r.FormValue("username"), pw, r.FormValue("encoding"))
	if err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	if err := m.Save(s.cfg.UserMappingPath()); err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	s.bus.Addf("[guacwin] アカウント %q を追加しました", user.Username)
	redirectAccount(w, r, "/connections", user.Username, "アカウントを追加しました。このアカウントの接続を追加できます", false)
}

// handleDeleteAccount removes one account, never the last one.
func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/connections", "フォームを読み取れませんでした", true)
		return
	}
	m, err := guacxml.Load(s.cfg.UserMappingPath())
	if err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	account := strings.TrimSpace(r.FormValue("account"))
	if err := m.DeleteUser(account); err != nil {
		redirectAccount(w, r, "/connections", account, err.Error(), true)
		return
	}
	if err := m.Save(s.cfg.UserMappingPath()); err != nil {
		redirect(w, r, "/connections", err.Error(), true)
		return
	}
	if store, serr := s.cfg.SessionStore(); serr == nil {
		store.DeleteUser(account)
		if err := s.cfg.SaveSessionStore(store); err != nil {
			s.bus.Addf("[guacwin] 警告: セッション期限の設定を更新できません: %v", err)
		}
	}
	s.bus.Addf("[guacwin] アカウント %q を削除しました", account)
	redirect(w, r, "/connections", "アカウントを削除しました", false)
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/settings", "フォームを読み取れませんでした", true)
		return
	}
	c := *s.cfg // copy so a validation error leaves the live config untouched
	prevAutoMode, prevAutoDelay := s.cfg.AutoStartMode, s.cfg.AutoStartDelaySeconds
	prevBindMode := s.cfg.ConsoleBindModeValue()
	prevNetwork := s.cfg.NetworkModeValue()
	atoi := func(key string, dst *int) {
		if v := strings.TrimSpace(r.FormValue(key)); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				*dst = n
			}
		}
	}
	atoi("tomcatPort", &c.Tomcat.Port)
	atoi("shutdownPort", &c.Tomcat.ShutdownPort)
	atoi("guacdPort", &c.VM.GuacdPort)
	atoi("sshPort", &c.VM.SSHPort)
	atoi("controlPort", &c.VM.ControlPort)
	atoi("heapMB", &c.Tomcat.HeapMB)
	atoi("memoryMB", &c.VM.MemoryMB)
	atoi("cpus", &c.VM.CPUs)
	if v := r.FormValue("bindAddr"); v != "" {
		c.Tomcat.BindAddr = strings.TrimSpace(v)
	}
	// The console bind mode is chosen in the same form. An empty value (an
	// older page that only posts ports) keeps the saved mode.
	if v := strings.TrimSpace(r.FormValue("consoleBind")); v != "" {
		if err := c.SetConsoleBindMode(v); err != nil {
			redirect(w, r, "/settings", err.Error(), true)
			return
		}
	}
	if v := r.FormValue("accel"); v != "" {
		c.VM.Accel = v
	}
	// The network card mode and the single IP settings. The hidden formVersion
	// field says the page carried the whole form; a page that predates these
	// fields (or a script posting only ports) leaves the saved values alone.
	if r.FormValue("formVersion") != "" {
		if v := strings.TrimSpace(r.FormValue("networkMode")); v != "" {
			c.VM.NetworkMode = v
		}
		c.VM.TapAdapter = strings.TrimSpace(r.FormValue("tapAdapter"))
		c.VM.MacAddress = strings.TrimSpace(r.FormValue("macAddress"))
		if v := strings.TrimSpace(r.FormValue("ipMode")); v != "" {
			c.VM.IPMode = v
		}
		c.VM.IPAddress = strings.TrimSpace(r.FormValue("ipAddress"))
		c.VM.Gateway = strings.TrimSpace(r.FormValue("gateway"))
		c.VM.DNS = strings.TrimSpace(r.FormValue("dns"))
		if v := strings.TrimSpace(r.FormValue("netmask")); v != "" {
			c.VM.Netmask = v
			if n := config.PrefixFromNetmask(v); n > 0 {
				c.VM.PrefixLength = n
			} else {
				redirect(w, r, "/settings", "サブネットマスクは 255.255.255.0 の形式か、プレフィックス長 (24) で入力してください", true)
				return
			}
		} else if v := strings.TrimSpace(r.FormValue("prefixLength")); v != "" {
			c.VM.Netmask = ""
			if n, err := strconv.Atoi(v); err == nil {
				c.VM.PrefixLength = n
			}
		}
		// SSH: the password field is only overwritten when it is filled in, so
		// opening the settings page and saving does not wipe a saved password.
		if v := strings.TrimSpace(r.FormValue("sshPasswordMode")); v != "" {
			c.SSH.PasswordMode = v
		}
		if v := strings.TrimSpace(r.FormValue("sshPassword")); v != "" {
			c.SSH.FixedPassword = v
		}
		if r.FormValue("sshClearPassword") == "on" {
			c.SSH.FixedPassword = ""
		}
		c.SSH.Persist = r.FormValue("sshPersist") == "on"
		if v := strings.TrimSpace(r.FormValue("sshLifetime")); v != "" {
			switch v {
			case "indefinite":
				c.SSH.LifetimeMinutes = 0
			default:
				if n, err := strconv.Atoi(v); err == nil && n >= 0 {
					c.SSH.LifetimeMinutes = n
				}
			}
		}
	}
	if c.SSH.PasswordMode == config.SSHPasswordFixed && c.SSH.FixedPassword == "" && r.FormValue("sshClearPassword") != "on" {
		// Keep the saved password when the mode stays fixed and the field was
		// left empty; only a fresh installation can have none, and then the
		// validation below asks for one.
		c.SSH.FixedPassword = s.cfg.SSH.FixedPassword
	}
	if r.FormValue("sshClearPassword") == "on" && c.SSH.FixedPassword == "" {
		// Clearing the password without giving a new one: fall back to the
		// random mode instead of failing the whole save.
		c.SSH.PasswordMode = config.SSHPasswordRandom
	}
	// 自動起動: the select is always present in the settings form. An empty
	// value (an older client posting only ports) leaves the saved mode alone.
	autoMode := strings.TrimSpace(r.FormValue("autoStartMode"))
	autoDelay := c.AutoStartDelaySeconds
	if v := strings.TrimSpace(r.FormValue("autoStartDelaySeconds")); v != "" {
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 0 || n > 86400 {
			redirect(w, r, "/settings", "自動起動の遅延時間は 0〜86400 秒で入力してください", true)
			return
		}
		autoDelay = n
	}
	if autoMode != "" {
		switch autoMode {
		case config.AutoStartNone, config.AutoStartBeforeLogon, config.AutoStartBeforeLogonDelayed, config.AutoStartAfterLogon:
		default:
			redirect(w, r, "/settings", "自動起動の種類が不正です", true)
			return
		}
		c.AutoStartMode = autoMode
		c.AutoStartDelaySeconds = autoDelay
		c.AutoStart = autoMode != config.AutoStartNone
	}
	c.Guac.Port = c.Tomcat.Port
	c.VM.OfflineGuacd = r.FormValue("offlineGuacd") == "on"
	if err := c.Validate(); err != nil {
		redirect(w, r, "/settings", err.Error(), true)
		return
	}
	// Apply the validated copy back into the live configuration.
	*s.cfg = c
	if err := s.cfg.Save(); err != nil {
		redirect(w, r, "/settings", err.Error(), true)
		return
	}
	if props, err := guacxml.LoadProperties(s.cfg.PropertiesPath()); err == nil {
		if s.cfg.VM.Enabled {
			host, port := s.sup.GuacdHostPort()
			if changed, warning := tomcat.SyncGuacdEndpoint(s.cfg, host, port); warning != "" {
				s.bus.Addf("[guacwin] 警告: %s", warning)
			} else if changed {
				s.bus.Addf("[guacwin] guacamole.properties の guacd 接続先を %s:%d に更新しました", host, port)
			}
		} else {
			props.Set("guacd-port", strconv.Itoa(s.cfg.VM.GuacdPort))
			_ = props.Save()
		}
	}
	bindNote := ""
	bindChanged := s.cfg.ConsoleBindModeValue() != prevBindMode
	if bindChanged {
		bindNote = "管理コンソールの公開範囲を「" + config.ConsoleBindModeLabel(s.cfg.ConsoleBindModeValue()) + "」に変更しました。反映には再起動 (Windows サービス使用時はサービス再起動) が必要です。"
		s.bus.Addf("[guacwin] 管理コンソールの公開範囲を %s に変更しました (待ち受け %s / 反映には再起動が必要です)",
			s.cfg.ConsoleBindModeValue(), s.cfg.ConsoleListenAddress())
		if s.cfg.ConsoleBindModeValue() == config.ConsoleBindAll {
			s.bus.Addf("[guacwin] LAN の端末から使うには、Windows ファイアウォールで TCP %d を許可してください (管理者権限: guacwin firewall console-add)", s.cfg.ConsolePort)
		}
	} else {
		s.bus.Addf("[guacwin] 設定を保存しました (ポート変更は再起動後に反映されます)")
	}
	if s.cfg.NetworkModeValue() != prevNetwork {
		note := "guacd アプライアンスのネットワークを「" + s.cfg.NetworkSummary() + "」に変更しました。反映にはスタックの再起動が必要です。"
		bindNote += note
		s.bus.Addf("[guacwin] ネットワークモードを %s に変更しました (再起動で反映)", s.cfg.NetworkSummary())
	}
	// Re-register the OS side only when the choice actually changed. Saving an
	// unrelated setting must not stop the service and kill a running stack.
	// An empty saved mode means an upgraded configuration: compare against the
	// mode the service or startup entries currently imply.
	if prevAutoMode == "" {
		prevAutoMode = platform.DetectAutoStartMode(platform.InspectAutoStart())
	}
	autoChanged := autoMode != "" && (autoMode != prevAutoMode ||
		(autoMode == config.AutoStartAfterLogon && autoDelay != prevAutoDelay))
	if autoChanged {
		exe, exeErr := autoStartExecutable()
		if exeErr != nil {
			exe = ""
		}
		applyErr := s.applyAutoStartMode(autoMode, autoDelay, exe)
		if applyErr != nil {
			s.bus.Addf("[guacwin] 自動起動を OS に反映できませんでした: %v", applyErr)
			switch {
			case errors.Is(applyErr, platform.ErrServicesUnsupported):
				redirect(w, r, "/settings", "設定を保存しました (この環境では Windows の自動起動は変更しません)。"+bindNote, false)
			case errors.Is(applyErr, platform.ErrUACCancelled):
				redirect(w, r, "/settings", "設定は保存しましたが、UAC がキャンセルされたため自動起動は OS に反映していません。下の「管理者権限で適用」で再試行できます。"+bindNote, true)
			default:
				redirect(w, r, "/settings", "設定は保存しましたが、自動起動を OS に反映できませんでした: "+applyErr.Error()+"。下の「管理者権限で適用」で再試行できます。"+bindNote, true)
			}
			return
		}
		s.bus.Addf("[guacwin] 自動起動の設定を OS に反映しました")
		saved := "設定を保存し、自動起動を OS に反映しました (" + autoStartModeName(autoMode) + ")。ポートを変更した場合は再起動してください"
		if bindNote != "" {
			saved = "設定を保存し、自動起動を OS に反映しました (" + autoStartModeName(autoMode) + ")。" + bindNote
		}
		redirect(w, r, "/settings", saved, false)
		return
	}
	if bindNote != "" {
		redirect(w, r, "/settings", "設定を保存しました。"+bindNote, false)
		return
	}
	redirect(w, r, "/settings", "設定を保存しました。ポートを変更した場合は再起動してください", false)
}

// handleApplyAutoStart applies the saved autostart mode again. It is the target
// of the "管理者権限で適用" button, which the settings page shows while Windows
// does not have the saved mode - most often because the UAC prompt was dismissed
// or the console was started without the rights a service needs.
func (s *Server) handleApplyAutoStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/settings", "フォームを読み取れませんでした", true)
		return
	}
	mode := strings.TrimSpace(r.FormValue("mode"))
	if mode == "" {
		mode = s.cfg.AutoStartMode
	}
	if mode == "" {
		mode = platform.DetectAutoStartMode(platform.InspectAutoStart())
	}
	delay := s.cfg.AutoStartDelaySeconds
	if v := strings.TrimSpace(r.FormValue("delay")); v != "" {
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 0 || n > 86400 {
			redirect(w, r, "/settings", "自動起動の遅延時間は 0〜86400 秒で入力してください", true)
			return
		}
		delay = n
	}
	switch mode {
	case config.AutoStartNone, config.AutoStartBeforeLogon, config.AutoStartBeforeLogonDelayed, config.AutoStartAfterLogon:
	default:
		redirect(w, r, "/settings", "自動起動の種類が不正です", true)
		return
	}
	// The button may carry a mode that differs from the last save (an older
	// tab). Keep guacwin.json in step with what is actually applied.
	if mode != s.cfg.AutoStartMode || delay != s.cfg.AutoStartDelaySeconds {
		s.cfg.AutoStartMode = mode
		s.cfg.AutoStartDelaySeconds = delay
		s.cfg.AutoStart = mode != config.AutoStartNone
		if err := s.cfg.Validate(); err != nil {
			redirect(w, r, "/settings", err.Error(), true)
			return
		}
		if err := s.cfg.Save(); err != nil {
			redirect(w, r, "/settings", err.Error(), true)
			return
		}
	}
	exe, exeErr := autoStartExecutable()
	if exeErr != nil {
		redirect(w, r, "/settings", "実行ファイルの場所を取得できません: "+exeErr.Error(), true)
		return
	}
	if err := s.applyAutoStartMode(mode, delay, exe); err != nil {
		s.bus.Addf("[guacwin] 自動起動を OS に反映できませんでした: %v", err)
		switch {
		case errors.Is(err, platform.ErrServicesUnsupported):
			redirect(w, r, "/settings", "この環境では Windows の自動起動は変更できません (Windows でのみ対応しています)", false)
		case errors.Is(err, platform.ErrUACCancelled):
			redirect(w, r, "/settings", "UAC がキャンセルされました。自動起動は OS に反映していません。もう一度「管理者権限で適用」を押してください", true)
		default:
			redirect(w, r, "/settings", "自動起動を OS に反映できませんでした: "+err.Error(), true)
		}
		return
	}
	s.bus.Addf("[guacwin] 自動起動を OS に反映しました (%s)", autoStartModeName(mode))
	redirect(w, r, "/settings", "自動起動を OS に反映しました ("+autoStartModeName(mode)+")", false)
}

// standardRuleLabel renders the standard rule for the pages.
func standardRuleLabel(store *session.Store) string {
	if store == nil {
		return "60 分"
	}
	if store.StandardMinutes() == 0 {
		return "無期限"
	}
	return fmt.Sprintf("%d 分", store.StandardMinutes())
}

// parseSessionRule reads the account form's session fields.
func parseSessionRule(r *http.Request) (session.Rule, error) {
	mode := strings.TrimSpace(r.FormValue("sessionTimeout"))
	switch mode {
	case session.ModeUnlimited:
		return session.Rule{Mode: session.ModeUnlimited}, nil
	case session.ModeMinutes:
		minutes, err := strconv.Atoi(strings.TrimSpace(r.FormValue("sessionMinutes")))
		if err != nil || minutes < 1 {
			return session.Standard, errors.New("セッション期限の分数は 1 以上で入力してください")
		}
		if minutes > session.MaxMinutes {
			return session.Standard, fmt.Errorf("セッション期限は %d 分以下にしてください", session.MaxMinutes)
		}
		return session.Rule{Mode: session.ModeMinutes, Minutes: minutes}, nil
	default:
		return session.Standard, nil
	}
}

// handleSaveSession stores the standard login session timeout.
func (s *Server) handleSaveSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.checkToken(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "/settings", "フォームを読み取れませんでした", true)
		return
	}
	store, err := s.cfg.SessionStore()
	if err != nil {
		s.bus.Addf("[guacwin] 警告: セッション期限の設定を読み直します: %v", err)
	}
	var standard session.Rule
	if r.FormValue("standardUnlimited") != "" {
		standard = session.Rule{Mode: session.ModeUnlimited}
	} else {
		minutes, convErr := strconv.Atoi(strings.TrimSpace(r.FormValue("standardMinutes")))
		if convErr != nil || minutes < 1 || minutes > session.MaxMinutes {
			redirect(w, r, "/settings", fmt.Sprintf("標準のセッション期限は 1〜%d 分で入力してください", session.MaxMinutes), true)
			return
		}
		standard = session.Rule{Mode: session.ModeMinutes, Minutes: minutes}
	}
	store.Standard = standard
	if err := s.cfg.SaveSessionStore(store); err != nil {
		redirect(w, r, "/settings", err.Error(), true)
		return
	}
	s.bus.Addf("[guacwin] ログインセッションの標準期限を %s に変更しました", standardRuleLabel(store))
	notice := "ログインセッションの標準期限を保存しました。反映にはスタックの再起動が必要です"
	if store.RequiresGateway() {
		notice += " (個別設定があるため、次回起動時にセッションゲートウェイも有効になります)"
	}
	redirect(w, r, "/settings", notice, false)
}

// ---------------------------------------------------------------- helpers

// checkToken validates the per-run CSRF token from the header or the form.
func (s *Server) checkToken(r *http.Request) bool {
	got := r.Header.Get("X-GuacWin-Token")
	if got == "" {
		got = r.FormValue("token")
	}
	if len(got) != len(s.token) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

func flash(r *http.Request, problem string) (notice, issue string) {
	q := r.URL.Query()
	issue = q.Get("problem")
	if issue == "" {
		// Keep a problem found while loading the page (broken user-mapping.xml,
		// unknown account) instead of silently dropping it.
		issue = problem
	}
	return q.Get("notice"), issue
}

// redirectAccount returns to /connections with the account selection intact, so
// saving a connection of the second account does not jump back to the first.
func redirectAccount(w http.ResponseWriter, r *http.Request, path, account, message string, isError bool) {
	key := "notice"
	if isError {
		key = "problem"
	}
	q := make([]string, 0, 3)
	if account != "" {
		q = append(q, "account="+urlEncode(account))
	}
	q = append(q, key+"="+urlEncode(message))
	http.Redirect(w, r, path+"?"+strings.Join(q, "&"), http.StatusSeeOther)
}

func redirect(w http.ResponseWriter, r *http.Request, path, message string, isError bool) {
	key := "notice"
	if isError {
		key = "problem"
	}
	http.Redirect(w, r, path+"?"+key+"="+urlEncode(message), http.StatusSeeOther)
}

// resolveAccount returns the account named in a form. An empty name means the
// first account (older forms and URLs without ?account= keep working); a name
// that no longer exists is an error instead of silently editing another account.
func resolveAccount(m *guacxml.Mapping, name string) (*guacxml.User, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return m.PrimaryUser(), nil
	}
	if u := m.User(name); u != nil {
		return u, nil
	}
	return nil, fmt.Errorf("アカウント %q が見つかりません。画面を再読み込みしてください", name)
}

func urlEncode(s string) string {
	var b strings.Builder
	for _, r := range []byte(s) {
		c := rune(r)
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~':
			b.WriteByte(r)
		default:
			fmt.Fprintf(&b, "%%%02X", r)
		}
	}
	return b.String()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func stateLabel(s supervisor.State) string {
	switch s {
	case supervisor.Running:
		return "稼働中"
	case supervisor.Starting:
		return "起動中"
	case supervisor.Restarting:
		return "再起動中"
	case supervisor.Stopping:
		return "停止中"
	case supervisor.Failed:
		return "エラー"
	default:
		return "停止"
	}
}

func stateClass(s supervisor.State) string {
	switch s {
	case supervisor.Running:
		return "ok"
	case supervisor.Starting, supervisor.Restarting, supervisor.Stopping:
		return "busy"
	case supervisor.Failed:
		return "bad"
	default:
		return "idle"
	}
}
