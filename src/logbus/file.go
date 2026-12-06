// Package logbus: durable mirror of the in-memory log.
//
// The console shows the ring buffer, but a Windows service has no console and
// nobody is looking at the page when it fails at boot. Mirroring every line to
// a file under logs\ makes a service that starts "only guacd and Tomcat" (or
// not at all) diagnosable after the fact.
package logbus

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// DefaultMaxBytes is the size after which the file is rotated once.
	DefaultMaxBytes = 4 << 20
)

// FileSink appends the bus lines to path, rotating to path.1 when the file
// grows past maxBytes. Close stops the mirror.
type FileSink struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	file     *os.File
	cancel   func()
	done     chan struct{}
}

// MirrorFile starts appending every line of bus to path. The returned sink is
// safe to Close more than once. An error means the file could not be opened;
// logging continues to work in memory.
func MirrorFile(bus *Bus, path string, maxBytes int64) (*FileSink, error) {
	if bus == nil {
		return nil, fmt.Errorf("ログバスがありません")
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	ch, cancel := bus.Subscribe()
	sink := &FileSink{path: path, maxBytes: maxBytes, file: f, cancel: cancel, done: make(chan struct{})}
	go sink.run(ch)
	return sink, nil
}

func (s *FileSink) run(ch <-chan Line) {
	defer close(s.done)
	for line := range ch {
		s.write(line)
	}
}

func (s *FileSink) write(line Line) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return
	}
	if st, err := s.file.Stat(); err == nil && st.Size() >= s.maxBytes {
		s.rotate()
	}
	text := line.Time.Format("2006-01-02 15:04:05") + " " + line.Text + "\r\n"
	_, _ = s.file.WriteString(text)
}

// rotate keeps one previous file: guacwin.log becomes guacwin.log.1.
func (s *FileSink) rotate() {
	_ = s.file.Close()
	_ = os.Remove(s.path + ".1")
	_ = os.Rename(s.path, s.path+".1")
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		s.file = nil
		return
	}
	s.file = f
}

// Close stops the mirror and closes the file.
func (s *FileSink) Close() {
	if s == nil {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
	}
	s.mu.Lock()
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	s.mu.Unlock()
}
