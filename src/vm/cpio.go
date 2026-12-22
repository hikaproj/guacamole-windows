package vm

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
)

// cpioMagic starts every "newc" (SVR4) cpio header, the only format the Linux
// initramfs unpacker needs to understand.
const cpioMagic = "070701"

// cpioEntry is one file in the initramfs.
type cpioEntry struct {
	Name string
	Mode uint32
	Data []byte
}

// writeCPIO serialises entries as a newc archive terminated by TRAILER!!!.
func writeCPIO(w io.Writer, entries []cpioEntry) error {
	ino := 1
	for _, e := range entries {
		if err := writeCPIORecord(w, e, ino); err != nil {
			return err
		}
		ino++
	}
	return writeCPIORecord(w, cpioEntry{Name: "TRAILER!!!", Mode: 0}, 0)
}

func writeCPIORecord(w io.Writer, e cpioEntry, ino int) error {
	mode := e.Mode
	if mode == 0 {
		mode = 0o100644
	}
	nlink := 1
	if e.Name == "TRAILER!!!" {
		nlink = 1
	}
	nameBytes := append([]byte(e.Name), 0)
	hdr := fmt.Sprintf("%s%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X",
		cpioMagic,
		ino,         // ino
		mode,        // mode
		0,           // uid
		0,           // gid
		nlink,       // nlink
		0,           // mtime
		len(e.Data), // filesize
		0,           // devmajor
		0,           // devminor
		0,           // rdevmajor
		0,           // rdevminor
		len(nameBytes),
		0, // check
	)
	if len(hdr) != 110 {
		return fmt.Errorf("cpio ヘッダの長さが不正です: %d", len(hdr))
	}
	if _, err := io.WriteString(w, hdr); err != nil {
		return err
	}
	if _, err := w.Write(nameBytes); err != nil {
		return err
	}
	// The 110 byte header is not 4 byte aligned by itself, so the padding after
	// the file name must account for it.
	if err := pad4(w, 110+len(nameBytes)); err != nil {
		return err
	}
	if _, err := w.Write(e.Data); err != nil {
		return err
	}
	return pad4(w, len(e.Data))
}

func pad4(w io.Writer, n int) error {
	if rem := n % 4; rem != 0 {
		_, err := w.Write(make([]byte, 4-rem))
		return err
	}
	return nil
}

// truncateTrailer removes the TRAILER!!! record from an unpacked cpio archive so
// that further entries can be appended.
func truncateTrailer(body []byte) ([]byte, error) {
	marker := []byte("TRAILER!!!")
	idx := bytes.LastIndex(body, marker)
	if idx < 110 {
		return nil, errors.New("initramfs の終端 (TRAILER!!!) が見つかりません")
	}
	start := idx - 110
	if string(body[start:start+6]) != cpioMagic {
		return nil, errors.New("initramfs の終端レコードが不正です")
	}
	return body[:start], nil
}

// MergeInitrd appends entries to a gzip compressed cpio initramfs and returns a
// new gzip stream. Linux accepts a single archive containing both the original
// Alpine files and the GuacWin additions, which keeps the appliance to one file.
func MergeInitrd(baseGz []byte, entries []cpioEntry) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(baseGz))
	if err != nil {
		return nil, fmt.Errorf("initramfs を展開できません: %w", err)
	}
	zr.Multistream(true)
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("initramfs を読み取れません: %w", err)
	}
	body, err := truncateTrailer(raw)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.Grow(len(raw) + 64*1024)
	buf.Write(body)
	if err := writeCPIO(&buf, entries); err != nil {
		return nil, err
	}

	var out bytes.Buffer
	zw, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(buf.Bytes()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
