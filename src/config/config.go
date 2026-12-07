// Package config loads, defaults and persists the GuacWin settings file.
//
// A GuacWin installation is either "installed" (ProgramData\GuacWin) or
// "portable" (everything below the folder that holds GuacWin.exe). The settings
// file records paths relative to that root so a portable folder can be moved or
// copied to a USB stick without editing anything.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Default TCP ports. They stay away from the ports developers usually occupy on
// the host (8080, 8005, 4822, 18080) and from the Windows ephemeral range
// (49152-65535), while keeping every listener on loopback.
const (
	DefaultConsolePort  = 38180
	DefaultGuacPort     = 38080
	DefaultShutdownPort = 38005
	DefaultGuacdPort    = 34822

	// DefaultSSHPort is the loopback host port forwarded to the guest's SSH
	// server (22) while the temporary debug SSH is switched on. Nothing listens
	// on 22 in the guest unless the management console turns dropbear on.
	DefaultSSHPort = 34823
	// DefaultControlPort is the loopback host port of the appliance control
	// channel (a QEMU serial chardev). GuacWin uses it to ask the guest for its
	// network state, to test a connection target and to switch the temporary
	// SSH on and off, which works even when the guest network is broken.
	DefaultControlPort = 34824

	// GuacdGuestPort is the port guacd listens on inside the Alpine appliance.
	// QEMU forwards the host's DefaultGuacdPort to this guest port, so the host
	// and guest numbers are intentionally different.
	GuacdGuestPort = 4822
	// SSHGuestPort is where dropbear listens inside the appliance.
	SSHGuestPort = 22
)

// AutoStart modes chosen in the settings page.
//
//	AutoStartNone               nothing starts the stack automatically
//	AutoStartBeforeLogon        Windows service, start=auto
//	AutoStartBeforeLogonDelayed Windows service, start=delayed-auto
//	AutoStartAfterLogon         per-user startup shortcut with a delay
const (
	AutoStartNone               = "none"
	AutoStartBeforeLogon        = "before_logon"
	AutoStartBeforeLogonDelayed = "before_logon_delayed"
	AutoStartAfterLogon         = "after_logon"
)

// Console bind modes decide where the management console listens and which
// requests it accepts. They are offered in the settings page and by the
// installers, and stored as ConsoleBindMode in guacwin.json.
//
//	ConsoleBindLoopback     127.0.0.1 only. Proxy headers are refused, so only a
//	                        browser on this computer can use the console.
//	ConsoleBindLoopbackProxy 127.0.0.1 plus a reverse proxy on the same host
//	                        (Nginx, Caddy, IIS, Cloudflare Tunnel, Tailscale
//	                        Serve, ...). X-Forwarded-* / Forwarded are trusted
//	                        for the Origin check because the direct peer is
//	                        loopback; the socket itself is never exposed.
//	ConsoleBindAll          0.0.0.0. Any interface, for example
//	                        http://192.168.1.10:38180/ from the LAN.
const (
	ConsoleBindLoopback      = "loopback"
	ConsoleBindLoopbackProxy = "loopback_proxy"
	ConsoleBindAll           = "all"
)

// ConsoleBindModeLabel is the short Japanese name of a bind mode.
func ConsoleBindModeLabel(mode string) string {
	switch mode {
	case ConsoleBindLoopbackProxy:
		return "127.0.0.1 (内部でのプロキシ許可)"
	case ConsoleBindAll:
		return "0.0.0.0 (全インターフェース)"
	default:
		return "127.0.0.1 (ローカルのみ)"
	}
}

// ConsoleBindModes lists the modes in the order the pages show them.
func ConsoleBindModes() []string {
	return []string{ConsoleBindLoopback, ConsoleBindLoopbackProxy, ConsoleBindAll}
}

