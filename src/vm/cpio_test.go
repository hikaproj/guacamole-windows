package vm

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"
)

// buildBaseInitrd creates a tiny gzip compressed cpio archive with one file and a
// TRAILER, mirroring the structure of Alpine's initramfs-virt.
func buildBaseInitrd(t *testing.T) []byte {
	t.Helper()
	var raw bytes.Buffer
	if err := writeCPIO(&raw, []cpioEntry{
		{Name: "bin/busybox", Mode: 0o100755, Data: []byte("fake busybox")},
		{Name: "etc/passwd", Mode: 0o100644, Data: []byte("root:x:0:0:root:/root:/bin/sh\n")},
	}); err != nil {
		t.Fatalf("writeCPIO: %v", err)
	}
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := zw.Write(raw.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestMergeInitrdAppendsEntries(t *testing.T) {
	base := buildBaseInitrd(t)
	merged, err := MergeInitrd(base, []cpioEntry{
		{Name: "init", Mode: 0o100755, Data: []byte("#!/bin/sh\nexec /bin/busybox sh\n")},
		{Name: "etc/apk/repositories", Mode: 0o100644, Data: []byte("https://example.invalid/main\n")},
	})
	if err != nil {
		t.Fatalf("MergeInitrd: %v", err)
	}
	if len(merged) < len(base)/2 {
		t.Fatalf("merged initrd looks truncated (%d bytes)", len(merged))
	}

	zr, err := gzip.NewReader(bytes.NewReader(merged))
	if err != nil {
		t.Fatalf("merged output is not gzip: %v", err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "bin/busybox") || !strings.Contains(text, "etc/passwd") {
		t.Fatal("original entries were lost")
	}
	if !strings.Contains(text, "init\x00") || !strings.Contains(text, "etc/apk/repositories") {
		t.Fatal("new entries are missing")
	}
	if count := strings.Count(text, "TRAILER!!!"); count != 1 {
		t.Fatalf("expected exactly one trailer, found %d", count)
	}
	// The new /init must appear after the original archive content.
	if strings.Index(text, "etc/passwd") > strings.Index(text, "etc/apk/repositories") {
		t.Fatal("entries were appended out of order")
	}
}

func TestMergeInitrdRecordAlignment(t *testing.T) {
	var buf bytes.Buffer
	if err := writeCPIO(&buf, []cpioEntry{
		{Name: "a", Mode: 0o100644, Data: []byte("x")},
		{Name: "bb", Mode: 0o100644, Data: []byte("yyy")},
	}); err != nil {
		t.Fatal(err)
	}
	if buf.Len()%4 != 0 {
		t.Fatalf("cpio archive length %d is not 4 byte aligned", buf.Len())
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte(cpioMagic)) {
		t.Fatal("archive must start with the newc magic")
	}
	if !bytes.HasSuffix(bytes.TrimRight(buf.Bytes(), "\x00"), []byte("TRAILER!!!")) {
		t.Fatal("archive must end with a trailer record")
	}
}

func TestTruncateTrailerRejectsGarbage(t *testing.T) {
	if _, err := truncateTrailer([]byte("this is not a cpio archive at all")); err == nil {
		t.Fatal("garbage input must be rejected")
	}
}

func TestAccelArgs(t *testing.T) {
	if got := AccelArgs("whpx"); len(got) != 2 || got[1] != "whpx,kernel-irqchip=on" {
		t.Fatalf("whpx args = %v", got)
	}
	if got := AccelArgs("tcg"); len(got) != 2 || got[1] != "tcg,thread=multi,tb-size=32" {
		t.Fatalf("tcg args = %v", got)
	}
	if got := AccelArgs(""); got != nil {
		t.Fatalf("auto must not pass -accel: %v", got)
	}
}
