package guacxml

import (
	"fmt"
	"strings"
)

// GuestHostAlias is the address the guacd appliance uses to reach the Windows
// host itself. QEMU's user-mode network gives the guest 10.0.2.15 and maps the
// host's loopback interface to 10.0.2.2.
const GuestHostAlias = "10.0.2.2"

// IsLoopbackHost reports whether a connection host means "this machine". To a
// process running on Windows that is 127.0.0.1 or localhost; to guacd inside
// the appliance the same value would point at the appliance itself, where no
// RDP/VNC/SSH server is listening.
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.Trim(h, "[]")
	h = strings.TrimSuffix(h, ".")
	if h == "localhost" || h == "::1" || h == "0:0:0:0:0:0:0:1" {
		return true
	}
	if strings.HasPrefix(h, "127.") {
		// 127.0.0.1 and the rest of 127.0.0.0/8 are all loopback.
		return true
	}
	return false
}

// RewriteLoopbackHost points a connection at the Windows host as seen from the
// appliance. It reports whether the host was changed.
func (c *Connection) RewriteLoopbackHost() bool {
	host := strings.TrimSpace(c.Get("hostname"))
	if host == "" || !IsLoopbackHost(host) {
		return false
	}
	c.Set("hostname", GuestHostAlias)
	return true
}

// LoopbackUse names one connection whose host is the local machine.
type LoopbackUse struct {
	Username   string
	Connection string
	Host       string
}

// LoopbackConnections lists the connections that still point at the host's own
// loopback address, which the appliance cannot reach as written.
func (m *Mapping) LoopbackConnections() []LoopbackUse {
	var out []LoopbackUse
	for _, u := range m.Users {
		for _, c := range u.Connections {
			host := strings.TrimSpace(c.Get("hostname"))
			if host != "" && IsLoopbackHost(host) {
				out = append(out, LoopbackUse{Username: u.Username, Connection: c.Name, Host: host})
			}
		}
	}
	return out
}

// RewriteLoopbackHosts points every loopback connection at the Windows host as
// seen from the appliance and returns the names it changed.
func (m *Mapping) RewriteLoopbackHosts() []string {
	var changed []string
	for i := range m.Users {
		u := &m.Users[i]
		for j := range u.Connections {
			if u.Connections[j].RewriteLoopbackHost() {
				changed = append(changed, fmt.Sprintf("%s / %s", u.Username, u.Connections[j].Name))
			}
		}
	}
	return changed
}