// deriveConsoleBindMode turns the stored pair into one of the three modes.
// Older guacwin.json files only carry consoleAddr; a missing mode is read from
// it so an upgrade keeps the previous reach.
func deriveConsoleBindMode(mode, addr string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ConsoleBindLoopback:
		return ConsoleBindLoopback
	case ConsoleBindLoopbackProxy:
		return ConsoleBindLoopbackProxy
	case ConsoleBindAll:
		return ConsoleBindAll
	}
	switch strings.ToLower(strings.TrimSpace(addr)) {
	case "", "127.0.0.1", "localhost", "::1", "[::1]":
		return ConsoleBindLoopback
	}
	return ConsoleBindAll
}

// consoleAddrForBindMode keeps the legacy consoleAddr field in step with the
// mode, so a build that only knows consoleAddr behaves the same way.
func consoleAddrForBindMode(mode string) string {
	if mode == ConsoleBindAll {
		return "0.0.0.0"
	}
	return "127.0.0.1"
}

// VMConfig describes the portable QEMU appliance that runs guacd.
type VMConfig struct {
	// Enabled turns the appliance on. When false GuacWin expects an already
	// reachable guacd (for example one running on another machine).
	Enabled bool `json:"enabled"`
	// QemuExe is qemu-system-x86_64.exe. Relative paths are resolved against
	// the GuacWin root so the runtime can be moved together with the app.
	QemuExe string `json:"qemuExe"`
	// KernelPath and InitrdPath are the Alpine boot files used by the appliance.
	KernelPath string `json:"kernelPath"`
	InitrdPath string `json:"initrdPath"`
	// MemoryMB and CPUs size the micro VM.
	MemoryMB int `json:"memoryMB"`
	CPUs     int `json:"cpus"`
	// GuacdPort is the host port forwarded to the guest guacd.
	GuacdPort int `json:"guacdPort"`
	// SSHPort is the loopback host port forwarded to the guest's temporary SSH
	// server. It stays bound but unused while the debug SSH is off.
	SSHPort int `json:"sshPort"`
	// ControlPort is the loopback host port of the appliance control channel.
	ControlPort int `json:"controlPort"`
	// Accel is "auto", "whpx" or "tcg".
	Accel string `json:"accel"`
	// Diskless installs guacamole-server at boot into the guest RAM disk. When
	// the initrd was pre-baked with guacd (build-guacd-image.sh -offline) this
	// is detected automatically and the package install is skipped.
	OfflineGuacd bool `json:"offlineGuacd"`
	// ExtraArgs are appended to the QEMU command line verbatim.
	ExtraArgs []string `json:"extraArgs"`
}

// TomcatConfig points at the bundled Servlet container and the JRE.
type TomcatConfig struct {
	Home         string `json:"home"`
	JavaExe      string `json:"javaExe"`
	Port         int    `json:"port"`
	ShutdownPort int    `json:"shutdownPort"`
	HeapMB       int    `json:"heapMB"`
	WarPath      string `json:"warPath"`
	// BindAddr is the interface Tomcat listens on. 127.0.0.1 keeps Guacamole
	// reachable only from this computer; 0.0.0.0 publishes it on the LAN.
	BindAddr string `json:"bindAddr"`
}

// GuacConfig holds the settings of the Guacamole web application itself.
type GuacConfig struct {
	Port        int    `json:"port"`
	ContextPath string `json:"contextPath"`
	HomeDir     string `json:"homeDir"`
	Hostname    string `json:"hostname"`
	SSL         bool   `json:"ssl"`
}

