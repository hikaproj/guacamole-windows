// Package consoleclient talks to a running GuacWin management console.
//
// The Windows service, the tray and a second `guacwin console` all serve the
// same console UI. Only one of them may own the stack: the others ask the
// console that already answers on the loopback port what to show, and send
// their start/stop/restart requests to it instead of starting a second QEMU and
// a second Tomcat against the same ports.
package consoleclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Product is the value the console writes into its status document. A port that
// answers with something else belongs to another program.
const Product = "guacwin"

// TokenFile is the name of the file, inside the data directory, that holds the
// per-run form token of the console. The console writes it when it starts
// listening so a tray started later can send requests to it.
const TokenFile = "console.token"

// Info is the part of /api/status that the app needs to decide whether it can
// attach to the console that already runs.
type Info struct {
	// Raw is the whole /api/status document, kept so `guacwin status --json`
	// prints exactly what the console serves instead of a reduced subset.
	Raw json.RawMessage `json:"-"`

	Product      string `json:"product"`
	Version      string `json:"version"`
	Service      bool   `json:"service"`
	State        string `json:"state"`
	Busy         string `json:"busy"`
	GuacamoleURL string `json:"guacamoleUrl"`
	ConsoleURL   string `json:"consoleUrl"`
	LastError    string `json:"lastError"`
	// The fields below describe the appliance network. They are what
	// `guacwin status` prints when a console already runs, so the command
	// shows the same address as the dashboard.
	NetworkMode  string      `json:"networkMode"`
	GuestAddress string      `json:"guestAddress"`
	SSHEndpoint  string      `json:"sshEndpoint"`
	GuacdAddr    string      `json:"guacdAddr"`
	Network      NetworkInfo `json:"network"`
}

// NetworkInfo is the appliance's own network report as /api/status carries it.
type NetworkInfo struct {
	Address   string   `json:"address"`
	Prefix    int      `json:"prefix"`
	Gateway   string   `json:"gateway"`
	DNS       []string `json:"dns"`
	Interface string   `json:"interface"`
	Mode      string   `json:"mode"`
	Source    string   `json:"source"`
	Updated   string   `json:"updated"`
	Error     string   `json:"error"`
}

// LiveAddress renders the observed address with its prefix length.
func (n NetworkInfo) LiveAddress() string {
	if n.Address == "" {
		return ""
	}
	if n.Prefix > 0 {
		return n.Address + "/" + strconv.Itoa(n.Prefix)
	}
	return n.Address
}

// ErrNotGuacWin means something listens on the address but it is not a GuacWin
// console.
var ErrNotGuacWin = errors.New("別のプログラムが同じポートを使用しています")

// Probe asks the console at addr for its status. A nil error means a GuacWin
// console answered.
func Probe(addr string, timeout time.Duration) (*Info, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get("http://" + addr + "/api/status")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("管理コンソールが HTTP %d を返しました", resp.StatusCode)
	}
	var info Info
	// Read the body once: the struct decodes the fields this package needs and
	// Raw keeps everything for the caller that prints it.
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	info.Raw = json.RawMessage(data)
	if info.Product != Product {
		return nil, ErrNotGuacWin
	}
	return &info, nil
}

// PortInUse reports whether something accepts a TCP connection on addr.
func PortInUse(addr string, timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = 700 * time.Millisecond
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// TokenPath returns the token file inside a data directory.
func TokenPath(dataDir string) string {
	return strings.TrimRight(dataDir, `/\`) + string(os.PathSeparator) + TokenFile
}

// ReadToken returns the token the running console wrote.
func ReadToken(dataDir string) (string, error) {
	data, err := os.ReadFile(TokenPath(dataDir))
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", errors.New("管理コンソールのトークンが空です")
	}
	return token, nil
}

// Action sends start, stop or restart to the console at addr.
func Action(addr, token, action string) error {
	body, err := json.Marshal(map[string]string{"action": action})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/api/action", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GuacWin-Token", token)
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&result)
	if resp.StatusCode != http.StatusOK || result.OK == false && result.Error != "" {
		if result.Error != "" {
			return errors.New(result.Error)
		}
		return fmt.Errorf("管理コンソールが HTTP %d を返しました", resp.StatusCode)
	}
	return nil
}
