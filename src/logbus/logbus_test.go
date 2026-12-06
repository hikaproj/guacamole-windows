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

func TestTailZeroMeansNoHistory(t *testing.T) {
	b := New(10)
	b.Add("one")
	b.Add("two")
	if got := b.Tail(0); len(got) != 0 {
		t.Fatalf("Tail(0) must return nothing, got %d lines", len(got))
	}
	if got := b.Tail(1); len(got) != 1 || got[0].Text != "two" {
		t.Fatalf("unexpected Tail(1): %+v", got)
	}
}

func TestSeqRisesAndSinceReplaysTheGap(t *testing.T) {
	b := New(4)
	for _, s := range []string{"a", "b", "c", "d", "e"} {
		b.Add(s)
	}
	tail := b.Tail(5)
	if len(tail) != 4 {
		t.Fatalf("len = %d", len(tail))
	}
	for i := 1; i < len(tail); i++ {
		if tail[i].Seq != tail[i-1].Seq+1 {
			t.Fatalf("sequence numbers must rise by one: %+v", tail)
		}
	}
	if b.LastSeq() != tail[len(tail)-1].Seq {
		t.Fatalf("LastSeq = %d, newest line = %d", b.LastSeq(), tail[len(tail)-1].Seq)
	}
	// A client that saw the line before "d" gets d and e, nothing else.
	got := b.Since(tail[0].Seq)
	if len(got) != 3 || got[0].Text != "c" || got[2].Text != "e" {
		t.Fatalf("unexpected Since: %+v", got)
	}
	if got := b.Since(b.LastSeq()); len(got) != 0 {
		t.Fatalf("Since(newest) must be empty, got %d lines", len(got))
	}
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