// Config is the whole settings document.
type Config struct {
	// Root is the installation folder that holds the writable state. It is not
	// serialised; Load sets it.
	Root string `json:"-"`
	// ExeDir is the folder that holds guacwin.exe. It is recorded so the
	// read-only runtime (Tomcat, JRE, QEMU, guacamole.war) can stay next to the
	// executable even when the writable state lives in ProgramData.
	ExeDir string `json:"exeDir,omitempty"`

	DataDir    string `json:"dataDir"`
	RuntimeDir string `json:"runtimeDir"`
	LogDir     string `json:"logDir"`
	// ConsoleAddr is the legacy listen host. It is kept in step with
	// ConsoleBindMode so an older GuacWin still reads a sensible value.
	ConsoleAddr string `json:"consoleAddr"`
	// ConsoleBindMode is where the management console answers:
	// "loopback" (127.0.0.1 only), "loopback_proxy" (127.0.0.1 behind a
	// local reverse proxy) or "all" (0.0.0.0). An empty value in an upgraded
	// guacwin.json is derived from ConsoleAddr.
	ConsoleBindMode string `json:"consoleBindMode,omitempty"`
	ConsolePort     int    `json:"consolePort"`
	OpenBrowser     bool   `json:"openBrowser"`
	AutoStart       bool   `json:"autoStart"`
	// AutoStartMode is the OS-side registration chosen in the settings page.
	// Empty means "not chosen yet": the console then reports the mode it
	// detects from the service or the startup shortcut.
	AutoStartMode string `json:"autoStartMode,omitempty"`
	// AutoStartDelaySeconds delays the stack start after logon. It is used by
	// AutoStartAfterLogon only (the service has its own delayed-auto start).
	AutoStartDelaySeconds int `json:"autoStartDelaySeconds,omitempty"`

	VM     VMConfig     `json:"vm"`
	Tomcat TomcatConfig `json:"tomcat"`
	Guac   GuacConfig   `json:"guac"`

	// listenPort moves Tomcat to an internal port for this run while the
	// session gateway owns the public one. It is never serialised: it is
	// decided at every start from the session rules.
	listenPort int `json:"-"`
}

// Default returns a configuration whose relative paths are filled in and whose
// ports are the project defaults.
func Default(root string) *Config {
	c := &Config{
		Root:                  root,
		DataDir:               "data",
		RuntimeDir:            "runtime",
		LogDir:                "logs",
		ConsoleAddr:           "127.0.0.1",
		ConsoleBindMode:       ConsoleBindLoopback,
		ConsolePort:           DefaultConsolePort,
		OpenBrowser:           true,
		AutoStart:             true,
		AutoStartMode:         "",
		AutoStartDelaySeconds: 30,
		VM: VMConfig{
			Enabled:     true,
			QemuExe:     filepath.Join("runtime", "qemu", "qemu-system-x86_64.exe"),
			KernelPath:  filepath.Join("runtime", "vm", "vmlinuz-virt"),
			InitrdPath:  filepath.Join("runtime", "vm", "guacd-initramfs.cpio.gz"),
			MemoryMB:    512,
			CPUs:        2,
			GuacdPort:   DefaultGuacdPort,
			SSHPort:     DefaultSSHPort,
			ControlPort: DefaultControlPort,
			Accel:       "auto",
		},
		Tomcat: TomcatConfig{
			Home:         filepath.Join("runtime", "tomcat"),
			JavaExe:      filepath.Join("runtime", "jre", "bin", "java.exe"),
			Port:         DefaultGuacPort,
			ShutdownPort: DefaultShutdownPort,
			HeapMB:       768,
			WarPath:      filepath.Join("runtime", "tomcat", "webapps", "guacamole.war"),
			BindAddr:     "127.0.0.1",
		},
		Guac: GuacConfig{
			Port:        DefaultGuacPort,
			ContextPath: "guacamole",
			HomeDir:     filepath.Join("data", "guacamole"),
			Hostname:    "127.0.0.1",
			SSL:         false,
		},
	}
	return c
}

// FilePath is the location of the settings document for this root.
func FilePath(root string) string {
	return filepath.Join(root, "config", "guacwin.json")
}

// PortableRoot reports whether root looks like a portable folder, i.e. it holds
// a data directory next to the executable.
func PortableRoot(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "data"))
	return err == nil && st.IsDir()
}

