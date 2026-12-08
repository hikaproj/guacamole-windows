// Package netcheck answers "can GuacWin reach this connection at all, and will
// the VNC server accept it" before a browser session is opened.
//
// It exists because a failing VNC connection used to be a single sentence -
// "Unable to connect to VNC server." - with no way to tell a closed port from a
// password the server never offered, or from an authentication type Guacamole's
// VNC client cannot speak (RealVNC's RSA-AES, for example). The remote frame
// buffer protocol starts with a plain, password-free exchange that names the
// authentication types the server offers, so the answer can be given without
// touching the server's settings.
package netcheck

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// DefaultTimeout is short enough for a web page and long enough for a LAN host
// that is asleep but waking.
const DefaultTimeout = 5 * time.Second

// Report is the outcome of a check.
type Report struct {
	// Dialed is true once the TCP connection was accepted.
	Dialed bool
	// ServerVersion is the RFB version banner ("RFB 003.008").
	ServerVersion string
	// SecurityTypes lists the authentication types the server offered, in the
	// order it offered them.
	SecurityTypes []byte
	// OK is true when GuacWin's own client can use one of those types.
	OK bool
	// Verdict is one Japanese sentence for the page.
	Verdict string
	// Detail carries the evidence the verdict is based on.
	Detail string
	// Err is the failure, when the check could not complete.
	Err error
}

// SecurityTypeName names the RFB authentication types Guacamole's VNC client
// (libvncclient) knows about. Unknown numbers are printed as numbers.
func SecurityTypeName(t byte) string {
	switch t {
	case 0:
		return "無効 (0)"
	case 1:
		return "認証なし (1)"
	case 2:
		return "VNC パスワード / VncAuth (2)"
	case 5:
		return "RealVNC RSA-AES / RA2 (5)"
	case 6:
		return "RealVNC RSA-AES / RA2ne (6)"
	case 16:
		return "TightVNC (16)"
	case 18:
		return "TLS / AnonTLS (18)"
	case 19:
		return "VeNCrypt (19)"
	case 30:
		return "Apple Remote Desktop (30)"
	default:
		return fmt.Sprintf("不明な方式 (%d)", t)
	}
}

// supportedByGuacWin reports whether libguac-client-vnc / libvncclient 0.9.15,
// which is what the GuacWin appliance ships, can complete this authentication
// without further conditions.
//
// Supported: None, VncAuth, TightVNC's type 16, Apple Remote Desktop's type 30.
// TLS based types (AnonTLS 18, VeNCrypt 19) are built into the client but are
// reported separately: the appliance verifies the server certificate against
// the system trust store, and practically every VNC server uses a self-signed
// one, so a TLS-only server usually fails with "Unable to connect to VNC
// server." Not supported at all: RealVNC's own RSA-AES (5/6) and UltraVNC's
// MS-Logon II, both server-specific extensions libvncclient does not implement.
func supportedByGuacWin(t byte) bool {
	switch t {
	case 1, 2, 16, 30:
		return true
	}
	return false
}

// tlsSecurityType reports the TLS based types, which need a certificate the
// appliance trusts.
func tlsSecurityType(t byte) bool { return t == 18 || t == 19 }

