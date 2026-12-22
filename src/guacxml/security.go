package guacxml

import "strings"

// PinnedNLASecurity is the value GuacWin wrote for every new RDP connection up
// to v1.1.7 (the console's field default and the sample connection both used
// it). Forcing it makes FreeRDP request NLA before knowing whether the server
// accepts it, and a server that only offers TLS or plain RDP closes the
// connection at once:
//
//	INFO: Security mode: NLA
//	INFO: RDP server closed/refused connection: Security negotiation failed (wrong security type?)
//
// The Guacamole/FreeRDP default (no security parameter at all) negotiates with
// the server and picks NLA when the server requires it, so removing the pinned
// value keeps NLA working where it is needed and lets everything else connect.
const PinnedNLASecurity = "nla"

// ReleasePinnedNLA removes an explicit security=nla from every RDP connection
// and returns the names it changed. It is called when the stack starts so a
// user-mapping.xml written by GuacWin 1.1.7 or older connects again without
// having to edit each connection. A connection whose security is any other
// explicit value (tls, nla-ext, rdp, vmconnect) is left alone.
func (m *Mapping) ReleasePinnedNLA() []string {
	var changed []string
	for i := range m.Users {
		u := &m.Users[i]
		for j := range u.Connections {
			c := &u.Connections[j]
			if !strings.EqualFold(strings.TrimSpace(c.Protocol), "rdp") {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(c.Get("security")), PinnedNLASecurity) {
				continue
			}
			c.Delete("security")
			changed = append(changed, c.Name)
		}
	}
	return changed
}

// PinnedNLAConnections lists the connections that still force NLA. The console
// and the startup log can show them instead of silently rewriting a file the
// user edited by hand.
func (m *Mapping) PinnedNLAConnections() []string {
	var out []string
	for i := range m.Users {
		u := &m.Users[i]
		for j := range u.Connections {
			c := &u.Connections[j]
			if strings.EqualFold(strings.TrimSpace(c.Protocol), "rdp") &&
				strings.EqualFold(strings.TrimSpace(c.Get("security")), PinnedNLASecurity) {
				out = append(out, c.Name)
			}
		}
	}
	return out
}