// Marker files the installers write next to guacwin.exe. They tell GuacWin
// where its writable state belongs:
//
//	.installed    a machine wide installation below Program Files, whose data
//	              lives in %ProgramData%\GuacWin
//	.userinstall  a per-user installation below %LOCALAPPDATA%\Programs, whose
//	              data lives in %LOCALAPPDATA%\GuacWin and needs no rights
//	              beyond the ones the user already has
const (
	InstalledMarker   = ".installed"
	UserInstallMarker = ".userinstall"
)

// DefaultRoot decides where GuacWin keeps its data when the user did not say.
// A writable folder with a data directory next to the executable wins (portable);
// otherwise the per-machine ProgramData folder is used on Windows, because a
// Program Files installation is read-only for a normal user.
func DefaultRoot(exeDir string) string {
	// The per-user installer writes .userinstall next to guacwin.exe. Its data
	// must stay inside the user's profile: the whole point of that edition is
	// that no ProgramData permission is ever needed.
	if markerExists(filepath.Join(exeDir, UserInstallMarker)) {
		if root := userRoot(); root != "" && ensureWritableRoot(root) {
			return root
		}
	}
	// The installer writes .installed next to guacwin.exe. An installed copy
	// always keeps its state in ProgramData, even when the person starting it
	// happens to be an administrator (Program Files must never hold user data).
	// When ProgramData cannot be written (a locked down or embedded Windows,
	// or a standard user starting the machine wide copy) the per-user folder is
	// used instead of failing every later save.
	if markerExists(filepath.Join(exeDir, InstalledMarker)) {
		if root := machineRoot(); root != "" && ensureWritableRoot(root) {
			return root
		}
		if root := userRoot(); root != "" && ensureWritableRoot(root) {
			return root
		}
	}
	if PortableRoot(exeDir) && dirWritable(exeDir) {
		return exeDir
	}
	if runtime.GOOS == "windows" {
		if root := machineRoot(); root != "" && ensureWritableRoot(root) {
			return root
		}
		if root := userRoot(); root != "" && ensureWritableRoot(root) {
			return root
		}
	}
	if hd, err := os.UserHomeDir(); err == nil {
		return filepath.Join(hd, ".guacwin")
	}
	return exeDir
}

func markerExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// userRoot is %LOCALAPPDATA%\GuacWin: always writable by the account that runs
// GuacWin, and removed with the profile rather than left behind machine wide.
func userRoot() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
		return filepath.Join(lad, "GuacWin")
	}
	return ""
}

// ensureWritableRoot creates root when it is missing and verifies a file can be
// written there. It is how GuacWin avoids choosing a folder it cannot use.
func ensureWritableRoot(root string) bool {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return false
	}
	return dirWritable(root)
}

func machineRoot() string {
	if runtime.GOOS == "windows" {
		if pd := os.Getenv("ProgramData"); pd != "" {
			return filepath.Join(pd, "GuacWin")
		}
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			return filepath.Join(lad, "GuacWin")
		}
	}
	if hd, err := os.UserHomeDir(); err == nil {
		return filepath.Join(hd, ".guacwin")
	}
	return ""
}

// Load reads root/config/guacwin.json, applies defaults for anything missing and
// writes the file back when it did not exist yet.
func Load(root string) (*Config, error) { return load(root, "") }

// LoadForExe is Load plus the knowledge of where guacwin.exe lives. Paths that
// point into "runtime" are rebased onto <exeDir>\runtime when that folder
// exists, which is how an installation below Program Files keeps its download
// next to the executable while its configuration stays in ProgramData.
func LoadForExe(root, exeDir string) (*Config, error) { return load(root, exeDir) }

