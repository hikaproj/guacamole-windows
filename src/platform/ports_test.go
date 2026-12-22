package platform

import "testing"

// A real row from `netstat -ano -p tcp` on Windows 11 (the orphan QEMU of the
// 1.0.4 report listened on 127.0.0.1:34822 as PID 8672).
const netstatSample = `
Active Connections

  Proto  Local Address          Foreign Address        State           PID
  TCP    0.0.0.0:135            0.0.0.0:0              LISTENING       1000
  TCP    127.0.0.1:34822        0.0.0.0:0              LISTENING       8672
  TCP    127.0.0.1:38080        0.0.0.0:0              LISTENING       39544
  TCP    127.0.0.1:51422        127.0.0.1:34822        ESTABLISHED     20000
  TCP    [::]:445               [::]:0                 LISTENING       4
  UDP    0.0.0.0:500            *:*                                    1234
`

func TestParseNetstatTCP(t *testing.T) {
	owners := ParseNetstatTCP(netstatSample)
	if len(owners) != 5 {
		t.Fatalf("TCP の行だけを読むべきです: %+v", owners)
	}
	byPort := map[int]TCPOwner{}
	for _, o := range owners {
		byPort[o.Port] = o
	}
	if o, ok := byPort[34822]; !ok || o.PID != 8672 {
		t.Fatalf("34822 の所有者を読み取れません: %+v", byPort[34822])
	}
	if o, ok := byPort[38080]; !ok || o.PID != 39544 {
		t.Fatalf("38080 の所有者を読み取れません: %+v", byPort[38080])
	}
	if o, ok := byPort[445]; !ok || o.PID != 4 {
		t.Fatalf("IPv6 の行を読み取れません: %+v", byPort[445])
	}
	if _, ok := byPort[500]; ok {
		t.Fatal("UDP の行を読んではいけません")
	}
}

func TestParseNetstatTCPIgnoresBrokenRows(t *testing.T) {
	owners := ParseNetstatTCP("  TCP    127.0.0.1:    0.0.0.0:0   LISTENING   x\n\n  TCP\n")
	if len(owners) != 0 {
		t.Fatalf("壊れた行は無視すべきです: %+v", owners)
	}
}

func TestParseTasklistCSV(t *testing.T) {
	out := "\"qemu-system-x86_64.exe\",\"8672\",\"Console\",\"1\",\"123,456 K\"\r\n" +
		"\"java.exe\",\"39544\",\"Services\",\"0\",\"45,678 K\"\r\n" +
		"\"System Idle Process\",\"0\",\"Services\",\"0\",\"8 K\"\r\n"
	procs := ParseTasklistCSV(out)
	if len(procs) != 2 {
		t.Fatalf("PID 0 の行は読み飛ばすべきです: %+v", procs)
	}
	if procs[0].Name != "qemu-system-x86_64.exe" || procs[0].PID != 8672 {
		t.Fatalf("unexpected first row: %+v", procs[0])
	}
	if procs[1].Name != "java.exe" || procs[1].PID != 39544 {
		t.Fatalf("unexpected second row: %+v", procs[1])
	}
}

func TestGuacWinImages(t *testing.T) {
	cases := []struct {
		name string
		path string
		want bool
	}{
		{"qemu-system-x86_64.exe", `C:\Program Files\GuacWin\runtime\qemu\qemu-system-x86_64.exe`, true},
		{"java.exe", `C:\Program Files\GuacWin\runtime\jre\bin\java.exe`, true},
		{"java.exe", "C:/GuacWin/runtime/jre/bin/java.exe", true},
		{"QEMU-SYSTEM-X86_64.EXE", `C:\Program Files\GuacWin\runtime\qemu\qemu-system-x86_64.exe`, true},
		{"java.exe", `C:\Program Files\Eclipse Adoptium\jdk-21\bin\java.exe`, false},
		{"qemu-system-x86_64.exe", `D:\vm\qemu\qemu-system-x86_64.exe`, false},
		{"notepad.exe", `C:\Windows\notepad.exe`, false},
		{"java.exe", "", false},
	}
	for _, c := range cases {
		if got := LooksLikeGuacWinProcess(c.name, c.path); got != c.want {
			t.Errorf("LooksLikeGuacWinProcess(%q, %q) = %v, want %v", c.name, c.path, got, c.want)
		}
	}
}

func TestParseExcludedPortRanges(t *testing.T) {
	out := `
Protocol tcp Port Exclusion Ranges

Start Port    End Port
----------    --------
      1024        1123
     34800       34850

* - Administered port exclusions.
`
	ranges := ParseExcludedPortRanges(out)
	if len(ranges) != 2 {
		t.Fatalf("2 つの範囲を読むべきです: %+v", ranges)
	}
	if !PortInRanges(34822, ranges) {
		t.Fatal("34822 は範囲内のはずです")
	}
	if PortInRanges(38080, ranges) {
		t.Fatal("38080 は範囲外のはずです")
	}
}

func TestProcessInfoString(t *testing.T) {
	p := ProcessInfo{PID: 8672, Name: "qemu-system-x86_64.exe", Path: `C:\Program Files\GuacWin\runtime\qemu\qemu-system-x86_64.exe`}
	want := `qemu-system-x86_64.exe (PID 8672, C:\Program Files\GuacWin\runtime\qemu\qemu-system-x86_64.exe)`
	if got := p.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := (ProcessInfo{}).String(); got != "不明なプロセス" {
		t.Fatalf("unexpected empty rendering: %q", got)
	}
}
