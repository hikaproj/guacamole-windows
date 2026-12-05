// Package logbus is a small in-memory ring buffer with live subscribers.
//
// Every line written by the supervised processes (QEMU serial console, Tomcat
// stdout/stderr) and by GuacWin itself lands here. The management console shows
// the tail and streams new lines to the browser over Server-Sent Events.
package logbus

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultCapacity is how many lines are kept in memory.
	DefaultCapacity = 2000
	// defaultSubscriberBuffer is the per-subscriber channel buffer. A slow
	// browser drops lines instead of blocking the process output.
	defaultSubscriberBuffer = 256
)

// Line is one buffered log record.
type Line struct {
	Time time.Time `json:"time"`
	Text string    `json:"text"`
}

// Bus is safe for concurrent use.
type Bus struct {
	mu   sync.Mutex
	cap  int
	ring []Line
	subs map[chan Line]struct{}
	now  func() time.Time
}

// New creates a bus that keeps the last capacity lines.
func New(capacity int) *Bus {
	if capacity <= 0 {
		capacity = DefaultCapacity
	}
	return &Bus{
		cap:  capacity,
		ring: make([]Line, 0, capacity),
		subs: make(map[chan Line]struct{}),
		now:  time.Now,
	}
}

// Default is the process wide bus.
var Default = New(DefaultCapacity)

// Add appends one line. Multi-line payloads are split so that SSE clients never
// have to deal with embedded newlines.
func (b *Bus) Add(text string) {
	text = strings.TrimRight(text, "\r\n")
	for _, part := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		b.append(part)
	}
}

// Addf is a formatted Add.
func (b *Bus) Addf(format string, args ...any) {
	b.Add(fmt.Sprintf(format, args...))
}

func (b *Bus) append(text string) {
	line := Line{Time: b.now(), Text: text}
	b.mu.Lock()
	if len(b.ring) == b.cap {
		copy(b.ring, b.ring[1:])
		b.ring[len(b.ring)-1] = line
	} else {
		b.ring = append(b.ring, line)
	}
	subs := make([]chan Line, 0, len(b.subs))
	for ch := range b.subs {
		subs = append(subs, ch)
	}
	b.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- line:
		default: // subscriber is behind; drop rather than stall the producer
		}
	}
}

// Tail returns at most n of the most recent lines.
func (b *Bus) Tail(n int) []Line {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n <= 0 || n > len(b.ring) {
		n = len(b.ring)
	}
	out := make([]Line, n)
	copy(out, b.ring[len(b.ring)-n:])
	return out
}

// Len reports how many lines are buffered.
func (b *Bus) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.ring)
}

// Subscribe returns a channel of new lines and a cancel function. The cancel
// function must be called exactly once; closing an already closed channel would
// panic, so it is guarded.
func (b *Bus) Subscribe() (<-chan Line, func()) {
	ch := make(chan Line, defaultSubscriberBuffer)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, ch)
			b.mu.Unlock()
			close(ch)
		})
	}
	return ch, cancel
}

// Writer returns an io.Writer that appends every completed line with a prefix.
type Writer struct {
	Bus    *Bus
	Prefix string
	mu     sync.Mutex
	buf    strings.Builder
}

// NewWriter creates a line buffering writer.
func NewWriter(bus *Bus, prefix string) *Writer {
	return &Writer{Bus: bus, Prefix: prefix}
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range string(p) {
		if c == '\n' {
			w.Bus.Add(w.Prefix + w.buf.String())
			w.buf.Reset()
			continue
		}
		if c == '\r' {
			continue
		}
		w.buf.WriteRune(c)
	}
	// Avoid unbounded growth when a process writes a partial line forever.
	if w.buf.Len() > 8192 {
		w.Bus.Add(w.Prefix + w.buf.String())
		w.buf.Reset()
	}
	return len(p), nil
}

// Flush emits whatever is left in the line buffer.
func (w *Writer) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.buf.Len() > 0 {
		w.Bus.Add(w.Prefix + w.buf.String())
		w.buf.Reset()
	}
}