func load(root, exeDir string) (*Config, error) {
	c := Default(root)
	path := FilePath(root)
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		// A file written before the three bind modes only has consoleAddr.
		// Clearing the default mode here lets normalise derive it from that
		// field, instead of silently narrowing an exposed 0.0.0.0 console to
		// loopback on upgrade.
		var keys map[string]json.RawMessage
		if json.Unmarshal(data, &keys) == nil {
			if _, ok := keys["consoleBindMode"]; !ok {
				c.ConsoleBindMode = ""
			}
		}
		if err := json.Unmarshal(data, c); err != nil {
			return nil, fmt.Errorf("設定ファイルを読み取れません (%s): %w", path, err)
		}
	case errors.Is(err, os.ErrNotExist):
		// keep defaults
	default:
		return nil, fmt.Errorf("設定ファイルにアクセスできません (%s): %w", path, err)
	}
	c.Root = root
	c.normalise()
	if exeDir != "" {
		c.AttachExe(exeDir)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := c.Save(); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// AttachExe records the folder that holds guacwin.exe and, when a runtime
// folder exists there that differs from the configured one (the Program Files
// installation case), rewrites the runtime related paths to point at it. It
// returns true when anything changed and should be saved.
func (c *Config) AttachExe(exeDir string) bool {
	if exeDir == "" {
		return false
	}
	changed := false
	if c.ExeDir != exeDir {
		c.ExeDir = exeDir
		changed = true
	}
	if samePath(exeDir, c.Root) {
		return changed
	}
	rt := filepath.Join(exeDir, "runtime")
	if st, err := os.Stat(rt); err != nil || !st.IsDir() {
		return changed
	}
	setString := func(dst *string, value string) {
		if *dst != value {
			*dst = value
			changed = true
		}
	}
	setString(&c.RuntimeDir, rt)
	setString(&c.VM.QemuExe, rebaseRuntime(c.VM.QemuExe, c.Root, rt))
	setString(&c.VM.KernelPath, rebaseRuntime(c.VM.KernelPath, c.Root, rt))
	setString(&c.VM.InitrdPath, rebaseRuntime(c.VM.InitrdPath, c.Root, rt))
	setString(&c.Tomcat.Home, rebaseRuntime(c.Tomcat.Home, c.Root, rt))
	setString(&c.Tomcat.JavaExe, rebaseRuntime(c.Tomcat.JavaExe, c.Root, rt))
	setString(&c.Tomcat.WarPath, rebaseRuntime(c.Tomcat.WarPath, c.Root, rt))
	return changed
}

// rebaseRuntime maps a relative or root-relative path below "runtime" onto the
// real runtime folder. Other paths are returned unchanged.
func rebaseRuntime(p, root, runtimeDir string) string {
	if p == "" {
		return p
	}
	rel := p
	if filepath.IsAbs(p) || (len(p) > 1 && p[1] == ':') {
		r, err := filepath.Rel(root, p)
		if err != nil {
			return p
		}
		rel = r
	}
	rel = filepath.ToSlash(rel)
	if rel == "runtime" {
		return runtimeDir
	}
	if strings.HasPrefix(rel, "runtime/") {
		return filepath.Join(runtimeDir, filepath.FromSlash(strings.TrimPrefix(rel, "runtime/")))
	}
	return p
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}

func (c *Config) normalise() {
	d := Default(c.Root)
	if c.DataDir == "" {
		c.DataDir = d.DataDir
	}
	if c.RuntimeDir == "" {
		c.RuntimeDir = d.RuntimeDir
	}
	if c.LogDir == "" {
		c.LogDir = d.LogDir
	}
	// The mode wins over the legacy address: it is what the pages, the
	// installers and the request checks use, and consoleAddr is rewritten to
	// match so an older build cannot listen somewhere unexpected.
	c.ConsoleBindMode = deriveConsoleBindMode(c.ConsoleBindMode, c.ConsoleAddr)
	c.ConsoleAddr = consoleAddrForBindMode(c.ConsoleBindMode)
	if c.ConsolePort == 0 {
		c.ConsolePort = d.ConsolePort
	}
	if c.VM.QemuExe == "" {
		c.VM.QemuExe = d.VM.QemuExe
	}
	if c.VM.KernelPath == "" {
		c.VM.KernelPath = d.VM.KernelPath
	}
	if c.VM.InitrdPath == "" {
		c.VM.InitrdPath = d.VM.InitrdPath
	}
	if c.VM.MemoryMB <= 0 {
		c.VM.MemoryMB = d.VM.MemoryMB
	}
	if c.VM.CPUs <= 0 {
		c.VM.CPUs = d.VM.CPUs
	}
	if c.VM.GuacdPort == 0 {
		c.VM.GuacdPort = d.VM.GuacdPort
	}
	if c.VM.SSHPort == 0 {
		c.VM.SSHPort = d.VM.SSHPort
	}
	if c.VM.ControlPort == 0 {
		c.VM.ControlPort = d.VM.ControlPort
	}
	if c.VM.Accel == "" {
		c.VM.Accel = d.VM.Accel
	}
	if c.Tomcat.Home == "" {
		c.Tomcat.Home = d.Tomcat.Home
	}
	if c.Tomcat.JavaExe == "" {
		c.Tomcat.JavaExe = d.Tomcat.JavaExe
	}
	if c.Tomcat.Port == 0 {
		c.Tomcat.Port = d.Tomcat.Port
	}
	if c.Tomcat.ShutdownPort == 0 {
		c.Tomcat.ShutdownPort = d.Tomcat.ShutdownPort
	}
	if c.Tomcat.HeapMB <= 0 {
		c.Tomcat.HeapMB = d.Tomcat.HeapMB
	}
	if c.Tomcat.WarPath == "" {
		c.Tomcat.WarPath = d.Tomcat.WarPath
	}
	if c.Tomcat.BindAddr == "" {
		c.Tomcat.BindAddr = d.Tomcat.BindAddr
	}
	if c.Guac.Port == 0 {
		c.Guac.Port = c.Tomcat.Port
	}
	if c.Guac.ContextPath == "" {
		c.Guac.ContextPath = d.Guac.ContextPath
	}
	if c.Guac.HomeDir == "" {
		c.Guac.HomeDir = d.Guac.HomeDir
	}
	if c.Guac.Hostname == "" {
		c.Guac.Hostname = d.Guac.Hostname
	}
	c.Guac.ContextPath = strings.Trim(c.Guac.ContextPath, "/")
}

// Validate checks the values a typo could break.
func (c *Config) Validate() error {
	ports := map[string]int{
		"管理コンソール":    c.ConsolePort,
		"Tomcat":     c.Tomcat.Port,
		"Tomcat 停止用": c.Tomcat.ShutdownPort,
		"guacd":      c.VM.GuacdPort,
		"デバッグ SSH":   c.VM.SSHPort,
		"制御チャネル":     c.VM.ControlPort,
	}
	for name, p := range ports {
		if p < 1 || p > 65535 {
			return fmt.Errorf("%s のポート番号が範囲外です: %d", name, p)
		}
	}
	seen := map[int]string{}
	for _, name := range []string{"管理コンソール", "Tomcat", "Tomcat 停止用", "guacd", "デバッグ SSH", "制御チャネル"} {
		p := ports[name]
		if other, dup := seen[p]; dup {
			return fmt.Errorf("%s と %s が同じポート %d を使っています", other, name, p)
		}
		seen[p] = name
	}
	switch c.VM.Accel {
	case "auto", "whpx", "tcg":
	default:
		return fmt.Errorf("アクセラレータは auto / whpx / tcg のいずれかです: %q", c.VM.Accel)
	}
	if c.Tomcat.HeapMB < 256 {
		return fmt.Errorf("Tomcat のヒープサイズが小さすぎます: %d MB", c.Tomcat.HeapMB)
	}
	if c.VM.MemoryMB < 256 {
		return fmt.Errorf("guacd VM のメモリが小さすぎます: %d MB", c.VM.MemoryMB)
	}
	switch deriveConsoleBindMode(c.ConsoleBindMode, c.ConsoleAddr) {
	case ConsoleBindLoopback, ConsoleBindLoopbackProxy, ConsoleBindAll:
	default:
		return fmt.Errorf("管理コンソールの公開範囲が不正です: %q", c.ConsoleBindMode)
	}
	switch c.AutoStartMode {
	case "", AutoStartNone, AutoStartBeforeLogon, AutoStartBeforeLogonDelayed, AutoStartAfterLogon:
	default:
		return fmt.Errorf("自動起動の種類が不正です: %q", c.AutoStartMode)
	}
	if c.AutoStartDelaySeconds < 0 || c.AutoStartDelaySeconds > 86400 {
		return fmt.Errorf("自動起動の遅延時間は 0〜86400 秒の範囲で指定してください: %d", c.AutoStartDelaySeconds)
	}
	return nil
}

// Save writes the settings document atomically.
func (c *Config) Save() error {
	path := FilePath(c.Root)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Abs resolves a possibly relative path against the installation root.
func (c *Config) Abs(p string) string {
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) || (len(p) > 1 && p[1] == ':') || strings.HasPrefix(p, `\\`) {
		return filepath.Clean(p)
	}
	return filepath.Join(c.Root, filepath.FromSlash(p))
}

// DataPath resolves a path inside the data directory.
func (c *Config) DataPath(parts ...string) string {
	return filepath.Join(append([]string{c.Abs(c.DataDir)}, parts...)...)
}

// RuntimeBase is the folder holding the downloaded runtime. In an installation
// where the state lives in ProgramData but the installer downloaded the
// runtime next to guacwin.exe, the executable's folder wins.
func (c *Config) RuntimeBase() string {
	if filepath.IsAbs(c.RuntimeDir) || (len(c.RuntimeDir) > 1 && c.RuntimeDir[1] == ':') {
		return filepath.Clean(c.RuntimeDir)
	}
	p := c.Abs(c.RuntimeDir)
	if c.ExeDir != "" && !samePath(c.ExeDir, c.Root) {
		alt := filepath.Join(c.ExeDir, filepath.FromSlash(c.RuntimeDir))
		if st, err := os.Stat(alt); err == nil && st.IsDir() {
			return alt
		}
	}
	return p
}

// RuntimePath resolves a path inside the runtime directory.
func (c *Config) RuntimePath(parts ...string) string {
	return filepath.Join(append([]string{c.RuntimeBase()}, parts...)...)
}

// ResourcePath resolves a configured runtime file (QEMU, JRE, Tomcat, war,
// kernel, initrd). Values that start with "runtime" follow RuntimeBase so a
// moved installation keeps working; absolute paths are used as they are.
func (c *Config) ResourcePath(p string) string {
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) || (len(p) > 1 && p[1] == ':') || strings.HasPrefix(p, `\\`) {
		return filepath.Clean(p)
	}
	rel := filepath.ToSlash(p)
	if rel == "runtime" {
		return c.RuntimeBase()
	}
	if strings.HasPrefix(rel, "runtime/") {
		return filepath.Join(c.RuntimeBase(), filepath.FromSlash(strings.TrimPrefix(rel, "runtime/")))
	}
	return c.Abs(p)
}

