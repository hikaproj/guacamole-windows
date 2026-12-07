package console

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"guacwin/src/config"
)

// This file decides who may use the management console. The console has three
// bind modes (see config.ConsoleBindMode):
//
//	loopback      127.0.0.1 only, no proxy headers at all
//	loopback_proxy 127.0.0.1 behind a local reverse proxy that sets
//	              X-Forwarded-Host / X-Forwarded-Proto / X-Forwarded-For /
//	              Forwarded
//	all           0.0.0.0, any interface (LAN), proxy headers ignored
//
// Every request passes resolveOrigin (who is asking, and may they reach us)
// and, for state changing methods, an Origin / Referer equality check against
// the host the browser actually used. The per-run form token stays the main
// barrier; these checks stop a page on another site from driving the console
// and keep the 127.0.0.1 modes unreachable through a rebinding DNS name.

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
	// Published is true when the console was intentionally opened to another
	// address: the all mode, or a request a trusted local reverse proxy
	// forwarded. The null origin rule accepts such a host, because the console
	// already accepts that anyone holding the address may reach it.
	Published bool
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

// selfNames is the set of names that address this computer: its host name,
// every interface address and the loopback names. The Origin check accepts a
// request whose Origin and Host both name this machine even when the browser
// and a locally installed HTTP filter disagree on which of the names to use.
// A DNS rebinding page cannot use them, because its own name is none of them.
var (
	selfNamesOnce sync.Once
	selfNamesSet  map[string]bool
)

func selfNames() map[string]bool {
	selfNamesOnce.Do(func() {
		set := map[string]bool{
			"127.0.0.1": true, "localhost": true, "::1": true,
		}
		if host, err := os.Hostname(); err == nil {
			set[normaliseName(host)] = true
		}
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, a := range addrs {
				if ipNet, ok := a.(*net.IPNet); ok {
					set[normaliseName(ipNet.IP.String())] = true
				}
			}
		}
		selfNamesSet = set
	})
	return selfNamesSet
}

// normaliseName lowercases a host name and strips a trailing root dot.
func normaliseName(name string) string {
	name = strings.ToLower(strings.Trim(strings.TrimSpace(name), "[]"))
	return strings.TrimSuffix(name, ".")
}

// splitAuthority separates host and port of an authority, using the scheme's
// default port when the authority does not name one. The comparison must treat
// "guac.example.com" and "guac.example.com:443" as the same site.
func splitAuthority(authority, proto string) (host, port string) {
	authority = strings.TrimSpace(authority)
	if authority == "" {
		return "", ""
	}
	if h, p, err := net.SplitHostPort(authority); err == nil {
		return normaliseName(h), p
	}
	host = normaliseName(authority)
	switch strings.ToLower(proto) {
	case "https":
		port = "443"
	default:
		port = "80"
	}
	return host, port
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

// hostWithoutPort strips the port and brackets of an authority.
func hostWithoutPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.Trim(host, "[]"))
}