// VNC checks host:port as a VNC/RFB server.
//
// The exchange stops before authentication, so no password is sent and the
// server's log does not record a failed login.
func VNC(host string, port int, timeout time.Duration) Report {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	rep := Report{}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		rep.Err = err
		rep.Verdict = "接続先に届きません (" + addr + ")。サーバーが起動しているか、ポート番号とファイアウォールを確認してください。"
		if isLocalHost(host) {
			rep.Verdict += " 127.0.0.1 / localhost は guacd の仮想マシン自身を指すため、この PC のサーバーには 10.0.2.2 を指定します。"
		}
		return rep
	}
	defer conn.Close()
	rep.Dialed = true
	_ = conn.SetDeadline(time.Now().Add(timeout))

	version := make([]byte, 12)
	if _, err := io.ReadFull(conn, version); err != nil {
		rep.Err = err
		rep.Verdict = "接続はできましたが、VNC サーバーが応答しません (別のプログラムがポートを使用している可能性があります)。"
		return rep
	}
	rep.ServerVersion = strings.TrimRight(string(version), "\x00\r\n ")
	if !strings.HasPrefix(rep.ServerVersion, "RFB ") {
		rep.Verdict = fmt.Sprintf("ポート %d は VNC ではありません (応答: %q)。", port, truncate(rep.ServerVersion, 40))
		rep.Err = fmt.Errorf("RFB ではない応答: %q", rep.ServerVersion)
		return rep
	}

	// Answer with 3.8 so a modern server sends a security type list. RFB 3.3
	// servers (very old) answer with a single 4-byte type instead.
	if _, err := conn.Write([]byte("RFB 003.008\n")); err != nil {
		rep.Err = err
		rep.Verdict = "VNC サーバーに応答を返せませんでした。"
		return rep
	}

	if strings.HasPrefix(rep.ServerVersion, "RFB 003.003") {
		var t uint32
		if err := binary.Read(conn, binary.BigEndian, &t); err != nil {
			rep.Err = err
			rep.Verdict = "VNC サーバーが認証方式を返しませんでした (RFB 3.3)。"
			return rep
		}
		rep.SecurityTypes = []byte{byte(t)}
	} else {
		var count [1]byte
		if _, err := io.ReadFull(conn, count[:]); err != nil {
			rep.Err = err
			rep.Verdict = "VNC サーバーが認証方式を返しませんでした。"
			return rep
		}
		if count[0] == 0 {
			var reason uint32
			_ = binary.Read(conn, binary.BigEndian, &reason)
			text := make([]byte, 128)
			n, _ := conn.Read(text)
			rep.Verdict = "VNC サーバーが接続を拒否しました: " + truncate(string(text[:n]), 120)
			rep.Err = fmt.Errorf("security types 0 (reason %d)", reason)
			return rep
		}
		types := make([]byte, count[0])
		if _, err := io.ReadFull(conn, types); err != nil {
			rep.Err = err
			rep.Verdict = "VNC サーバーが認証方式の一覧を返しませんでした。"
			return rep
		}
		rep.SecurityTypes = types
	}

	names := make([]string, 0, len(rep.SecurityTypes))
	supported := make([]string, 0, len(rep.SecurityTypes))
	tlsOnly := make([]string, 0, len(rep.SecurityTypes))
	for _, t := range rep.SecurityTypes {
		names = append(names, SecurityTypeName(t))
		if supportedByGuacWin(t) {
			supported = append(supported, SecurityTypeName(t))
		} else if tlsSecurityType(t) {
			tlsOnly = append(tlsOnly, SecurityTypeName(t))
		}
	}
	rep.Detail = "サーバーが提示した認証方式: " + strings.Join(names, " / ")
	if len(supported) == 0 && len(tlsOnly) > 0 {
		rep.Verdict = "たぶん接続できません。" + rep.Detail + "。TLS (VeNCrypt) のみのサーバーで、GuacWin は証明書を検証するため、自己署名証明書だと接続時に失敗します。" +
			" サーバー側で「VNC パスワード (VncAuth)」も有効にしてください。"
		return rep
	}
	if len(supported) > 0 {
		rep.OK = true
		rep.Verdict = "接続できます。" + rep.Detail + "。このうち GuacWin が使うのは " + supported[0] + " です。"
		if len(supported) > 1 {
			rep.Verdict += " (パスワードが合わない場合は「VNC パスワードが違います」で切断されます)"
		}
		return rep
	}
	rep.Verdict = "接続できません。" + rep.Detail + "。いずれも GuacWin (Guacamole の VNC クライアント) が対応していない方式です。"
	if onlyRealVNC(rep.SecurityTypes) {
		rep.Verdict += " RealVNC の「暗号化 (RSA-AES)」が有効になっています。RealVNC の設定で認証を「VNC パスワード」に変えるか、TightVNC / UltraVNC (VNC パスワード方式) をお使いください。"
	}
	if onlyVeNCrypt(rep.SecurityTypes) && !hasTLS(rep.SecurityTypes) {
		rep.Verdict += " VeNCrypt のみのサーバーです。VeNCrypt は対応していますが、証明書が自己署名だと接続できません。"
	}
	return rep
}

func onlyRealVNC(types []byte) bool {
	if len(types) == 0 {
		return false
	}
	for _, t := range types {
		if t != 5 && t != 6 {
			return false
		}
	}
	return true
}

func onlyVeNCrypt(types []byte) bool {
	return len(types) == 1 && types[0] == 19
}

func hasTLS(types []byte) bool {
	for _, t := range types {
		if t == 18 {
			return true
		}
	}
	return false
}

func isLocalHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "127.0.0.1", "localhost", "::1", "0.0.0.0":
		return true
	}
	return false
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// TCP checks only that host:port accepts a connection. It is what the RDP and
// SSH connections get, where a protocol-level check would need credentials.
func TCP(host string, port int, timeout time.Duration) Report {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		rep := Report{Err: err}
		rep.Verdict = "接続先に届きません (" + addr + ")。サーバーが起動しているか、ポート番号とファイアウォールを確認してください。"
		if isLocalHost(host) {
			rep.Verdict += " 127.0.0.1 / localhost は guacd の仮想マシン自身を指すため、この PC のサーバーには 10.0.2.2 を指定します。"
		}
		return rep
	}
	conn.Close()
	return Report{Dialed: true, OK: true, Verdict: "接続先に届きます (" + addr + ")。"}
}