// LogPath resolves a path inside the log directory.
func (c *Config) LogPath(name string) string {
	return filepath.Join(c.Abs(c.LogDir), name)
}

// TomcatBase is the writable CATALINA_BASE below the data folder.
func (c *Config) TomcatBase() string { return c.DataPath("tomcat") }

// GuacamoleHome is GUACAMOLE_HOME: guacamole.properties and user-mapping.xml.
func (c *Config) GuacamoleHome() string { return c.Abs(c.Guac.HomeDir) }

// PropertiesPath is guacamole.properties.
func (c *Config) PropertiesPath() string {
	return filepath.Join(c.GuacamoleHome(), "guacamole.properties")
}

// UserMappingPath is user-mapping.xml.
func (c *Config) UserMappingPath() string {
	return filepath.Join(c.GuacamoleHome(), "user-mapping.xml")
}

// VMDir is where the appliance kernel and initrd live (runtime\vm).
func (c *Config) VMDir() string { return c.RuntimePath("vm") }

// GuacdAddress is the loopback address guacd listens on.
func (c *Config) GuacdAddress() string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(c.VM.GuacdPort))
}

// ConsoleBindModeValue is the effective mode, never empty.
func (c *Config) ConsoleBindModeValue() string {
	return deriveConsoleBindMode(c.ConsoleBindMode, c.ConsoleAddr)
}