// isLoopbackHostName reports whether an authority names this computer.
func isLoopbackHostName(host string) bool {
	switch hostWithoutPort(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// isLoopbackPeer reports whether the TCP peer is this computer.
func isLoopbackPeer(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// resolveOrigin decides whether the console may serve a request at all and
// what it should treat as the browser's host.
func (s *Server) resolveOrigin(r *http.Request) (requestOrigin, bool) {
	// The mode the listener was opened with, not a value saved since: the
	// socket that accepted this request is the thing being protected.
	mode := s.bindMode
	direct := r.Host
	if strings.TrimSpace(direct) == "" {
		return requestOrigin{}, false
	}
	f := parseForwarded(r)

	switch mode {
	case config.ConsoleBindAll:
		// The port is published on purpose. A client on the LAN may send
		// proxy headers, but they are not trusted: the browser's Host is what
		// it actually opened.
		return requestOrigin{Host: direct, Proto: "http", Client: r.RemoteAddr, Published: true}, true

	case config.ConsoleBindLoopbackProxy:
		// Only a process on this machine may talk to the socket, which is
		// what makes the forwarded headers trustworthy.
		if !isLoopbackPeer(r.RemoteAddr) {
			return requestOrigin{}, false
		}
		if !f.present {
			if !isLoopbackHostName(direct) {
				return requestOrigin{}, false
			}
			return requestOrigin{Host: direct, Proto: "http", Client: r.RemoteAddr}, true
		}
		host := f.host
		if host == "" {
			host = direct
		}
		if !validAuthority(host) {
			return requestOrigin{}, false
		}
		proto := f.proto
		if proto == "" {
			proto = "http"
		}
		client := f.client
		if client == "" {
			client = r.RemoteAddr
		}
		return requestOrigin{Host: host, Proto: proto, Client: client, Proxied: true, Published: true}, true

	default: // config.ConsoleBindLoopback
		// No proxy may claim a different host in this mode. X-Forwarded-For
		// alone is ignored rather than refused: a local HTTP filter (an
		// antivirus web shield) adds it to loopback traffic, and it cannot
		// change which site the browser used. Refusing it made every click in
		// the console fail on such a machine.
		if f.host != "" || f.proto != "" {
			return requestOrigin{}, false
		}
		if !isLoopbackHostName(direct) && !selfNames()[normaliseName(hostWithoutPort(direct))] {
			return requestOrigin{}, false
		}
		return requestOrigin{Host: direct, Proto: "http", Client: r.RemoteAddr}, true
	}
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

// sameOrigin reports whether an Origin / Referer value names the host the
// browser used. The scheme is not compared because a TLS terminating proxy
// speaks http to the console while the browser saw https.
//
// Besides the exact authority, the names that all mean "this computer" are
// accepted as equal: http://127.0.0.1:38180, http://localhost:38180 and
// http://[::1]:38180 are the same console, and a locally installed HTTP filter
// (an antivirus web shield, a proxy add-on) that rewrites Host to the machine
// name must not turn the user's own click into a cross-site request. The port
// always has to match, so another listener on this PC is still a different
// site.
func (o requestOrigin) sameOrigin(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, o.Host) {
		return true
	}
	originHost, originPort := splitAuthority(u.Host, u.Scheme)
	selfHost, selfPort := splitAuthority(o.Host, o.Proto)
	if originHost == "" || selfHost == "" || originPort != selfPort {
		return false
	}
	if originHost == selfHost {
		return true
	}
	names := selfNames()
	return names[originHost] && names[selfHost]
}

// safeMethod reports whether a method cannot change state.
func safeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}

// nullOrigin reports whether a browser sent no usable origin. A missing header
// is what command line tools and the tray send; the literal "null" is what a
// browser sends when the origin is opaque to it:
//
//   - a form post (a navigation) from a page whose Referrer-Policy is
//     no-referrer, or a cross-origin form post under the same-origin policy,
//   - a page opened from file://, a sandboxed iframe or an extension.
//
// Chrome and Edge send Origin: null for every plain form post from a page with
// Referrer-Policy: no-referrer, which is why v1.1.4's equality check refused
// every form button in the console while its fetch() buttons kept working.
func nullOrigin(value string) bool {
	value = strings.TrimSpace(value)
	return value == "" || strings.EqualFold(value, "null")
}

// selfHosted reports whether the authority the browser used names this
// computer: a loopback name, the machine name, or one of its addresses.
func (o requestOrigin) selfHosted() bool {
	if isLoopbackHostName(o.Host) {
		return true
	}
	return selfNames()[normaliseName(hostWithoutPort(o.Host))]
}

// fetchSite is the Sec-Fetch-Site value of a request, lowercased. Browsers send
// it to the console (127.0.0.1 and localhost count as trustworthy); command
// line tools never do.
func fetchSite(r *http.Request) string {
	return strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
}

// trustedNullOrigin decides a state changing request that carries no usable
// Origin and no usable Referer.
//
// It is allowed only when the request is addressed to this computer and the
// browser does not say it came from another site. A page on another site can
// reach 127.0.0.1:38180 with a form post, but its request is cross-site: the
// browsers that send Sec-Fetch-Site say so, and the per-run form token is still
// required for anything that changes state. Denying "null" outright, as v1.1.4
// did, refused the console's own form buttons instead.
func (o requestOrigin) trustedNullOrigin(r *http.Request) bool {
	if !o.selfHosted() && !o.Published {
		return false
	}
	switch fetchSite(r) {
	case "", "same-origin", "same-site", "none":
		return true
	}
	return false
}

// originAllowed checks the Origin (or Referer) of a state changing request.
//
// The order is deliberate: a real Origin has to name this console; a real
// Referer is the fallback when Origin is missing; and only when neither carries
// a usable value does trustedNullOrigin decide. A cross-site request is refused
// before any of that, because no page on another site has a reason to send a
// POST to the management console.
func (o requestOrigin) originAllowed(r *http.Request) bool {
	if safeMethod(r.Method) {
		return true
	}
	if fetchSite(r) == "cross-site" {
		return false
	}
	if origin := r.Header.Get("Origin"); !nullOrigin(origin) {
		return o.sameOrigin(origin)
	}
	if referer := r.Header.Get("Referer"); !nullOrigin(referer) {
		return o.sameOrigin(referer)
	}
	return o.trustedNullOrigin(r)
}

// denyReason is the message shown when resolveOrigin refused a request.
func denyReason(mode string) string {
	switch mode {
	case config.ConsoleBindLoopbackProxy:
		return "この管理コンソールは、この PC 上のリバースプロキシ経由でのみアクセスできます"
	case config.ConsoleBindAll:
		return "この管理コンソールのアドレスを確認できませんでした"
	default:
		return "この管理コンソールは 127.0.0.1 (この PC) からのみアクセスできます"
	}
}

// originDeniedReason is the message for a state changing request whose Origin
// does not match the host it was sent to.
func originDeniedReason() string {
	return "別のサイトからの操作は拒否しました (Origin が管理コンソールのアドレスと一致しません)"
}
