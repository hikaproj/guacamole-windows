package logbus

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRingKeepsLastLines(t *testing.T) {
	b := New(3)
	for _, s := range []string{"a", "b", "c", "d"} {
		b.Add(s)
	}
	tail := b.Tail(10)
	if len(tail) != 3 {
		t.Fatalf("len = %d", len(tail))
	}
	if tail[0].Text != "b" || tail[2].Text != "d" {
		t.Fatalf("unexpected tail: %+v", tail)
	}
}

func TestAddSplitsLines(t *testing.T) {
	b := New(10)
	b.Add("one\r\ntwo\nthree")
	if got := len(b.Tail(10)); got != 3 {
		t.Fatalf("expected 3 lines, got %d", got)
	}
}

func TestWriterBuffersPartialLines(t *testing.T) {
	b := New(10)
	w := NewWriter(b, "qemu | ")
	if _, err := w.Write([]byte("partial")); err != nil {
		t.Fatal(err)
	}
	if len(b.Tail(10)) != 0 {
		t.Fatal("partial line must not be published yet")
	}
	if _, err := w.Write([]byte(" line\nnext\n")); err != nil {
		t.Fatal(err)
	}
	lines := b.Tail(10)
	if len(lines) != 2 || lines[0].Text != "qemu | partial line" || lines[1].Text != "qemu | next" {
		t.Fatalf("unexpected lines: %+v", lines)
	}
	w.Flush()
}

func TestSubscribeReceivesAndCancels(t *testing.T) {
	b := New(10)
	ch, cancel := b.Subscribe()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		b.Add("hello")
	}()

	select {
	case line := <-ch:
		if !strings.Contains(line.Text, "hello") {
			t.Fatalf("unexpected line %q", line.Text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for line")
	}
	wg.Wait()
	cancel()
	// Cancelling twice must not panic.
	cancel()

	// The channel is closed by cancel; reading reports closed.
	if _, ok := <-ch; ok {
		t.Fatal("channel should be closed after cancel")
	}
}

func TestSlowSubscriberDoesNotBlockProducer(t *testing.T) {
	b := New(10)
	_, cancel := b.Subscribe() // never read
	defer cancel()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			b.Add("x")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("producer blocked on a slow subscriber")
	}
}
