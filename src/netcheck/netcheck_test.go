package netcheck

import (
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeVNC answers a VNC handshake the way a real server does: the version
// banner, then the security types, without ever asking for a password.
func fakeVNC(t *testing.T, version string, types []byte) (host string, port int, done func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				io.WriteString(c, "RFB 003.008\n")
				buf := make([]byte, 12)
				if _, err := io.ReadFull(c, buf); err != nil {
					return
				}
				if types == nil {
					c.Write([]byte{0})
					binary.Write(c, binary.BigEndian, uint32(1))
					io.WriteString(c, "too many security failures")
					return
				}
				c.Write([]byte{byte(len(types))})
				c.Write(types)
				// Keep the connection open a moment so the client can read.
				time.Sleep(50 * time.Millisecond)
			}(conn)
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port, func() { ln.Close() }
}

func TestVNCAcceptsVncAuth(t *testing.T) {
	host, port, done := fakeVNC(t, "RFB 003.008", []byte{19, 2, 1})
	defer done()
	rep := VNC(host, port, 2*time.Second)
	if !rep.OK {
		t.Fatalf("expected OK: %+v", rep)
	}
	if !strings.Contains(rep.Detail, "VncAuth") {
		t.Errorf("detail should name the types: %s", rep.Detail)
	}
	if !strings.Contains(rep.Verdict, "接続できます") {
		t.Errorf("verdict: %s", rep.Verdict)
	}
}

func TestVNCRealVNCOnlyIsRejected(t *testing.T) {
	host, port, done := fakeVNC(t, "RFB 003.008", []byte{5, 6})
	defer done()
	rep := VNC(host, port, 2*time.Second)
	if rep.OK {
		t.Fatalf("RA2 must not be reported as usable: %+v", rep)
	}
	if !strings.Contains(rep.Verdict, "RealVNC") {
		t.Errorf("verdict should explain RealVNC: %s", rep.Verdict)
	}
}

func TestVNCNoAuth(t *testing.T) {
	host, port, done := fakeVNC(t, "RFB 003.008", []byte{1})
	defer done()
	if rep := VNC(host, port, 2*time.Second); !rep.OK {
		t.Errorf("no-auth server should be usable: %+v", rep)
	}
}

func TestVNCRefusedConnection(t *testing.T) {
	host, port, done := fakeVNC(t, "RFB 003.008", nil)
	defer done()
	rep := VNC(host, port, 2*time.Second)
	if rep.OK {
		t.Fatal("a server that refuses must not be OK")
	}
	if !strings.Contains(rep.Verdict, "拒否") {
		t.Errorf("verdict: %s", rep.Verdict)
	}
}

func TestVNCClosedPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	rep := VNC("127.0.0.1", port, 1*time.Second)
	if rep.Dialed || rep.OK {
		t.Fatalf("closed port reported as reachable: %+v", rep)
	}
	if !strings.Contains(rep.Verdict, "届きません") {
		t.Errorf("verdict: %s", rep.Verdict)
	}
	if !strings.Contains(rep.Verdict, "10.0.2.2") {
		t.Errorf("localhost should mention the appliance rule: %s", rep.Verdict)
	}
}

func TestVNCNotAVNCServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		io.WriteString(conn, "HTTP/1.1 400 Bad Request\r\n\r\n")
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	rep := VNC("127.0.0.1", port, 2*time.Second)
	if rep.OK {
		t.Fatal("an HTTP server must not be reported as VNC")
	}
	if !strings.Contains(rep.Verdict, "VNC ではありません") {
		t.Errorf("verdict: %s", rep.Verdict)
	}
}

func TestSecurityTypeNames(t *testing.T) {
	cases := map[byte]string{1: "認証なし", 2: "VncAuth", 5: "RA2", 19: "VeNCrypt", 200: "不明"}
	for code, want := range cases {
		got := SecurityTypeName(code)
		if !strings.Contains(got, want) {
			t.Errorf("SecurityTypeName(%d) = %q, want it to contain %q", code, got, want)
		}
	}
	for _, code := range []byte{1, 2, 16, 30} {
		if !supportedByGuacWin(code) {
			t.Errorf("type %d should be supported", code)
		}
	}
	for _, code := range []byte{5, 6, 99} {
		if supportedByGuacWin(code) {
			t.Errorf("type %d must not be reported as supported", code)
		}
	}
	for _, code := range []byte{18, 19} {
		if supportedByGuacWin(code) {
			t.Errorf("TLS type %d must be reported as conditional, not plain supported", code)
		}
		if !tlsSecurityType(code) {
			t.Errorf("type %d should be a TLS type", code)
		}
	}
}

// TestVNCVeNCryptOnlyIsConditional pins the honest answer for a TLS-only server:
// the client speaks VeNCrypt but rejects the self-signed certificate such a
// server normally has, so "it will connect" would be a lie.
func TestVNCVeNCryptOnlyIsConditional(t *testing.T) {
	host, port, done := fakeVNC(t, "RFB 003.008", []byte{19})
	defer done()
	rep := VNC(host, port, 2*time.Second)
	if rep.OK {
		t.Fatalf("VeNCrypt-only must not be reported as a plain success: %+v", rep)
	}
	if !strings.Contains(rep.Verdict, "VeNCrypt") || !strings.Contains(rep.Verdict, "自己署名") {
		t.Errorf("verdict should explain the certificate problem: %s", rep.Verdict)
	}
}

func TestTCPReachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	port, _ := strconv.Atoi(strings.Split(ln.Addr().String(), ":")[1])
	if rep := TCP("127.0.0.1", port, time.Second); !rep.OK {
		t.Errorf("expected reachable: %+v", rep)
	}
}
