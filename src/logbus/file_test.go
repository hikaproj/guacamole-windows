package logbus

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMirrorFileWritesEveryLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs", "guacwin.log")
	bus := New(32)
	sink, err := MirrorFile(bus, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()

	bus.Add("[guacwin] 1 行目")
	bus.Add("2 行目")
	bus.Add("[guacwin] 3 行目")

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil && strings.Count(string(data), "\n") >= 3 {
			text := string(data)
			for _, want := range []string{"1 行目", "2 行目", "3 行目"} {
				if !strings.Contains(text, want) {
					t.Fatalf("log is missing %q:\n%s", want, text)
				}
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, _ := os.ReadFile(path)
	t.Fatalf("the mirrored log never received the lines: %q", data)
}

func TestMirrorFileRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "guacwin.log")
	bus := New(32)
	sink, err := MirrorFile(bus, path, 200)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()

	for i := 0; i < 8; i++ {
		bus.Add(strings.Repeat("x", 60))
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path + ".1"); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the log was never rotated")
}

func TestMirrorFileSurvivesClose(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "guacwin.log")
	bus := New(32)
	sink, err := MirrorFile(bus, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	sink.Close()
	sink.Close() // closing twice must not panic
	bus.Add("after close")
}
