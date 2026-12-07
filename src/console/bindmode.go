package console

import (
	"net/http"
	"strings"

	"guacwin/src/config"
)

// This file decides what host the management console believes a request used.
// The console has three bind modes (see config.ConsoleBindMode):
//
//	loopback       127.0.0.1 only, proxy headers ignored
//	loopback_proxy 127.0.0.1 behind a local reverse proxy that sets
//	               X-Forwarded-Host / X-Forwarded-Proto / X-Forwarded-For /
//	               Forwarded
//	all            0.0.0.0, any interface (LAN), proxy headers ignored
//
// Until v1.1.6 every request also had to pass an Origin / Referer equality
// check and a Host name check, and a request that failed either one was
// refused with 403. Those checks refused real browsers (a plain form post
// carries Origin: null, a locally installed HTTP filter rewrites Host, a
// reverse proxy forwards its own Host) and v1.1.7 removes them: the console
// no longer refuses a request because of the Origin, Referer, Sec-Fetch-Site,
// Host or forwarded headers it carries.
//
// What protects the console is the address the mode opens and the per-run
// form token. loopback and loopback_proxy listen on 127.0.0.1 only, so only a
// process on this computer can reach them at all; all listens on 0.0.0.0 on
// purpose. Every state changing request still needs the 128 bit token that
// only the console's own pages receive (see checkToken). The bind mode still
// decides the address, and loopback_proxy still reads the proxy headers so
// that links, redirects and the pages name the address the browser used.

// requestOrigin is what the console believes about a request after the
// forwarding headers the current mode allows.
type requestOrigin struct {
	// Host is the authority the browser used, with the port when it was not
	// the default one ("192.168.1.10:38180", "guac.example.com").
	Host string
	// Proto is "http" or "https" as the browser saw it.
	Proto string
	// Client is the peer address, or the X-Forwarded-For / Forwarded value
	// when a trusted proxy supplied it.
	Client string
	// Proxied is true when a forwarded header was honoured.
	Proxied bool
}

// forwarded is the part of the proxy headers the console understands.
type forwarded struct {
	present bool
	host    string
	proto   string
	client  string
}

// parseForwarded reads X-Forwarded-Host, X-Forwarded-Proto, X-Forwarded-For
// and the RFC 7239 Forwarded header. A proxy chain is reduced to the first
// value, which is the one the client wrote.
func parseForwarded(r *http.Request) forwarded {
	var f forwarded
	if v := headerFirst(r.Header.Get("X-Forwarded-Host")); v != "" {
		f.present = true
		f.host = v
	}
	if v := headerFirst(r.Header.Get("X-Forwarded-Proto")); v != "" {
		f.present = true
		f.proto = strings.ToLower(v)
	}
	if v := headerFirst(r.Header.Get("X-Forwarded-For")); v != "" {
		f.present = true
		f.client = v
	}
	if v := r.Header.Get("Forwarded"); v != "" {
		f.present = true
		host, proto := parseForwardedRFC7239(headerFirst(v))
		if f.host == "" && host != "" {
			f.host = host
		}
		if f.proto == "" && proto != "" {
			f.proto = proto
		}
	}
	if f.proto != "" && f.proto != "http" && f.proto != "https" {
		// A nonsense scheme is treated like a missing one.
		f.proto = ""
	}
	return f
}

// headerFirst returns the first element of a comma separated header.
func headerFirst(v string) string {
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

// parseForwardedRFC7239 reads host= and proto= out of one Forwarded element.
// Quoted values are unquoted; parameters the console does not need are
// ignored.
func parseForwardedRFC7239(v string) (host, proto string) {
	for _, part := range strings.Split(v, ";") {
		k, val, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		val = strings.Trim(strings.TrimSpace(val), `"`)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "host":
			host = val
		case "proto":
			proto = strings.ToLower(val)
		}
	}
	return host, proto
}

// resolveOrigin reports the host, scheme and client the browser used for this
// request. It never refuses a request: the mode only decides whether the
// forwarding headers may name the host.
func (s *Server) resolveOrigin(r *http.Request) requestOrigin {
	direct := strings.TrimSpace(r.Host)
	if direct == "" {
		direct = s.cfg.ConsoleListenAddress()
	}
	o := requestOrigin{Host: direct, Proto: "http", Client: r.RemoteAddr}
	// The mode the listener was opened with, not a value saved since: the
	// socket that accepted this request is the thing being described.
	if s.bindMode != config.ConsoleBindLoopbackProxy {
		// In loopback and all, the browser's own Host is what it opened. A
		// proxy header cannot name another host here; it is ignored rather
		// than refused, so a local HTTP filter or a proxy in front of the
		// console never turns a click into a 403.
		return o
	}
	f := parseForwarded(r)
	if f.host != "" && validAuthority(f.host) {
		o.Host = f.host
		o.Proxied = true
	}
	if f.proto != "" {
		o.Proto = f.proto
		o.Proxied = true
	}
	if f.client != "" {
		o.Client = f.client
		o.Proxied = true
	}
	return o
}

// validAuthority rejects header values that cannot be a host[:port].
func validAuthority(a string) bool {
	if a == "" || len(a) > 255 {
		return false
	}
	for _, r := range a {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-' || r == '.' || r == ':' || r == '[' || r == ']' || r == '_':
		default:
			return false
		}
	}
	if strings.Contains(a, "/") || strings.Contains(a, "\\") || strings.HasPrefix(a, ".") {
		return false
	}
	return true
}
