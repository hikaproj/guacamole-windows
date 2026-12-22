package supervisor

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"guacwin/src/platform"
)

// startSleep launches a short lived helper process.
func startSleep(t *testing.T, seconds string) *platform.Process {
	t.Helper()
	path, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep が見つかりません")
	}
	p, err := platform.Start("test", "", nil, io.Discard, io.Discard, path, seconds)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func freePort(t *testing.T) (string, net.Listener) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln.Addr().String(), ln
}

func TestWaitTCPProcessSucceedsForAListeningProcess(t *testing.T) {
	addr, ln := freePort(t)
	defer ln.Close()
	p := startSleep(t, "10")
	defer p.Stop(2 * time.Second)
	if err := waitTCPProcess(addr, 3*time.Second, p); err != nil {
		t.Fatalf("待ち受けているのに失敗しました: %v", err)
	}
}

// A leftover process that holds the port must not be mistaken for our own one.
// This is the 1.0.4 bug: the old QEMU answered on 34822, the new one had already
// exited, and the console still reported "guacd が応答しました".
func TestWaitTCPProcessRejectsAPortHeldByAnotherProcess(t *testing.T) {
	addr, ln := freePort(t)
	defer ln.Close()
	p := startSleep(t, "0.05")
	p.Wait(5 * time.Second)
	started := time.Now()
	err := waitTCPProcess(addr, 5*time.Second, p)
	if !errors.Is(err, errProcessExited) {
		t.Fatalf("別プロセスが待ち受けている場合は errProcessExited を返すべきです: %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("待機せずに失敗すべきです: %v", elapsed)
	}
}

func TestWaitTCPProcessReportsTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	p := startSleep(t, "10")
	defer p.Stop(2 * time.Second)
	err = waitTCPProcess(addr, 700*time.Millisecond, p)
	if err == nil || !strings.Contains(err.Error(), "応答がありません") {
		t.Fatalf("タイムアウトを報告すべきです: %v", err)
	}
}

func TestWaitHTTPProcessRejectsADeadProcess(t *testing.T) {
	addr, ln := freePort(t)
	defer ln.Close()
	p := startSleep(t, "0.05")
	p.Wait(5 * time.Second)
	err := waitHTTPProcess("http://"+addr+"/", 5*time.Second, p)
	if !errors.Is(err, errProcessExited) {
		t.Fatalf("終了したプロセスは即座に失敗すべきです: %v", err)
	}
}

func TestWaitPortsFreeDetectsAListener(t *testing.T) {
	addr, ln := freePort(t)
	defer ln.Close()
	var port int
	if _, err := fmt.Sscanf(addr[strings.LastIndex(addr, ":")+1:], "%d", &port); err != nil {
		t.Fatal(err)
	}
	if err := waitPortsFree([]int{port}, 300*time.Millisecond); err == nil {
		t.Fatal("使用中のポートを空きと判定しました")
	}
	ln.Close()
	if err := waitPortsFree([]int{port}, 2*time.Second); err != nil {
		t.Fatalf("解放後のポートを空きと判定すべきです: %v", err)
	}
}
