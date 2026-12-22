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

func TestJVMMemoryArgsSmallHeapUsesSerialGC(t *testing.T) {
	got := strings.Join(jvmMemoryArgs(384), " ")
	for _, want := range []string{"-Xms32m", "-Xmx384m", "-XX:+UseSerialGC"} {
		if !strings.Contains(got, want) {
			t.Fatalf("384 MB heap args %q missing %q", got, want)
		}
	}
	if strings.Contains(got, "UseG1GC") {
		t.Fatalf("small heap must not switch to G1: %s", got)
	}
}

func TestJVMMemoryArgsBoundaryAndLargeHeap(t *testing.T) {
	if got := strings.Join(jvmMemoryArgs(512), " "); !strings.Contains(got, "-XX:+UseSerialGC") {
		t.Fatalf("512 MB heap should keep SerialGC: %s", got)
	}
	got := strings.Join(jvmMemoryArgs(1024), " ")
	for _, want := range []string{"-Xms32m", "-Xmx1024m", "-XX:+UseG1GC", "-XX:G1PeriodicGCInterval=30000"} {
		if !strings.Contains(got, want) {
			t.Fatalf("1024 MB heap args %q missing %q", got, want)
		}
	}
	if strings.Contains(got, "UseSerialGC") {
		t.Fatalf("large heap must not force SerialGC: %s", got)
	}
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

const minimalWebXML = `<?xml version="1.0" encoding="UTF-8"?>
<web-app xmlns="http://xmlns.jcp.org/xml/ns/javaee"
         xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
         xsi:schemaLocation="http://xmlns.jcp.org/xml/ns/javaee https://xmlns.jcp.org/xml/ns/javaee/web-app_4_0.xsd"
         version="4.0">
  <!-- Tomcat の既定 web.xml を小さくしたもの -->
  <servlet>
    <servlet-name>default</servlet-name>
    <servlet-class>org.apache.catalina.servlets.DefaultServlet</servlet-class>
  </servlet>
  <servlet-mapping><servlet-name>default</servlet-name><url-pattern>/</url-pattern></servlet-mapping>
  <welcome-file-list><welcome-file>index.html</welcome-file></welcome-file-list>
</web-app>
`

func TestEnsureMimeMappingsAddsTextCSSAndJavaScript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "web.xml")
	if err := os.WriteFile(path, []byte(minimalWebXML), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := ensureMimeMappings(path)
	if err != nil || !changed {
		t.Fatalf("first call: changed=%v err=%v", changed, err)
	}
	if err := CheckMimeMappings(path); err != nil {
		t.Fatalf("mappings missing after repair: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "<extension>css</extension>\n      <mime-type>text/css</mime-type>") {
		t.Fatalf("css mapping not written:\n%s", text)
	}
	if !strings.Contains(text, "<extension>js</extension>\n      <mime-type>application/javascript</mime-type>") {
		t.Fatalf("js mapping not written:\n%s", text)
	}
	if !strings.Contains(text, "DefaultServlet") || !strings.Contains(text, "<welcome-file>index.html</welcome-file>") {
		t.Fatal("existing web.xml content must be kept")
	}
}

func TestEnsureMimeMappingsIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "web.xml")
	if err := os.WriteFile(path, []byte(minimalWebXML), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureMimeMappings(path); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(path)
	changed, err := ensureMimeMappings(path)
	if err != nil || changed {
		t.Fatalf("second call must be a no-op: changed=%v err=%v", changed, err)
	}
	second, _ := os.ReadFile(path)
	if string(first) != string(second) {
		t.Fatal("second call rewrote the file")
	}
	if strings.Count(string(second), mimeBlockStart) != 1 {
		t.Fatal("the MIME block must appear exactly once")
	}
}

func TestEnsureMimeMappingsOverridesWrongType(t *testing.T) {
	// A trimmed web.xml that maps .css to the wrong type must be repaired: the
	// GuacWin block comes after it and Tomcat keeps the last mapping.
	body := strings.Replace(minimalWebXML, "</web-app>",
		"  <mime-mapping><extension>css</extension><mime-type>application/octet-stream</mime-type></mime-mapping>\n</web-app>", 1)
	path := filepath.Join(t.TempDir(), "web.xml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckMimeMappings(path); err == nil {
		t.Fatal("wrong css mapping must be reported before the repair")
	}
	if _, err := ensureMimeMappings(path); err != nil {
		t.Fatal(err)
	}
	if err := CheckMimeMappings(path); err != nil {
		t.Fatalf("mapping not repaired: %v", err)
	}
}

func TestEnsureMimeMappingsCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conf", "web.xml")
	changed, err := ensureMimeMappings(path)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if err := CheckMimeMappings(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "org.apache.catalina.servlets.DefaultServlet") {
		t.Fatal("generated web.xml must keep the default servlet")
	}
}

func TestPrepareWritesMimeMappingsIntoCatalinaBase(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	home := filepath.Join(root, "runtime", "tomcat")
	if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "conf"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "bin", "bootstrap.jar"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "conf", "web.xml"), []byte(minimalWebXML), 0o644); err != nil {
		t.Fatal(err)
	}
	war := filepath.Join(root, "guacamole.war")
	if err := os.WriteFile(war, []byte("war"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.Tomcat.Home = home
	cfg.Tomcat.JavaExe = writeFakeJRE(t, true, true)
	cfg.Tomcat.WarPath = war

	if err := Prepare(cfg, nil); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	conf := filepath.Join(cfg.TomcatBase(), "conf", "web.xml")
	if err := CheckMimeMappings(conf); err != nil {
		t.Fatalf("CATALINA_BASE web.xml is not usable: %v", err)
	}
}