// SetConsoleBindMode validates and stores a mode, keeping consoleAddr in step.
func (c *Config) SetConsoleBindMode(mode string) error {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case ConsoleBindLoopback, ConsoleBindLoopbackProxy, ConsoleBindAll:
	default:
		return fmt.Errorf("管理コンソールの公開範囲は %s / %s / %s のいずれかです: %q",
			ConsoleBindLoopback, ConsoleBindLoopbackProxy, ConsoleBindAll, mode)
	}
	c.ConsoleBindMode = m
	c.ConsoleAddr = consoleAddrForBindMode(m)
	return nil
}

// ConsoleBindHost is the interface the console binds: loopback for both
// 127.0.0.1 modes, 0.0.0.0 for the "all" mode.
func (c *Config) ConsoleBindHost() string {
	if c.ConsoleBindModeValue() == ConsoleBindAll {
		return "0.0.0.0"
	}
	return "127.0.0.1"
}

// ConsoleListenAddress is what the HTTP server binds (net.Listen).
func (c *Config) ConsoleListenAddress() string {
	return net.JoinHostPort(c.ConsoleBindHost(), strconv.Itoa(c.ConsolePort))
}

// ConsoleAddress is the address another GuacWin process connects to. It is
// always loopback: 0.0.0.0 is a listen address, never a destination, so the
// tray, the second console and the service probe never dial it.
func (c *Config) ConsoleAddress() string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(c.ConsolePort))
}

