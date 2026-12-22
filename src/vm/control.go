package vm

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"guacwin/src/config"
)

// Control is the host side of the appliance control channel.
//
// The guest opens /dev/ttyS1 (QEMU serial1) and answers one line per request:
//
//	RESULT ok <text>      the command succeeded
//	RESULT fail <text>    the command reached the guest but failed
//	ERR <text>            the request was rejected (bad token, unknown verb)
//
// NET answers with a NET-BEGIN ... NET-END block instead. Everything travels over
// QEMU's serial chardev, so the channel keeps working when the guest network is
// broken, which is exactly when the console needs it.
const (
	controlDialTimeout = 3 * time.Second
)

// ControlError is returned when the guest refused or failed a command.
type ControlError struct{ Message string }

func (e ControlError) Error() string { return e.Message }

// ControlClient talks to one appliance control channel.
type ControlClient struct {
	conn  net.Conn
	br    *bufio.Reader
	token string
}

// DialControl connects to the appliance control channel. The token is the one
// the supervisor passed to QEMU on the kernel command line.
func DialControl(cfg *config.Config, token string, timeout time.Duration) (*ControlClient, error) {
	if timeout <= 0 {
		timeout = controlDialTimeout
	}
	conn, err := net.DialTimeout("tcp", ControlAddress(cfg), timeout)
	if err != nil {
		return nil, fmt.Errorf("アプライアンスの制御チャネルに接続できません: %w", err)
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	return &ControlClient{conn: conn, br: bufio.NewReader(conn), token: token}, nil
}

// Close closes the channel.
func (c *ControlClient) Close() error { return c.conn.Close() }

func (c *ControlClient) line(timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	line, err := c.br.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// Result sends one request and returns the guest's RESULT/ERR line.
func (c *ControlClient) Result(command string, timeout time.Duration) (string, error) {
	payload := command
	if c.token != "" {
		payload = c.token + " " + command
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(timeout))
	if _, err := c.conn.Write([]byte(payload + "\n")); err != nil {
		return "", fmt.Errorf("制御チャネルへ送信できません: %w", err)
	}
	// The guest may print progress lines before the answer (for example while it
	// installs dropbear for the temporary SSH). Only RESULT/ERR ends a request.
	for i := 0; i < 40; i++ {
		line, err := c.line(timeout)
		if err != nil {
			return "", fmt.Errorf("制御チャネルの応答がありません: %w", err)
		}
		switch {
		case strings.HasPrefix(line, "RESULT ok"):
			return strings.TrimSpace(strings.TrimPrefix(line, "RESULT ok")), nil
		case strings.HasPrefix(line, "RESULT fail"):
			return "", ControlError{Message: strings.TrimSpace(strings.TrimPrefix(line, "RESULT fail"))}
		case strings.HasPrefix(line, "ERR"):
			return "", ControlError{Message: strings.TrimSpace(strings.TrimPrefix(line, "ERR"))}
		}
	}
	return "", fmt.Errorf("制御チャネルの応答が想定と異なります")
}

// Block sends one request and collects the NET-BEGIN ... NET-END report.
func (c *ControlClient) Block(command string, timeout time.Duration) (string, error) {
	payload := command
	if c.token != "" {
		payload = c.token + " " + command
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(timeout))
	if _, err := c.conn.Write([]byte(payload + "\n")); err != nil {
		return "", fmt.Errorf("制御チャネルへ送信できません: %w", err)
	}
	var lines []string
	for {
		if len(lines) > 2000 {
			// A report is a dozen lines. A guest that keeps talking must not
			// keep this loop (and the console request behind it) going.
			return strings.Join(lines, "\n"), fmt.Errorf("制御チャネルの応答が長すぎます (2000 行を超えました)")
		}
		line, err := c.line(timeout)
		if err != nil {
			return strings.Join(lines, "\n"), fmt.Errorf("制御チャネルの応答が途中で途切れました: %w", err)
		}
		if line == "NET-BEGIN" {
			continue
		}
		if line == "NET-END" {
			break
		}
		if strings.HasPrefix(line, "ERR") {
			return strings.Join(lines, "\n"), ControlError{Message: strings.TrimSpace(strings.TrimPrefix(line, "ERR"))}
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

// Ping checks that the guest control channel answers and returns its identity.
func (c *ControlClient) Ping(ctx context.Context) (string, error) {
	deadline, ok := ctx.Deadline()
	timeout := 5 * time.Second
	if ok {
		timeout = time.Until(deadline)
	}
	return c.Result("PING", timeout)
}
