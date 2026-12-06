package config

import (
	"net"
	"net/url"
	"strconv"
	"strings"

	"guacwin/src/guacxml"
	"guacwin/src/session"
)

// SessionTimeoutsPath is the per-user session rule file below GUACAMOLE_HOME.
func (c *Config) SessionTimeoutsPath() string {
	return session.Path(c.GuacamoleHome())
}

// SessionStore loads the session rules. When the file does not exist yet the
// current api-session-timeout is used as the standard rule, so a user who only
// ever edited guacamole.properties keeps the timeout they set there.
func (c *Config) SessionStore() (*session.Store, error) {
	fallback := 60
	if props, err := guacxml.LoadProperties(c.PropertiesPath()); err == nil {
		if n, convErr := strconv.Atoi(strings.TrimSpace(props.Value("api-session-timeout"))); convErr == nil {
			fallback = n
		}
	}
	return session.Load(c.SessionTimeoutsPath(), fallback)
}

// SaveSessionStore writes the rules and sets api-session-timeout to the value
// Guacamole needs so it never ends a session earlier than the rules allow.
func (c *Config) SaveSessionStore(store *session.Store) error {
	if store == nil {
		return nil
	}
	if err := store.Save(c.SessionTimeoutsPath()); err != nil {
		return err
	}
	props, err := guacxml.LoadProperties(c.PropertiesPath())
	if err != nil {
		return err
	}
	props.Set("api-session-timeout", strconv.Itoa(store.ServerMinutes()))
	return props.Save()
}

// SyncSessionTimeout rewrites only api-session-timeout from an already loaded
// store. Used at every start so the properties file matches the rules even
// after the rules file was edited by hand.
func (c *Config) SyncSessionTimeout(store *session.Store) error {
	if store == nil {
		return nil
	}
	props, err := guacxml.LoadProperties(c.PropertiesPath())
	if err != nil {
		return err
	}
	want := strconv.Itoa(store.ServerMinutes())
	if strings.TrimSpace(props.Value("api-session-timeout")) == want {
		return nil
	}
	props.Set("api-session-timeout", want)
	return props.Save()
}

// SetTomcatHTTPPort moves Tomcat to the internal port for this run. Zero means
// "use the configured public port".
func (c *Config) SetTomcatHTTPPort(port int) { c.listenPort = port }

// TomcatHTTPPort is the port Tomcat really listens on: the public one, or the
// internal one next to it while the session gateway owns the public port.
func (c *Config) TomcatHTTPPort() int {
	if c.listenPort > 0 {
		return c.listenPort
	}
	return c.Tomcat.Port
}

// InternalTomcatPort is the loopback-only port Tomcat uses behind the session
// gateway. It stays next to the public port so firewalls and the QEMU forward
// keep working unchanged.
func (c *Config) InternalTomcatPort() int {
	port := c.Tomcat.Port + 1000
	if port > 65535 {
		port = c.Tomcat.Port - 1000
	}
	return port
}

// TomcatBindAddr is where Tomcat and the gateway listen.
func (c *Config) TomcatBindAddr() string {
	if addr := strings.TrimSpace(c.Tomcat.BindAddr); addr != "" {
		return addr
	}
	return "127.0.0.1"
}

// SessionGatewayListen is the public address of the session gateway (the URL
// the Guacamole client is served from).
func (c *Config) SessionGatewayListen() string {
	return net.JoinHostPort(c.TomcatBindAddr(), strconv.Itoa(c.Tomcat.Port))
}

// SessionGatewayTarget is the URL of the Tomcat behind the gateway.
func (c *Config) SessionGatewayTarget() *url.URL {
	return &url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(c.TomcatBindAddr(), strconv.Itoa(c.InternalTomcatPort())),
	}
}

// TomcatInternalURL is the address Tomcat answers on while the gateway runs.
func (c *Config) TomcatInternalURL() string {
	return "http://" + net.JoinHostPort(c.TomcatBindAddr(), strconv.Itoa(c.InternalTomcatPort())) + "/"
}
