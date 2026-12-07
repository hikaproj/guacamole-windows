// Package platform isolates the few operating-system specific details GuacWin
// needs: starting a child process without flashing a console window, stopping a
// whole process tree, opening the default browser and answering "am I admin".
//
// All of it is implemented with the standard library only; there is no cgo and
// no third party dependency.
package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// Process wraps a supervised child process.
type Process struct {
	Name string
	cmd  *exec.Cmd
	pid  int

	mu   sync.Mutex
	err  error
	done chan struct{}
}

// Start launches exe in dir with the given environment. stdout and stderr may be
// the same writer. The returned process is already running.
func Start(name, dir string, env []string, stdout, stderr io.Writer, exe string, args ...string) (*Process, error) {
	cmd := exec.Command(exe, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if len(env) > 0 {
		cmd.Env = env
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.SysProcAttr = sysProcAttr()
	cmd.Stdin = nil

	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &Process{Name: name, cmd: cmd, pid: cmd.Process.Pid, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		p.err = err
		p.mu.Unlock()
		close(p.done)
	}()
	return p, nil
}

// PID is the operating system process id.
func (p *Process) PID() int { return p.pid }

// Done is closed once the process has exited.
func (p *Process) Done() <-chan struct{} { return p.done }

// Running reports whether the process is still alive.
func (p *Process) Running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// Err returns the exit error after Done is closed.
func (p *Process) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// ExitCode returns the exit status, or -1 when the process is still running.
func (p *Process) ExitCode() int {
	select {
	case <-p.done:
	default:
		return -1
	}
	if p.cmd.ProcessState == nil {
		return -1
	}
	return p.cmd.ProcessState.ExitCode()
}

// Wait blocks until the process exits or the timeout elapses. It reports whether
// the process exited in time.
func (p *Process) Wait(timeout time.Duration) bool {
	if timeout <= 0 {
		<-p.done
		return true
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-p.done:
		return true
	case <-t.C:
		return false
	}
}

// Stop asks the process tree to exit, escalating when it refuses. It always
// returns nil when the process is gone afterwards.
func (p *Process) Stop(grace time.Duration) error {
	if !p.Running() {
		return nil
	}
	if grace > 0 {
		_ = requestStop(p)
		if p.Wait(grace) {
			return nil
		}
	}
	return terminate(p)
}

// Kill stops the process tree immediately.
func (p *Process) Kill() error { return terminate(p) }

// ErrNotStarted is returned when a command line is empty.
var ErrNotStarted = errors.New("プロセスを開始できませんでした")

// DefaultRunTimeout bounds every helper command GuacWin runs (sc.exe, reg.exe,
// schtasks.exe, netsh.exe, taskkill.exe). A Windows helper can block for good:
// the Task Scheduler answers nothing while its service starts, a service in the
// middle of stopping holds sc.exe, and an antivirus filter can hold the pipe.
// The settings app called these while drawing its window, so one blocked helper
// froze the whole window and looked like a broken installation.
const DefaultRunTimeout = 15 * time.Second

// ErrCommandTimeout is wrapped by RunTimeout when the helper had to be stopped.
var ErrCommandTimeout = errors.New("ヘルパー コマンドが時間内に終わりませんでした")

// Run executes a short lived helper command and returns its combined output.
// It never blocks longer than DefaultRunTimeout.
func Run(exe string, args ...string) ([]byte, error) {
	return RunTimeout(DefaultRunTimeout, exe, args...)
}

// RunTimeout is Run with an explicit limit. A zero or negative timeout waits
// without a limit, which only a caller that is already bounded may ask for.
func RunTimeout(timeout time.Duration, exe string, args ...string) ([]byte, error) {
	ctx := context.Background()
	cancel := func() {}
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.SysProcAttr = sysProcAttr()
	// Do not let a grandchild that inherited the pipe keep Wait blocked after
	// the helper itself was stopped.
	cmd.WaitDelay = 3 * time.Second
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := buf.Bytes()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return out, fmt.Errorf("%w: %s (%s)", ErrCommandTimeout, filepath.Base(exe), timeout)
	}
	return out, err
}