// ConsoleURL is the browser URL of the management console. Like
// ConsoleAddress it is always 127.0.0.1; ConsoleLANURLs lists the addresses
// other devices can use when the mode publishes the port.
func (c *Config) ConsoleURL() string {
	return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(c.ConsolePort)) + "/"
}

// ConsoleAllowsProxy reports whether the mode trusts X-Forwarded-* / Forwarded
// headers from a loopback reverse proxy.
func (c *Config) ConsoleAllowsProxy() bool {
	return c.ConsoleBindModeValue() == ConsoleBindLoopbackProxy
}

// ConsoleLANURLs lists the URLs another device can open when the console binds
// 0.0.0.0. It is empty for the loopback modes.
func (c *Config) ConsoleLANURLs() []string {
	if c.ConsoleBindModeValue() != ConsoleBindAll {
		return nil
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	port := strconv.Itoa(c.ConsolePort)
	seen := map[string]bool{}
	var urls []string
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil {
			continue
		}
		s := ip4.String()
		if seen[s] {
			continue
		}
		seen[s] = true
		urls = append(urls, "http://"+net.JoinHostPort(s, port)+"/")
	}
	sort.Strings(urls)
	return urls
}

// GuacamoleURL is the browser URL of the Guacamole client.
func (c *Config) GuacamoleURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/%s/", c.Tomcat.Port, c.Guac.ContextPath)
}

// EnsureDirs creates the writable directories GuacWin needs.
func (c *Config) EnsureDirs() error {
	dirs := []string{
		filepath.Join(c.Root, "config"),
		c.Abs(c.DataDir),
		c.RuntimeBase(),
		c.Abs(c.LogDir),
		c.TomcatBase(),
		c.GuacamoleHome(),
		c.VMDir(),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("%s を作成できません: %w", d, err)
		}
	}
	return nil
}

// dirWritable reports whether the current user may create files in dir.
func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".guacwin-write-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// FindFreePort returns an unused TCP port at or above start.
func FindFreePort(start int) int {
	for p := start; p < start+200 && p <= 65535; p++ {
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)))
		if err != nil {
			continue
		}
		_ = l.Close()
		return p
	}
	return start
}
