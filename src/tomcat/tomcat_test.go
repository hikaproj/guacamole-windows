package tomcat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guacwin/src/config"
)

// A JRE whose bin\java.exe is there but lib\jvm.cfg is not is exactly what a
// half finished extraction leaves behind; the JVM reports
// "could not open ...\lib\jvm.cfg" and Tomcat exits at once.
func writeFakeJRE(t *testing.T, withJvmCfg bool, runnable bool) string {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	java := filepath.Join(home, "bin", "java.exe")
	body := []byte("not a real binary")
	if runnable {
		body = []byte("#!/bin/sh\nexit 0\n")
	}
	if err := os.WriteFile(java, body, 0o755); err != nil {
		t.Fatal(err)
	}
	if withJvmCfg {
		if err := os.MkdirAll(filepath.Join(home, "lib"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "lib", "jvm.cfg"), []byte("-client KNOWN\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return java
}

func TestCheckJavaReportsMissingJvmCfg(t *testing.T) {
	java := writeFakeJRE(t, false, true)
	err := CheckJava(java)
	if err == nil {
		t.Fatal("lib\\jvm.cfg がない JRE を受け入れてはいけません")
	}
	if !strings.Contains(err.Error(), "jvm.cfg") || !strings.Contains(err.Error(), "fetch-runtime.ps1") {
		t.Fatalf("原因と対処を書くべきです: %v", err)
	}
}

func TestCheckJavaReportsMissingJavaExe(t *testing.T) {
	err := CheckJava(filepath.Join(t.TempDir(), "jre", "bin", "java.exe"))
	if err == nil || !strings.Contains(err.Error(), "見つかりません") {
		t.Fatalf("存在しない java.exe を報告すべきです: %v", err)
	}
}

func TestCheckJavaReportsBrokenJRE(t *testing.T) {
	java := writeFakeJRE(t, true, false)
	err := CheckJava(java)
	if err == nil {
		t.Fatal("起動できない JRE を受け入れてはいけません")
	}
	if !strings.Contains(err.Error(), "実行できません") {
		t.Fatalf("実行できないことを報告すべきです: %v", err)
	}
}

func TestCheckJavaAcceptsAWorkingJRE(t *testing.T) {
	java := writeFakeJRE(t, true, true)
	if err := CheckJava(java); err != nil {
		t.Fatalf("動く JRE を受け入れるべきです: %v", err)
	}
}

func TestReadyRequiresJvmCfg(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	for _, p := range []string{
		filepath.Join(root, "runtime", "tomcat", "bin", "bootstrap.jar"),
		filepath.Join(root, "runtime", "tomcat", "webapps", "guacamole.war"),
		filepath.Join(root, "runtime", "jre", "bin", "java.exe"),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if Ready(cfg) {
		t.Fatal("lib\\jvm.cfg がない実行環境を準備完了にしてはいけません")
	}
	if err := os.MkdirAll(filepath.Join(root, "runtime", "jre", "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "runtime", "jre", "lib", "jvm.cfg"), []byte("-client KNOWN\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !Ready(cfg) {
		t.Fatal("必要なファイルが揃った実行環境を準備完了にすべきです")
	}
}
