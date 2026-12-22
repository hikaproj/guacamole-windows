// Package tomcat prepares and describes the bundled Apache Tomcat instance that
// serves guacamole.war.
//
// GuacWin never installs a Windows service for Tomcat and never touches the
// registry: CATALINA_HOME stays read-only inside runtime\tomcat while everything
// writable (conf, logs, temp, webapps, work) lives below data\tomcat. That keeps
// the portable edition truly portable.
package tomcat

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"guacwin/src/config"
	"guacwin/src/guacxml"
)

// JREHome is the folder that holds bin\java.exe (runtime\jre by default).
func JREHome(cfg *config.Config) string {
	return filepath.Dir(filepath.Dir(cfg.ResourcePath(cfg.Tomcat.JavaExe)))
}

// CheckJava verifies that the JRE can really run.
//
// java.exe on its own proves nothing: an extraction that was interrupted, or a
// merge that skipped locked files, leaves bin\java.exe in place while
// lib\jvm.cfg is missing. The JVM then exits at once with
//
//	Error: could not open `...\runtime\jre\lib\jvm.cfg'
//
// which is exactly what a real installation reported. Both the config file and a
// real "-version" run are checked here, so the console names the problem instead
// of showing a failed Tomcat.
func CheckJava(javaExe string) error {
	if _, err := os.Stat(javaExe); err != nil {
		return fmt.Errorf("Java (JRE) が見つかりません: %s\nscripts\\fetch-runtime.ps1 を実行して実行環境を取得してください", javaExe)
	}
	home := filepath.Dir(filepath.Dir(javaExe))
	jvmCfg := filepath.Join(home, "lib", "jvm.cfg")
	if _, err := os.Stat(jvmCfg); err != nil {
		return fmt.Errorf("JRE が不完全です: %s がありません\n"+
			"scripts\\fetch-runtime.ps1 を実行すると JRE を取得し直します", jvmCfg)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, javaExe, "-version")
	cmd.Dir = home
	out, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if i := strings.IndexAny(detail, "\r\n"); i >= 0 {
			detail = detail[:i]
		}
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("JRE を実行できません: %s\n%s\n"+
			"scripts\\fetch-runtime.ps1 を実行すると JRE を取得し直します", javaExe, detail)
	}
	return nil
}

// Prepare creates CATALINA_BASE, writes server.xml for the configured ports and
// deploys guacamole.war. It is idempotent and cheap enough to call on every
// start.
func Prepare(cfg *config.Config, logf func(string, ...any)) error {
	home := cfg.ResourcePath(cfg.Tomcat.Home)
	base := cfg.TomcatBase()

	bootstrap := filepath.Join(home, "bin", "bootstrap.jar")
	if _, err := os.Stat(bootstrap); err != nil {
		return fmt.Errorf("Tomcat が見つかりません: %s\nscripts\\fetch-runtime.ps1 を実行して実行環境を取得してください", home)
	}
	if err := CheckJava(cfg.ResourcePath(cfg.Tomcat.JavaExe)); err != nil {
		return err
	}
	warSrc := cfg.ResourcePath(cfg.Tomcat.WarPath)
	if st, err := os.Stat(warSrc); err != nil || st.Size() == 0 {
		return fmt.Errorf("guacamole.war が見つかりません: %s\nscripts\\fetch-runtime.ps1 を実行して実行環境を取得してください", warSrc)
	}

	for _, d := range []string{base, filepath.Join(base, "logs"), filepath.Join(base, "temp"),
		filepath.Join(base, "webapps"), filepath.Join(base, "work")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	// conf/ is copied once from CATALINA_HOME so that web.xml (the default
	// servlet mapping Guacamole needs) and logging.properties are available.
	confDst := filepath.Join(base, "conf")
	if _, err := os.Stat(filepath.Join(confDst, "web.xml")); errors.Is(err, os.ErrNotExist) {
		if err := copyTree(filepath.Join(home, "conf"), confDst); err != nil {
			return fmt.Errorf("Tomcat の conf をコピーできません: %w", err)
		}
	}

	// Tomcat's default servlet takes the Content-Type from the <mime-mapping>
	// entries of conf/web.xml. A trimmed or older conf/web.xml that lacks them
	// makes the browser reject app.css ("MIME type application/octet-stream")
	// and Guacamole renders unstyled. Repair the file on every start so an
	// existing installation is fixed without reinstalling.
	if changed, err := ensureMimeMappings(filepath.Join(confDst, "web.xml")); err != nil {
		// A read-only conf must not stop Tomcat when the file already has the
		// mappings Guacamole needs; report the repair failure and go on.
		if checkErr := CheckMimeMappings(filepath.Join(confDst, "web.xml")); checkErr != nil {
			return fmt.Errorf("Tomcat の MIME 設定を確認できません: %w", err)
		} else if logf != nil {
			logf("警告: Tomcat の web.xml を更新できませんでしたが、必要な MIME マッピングはあります: %v", err)
		}
	} else if changed && logf != nil {
		logf("Tomcat の conf\\web.xml に MIME マッピング (text/css / application/javascript など) を追加しました")
	}

	if err := os.WriteFile(filepath.Join(confDst, "server.xml"), []byte(ServerXML(cfg)), 0o644); err != nil {
		return err
	}

	// Deploy guacamole.war
	warDst := filepath.Join(base, "webapps", cfg.Guac.ContextPath+".war")
	if err := copyIfNewer(warSrc, warDst); err != nil {
		return err
	}

	// GUACAMOLE_HOME: create guacamole.properties once; afterwards the user owns
	// it and the console editor keeps comments and extension properties intact.
	guacHome := cfg.GuacamoleHome()
	if err := os.MkdirAll(guacHome, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(cfg.PropertiesPath()); errors.Is(err, os.ErrNotExist) {
		if _, err := guacxml.WriteProperties(cfg.PropertiesPath(), guacxml.PropertiesOptions{
			GuacdHostname: "127.0.0.1",
			GuacdPort:     cfg.VM.GuacdPort,
		}); err != nil {
			return err
		}
		if logf != nil {
			logf("guacamole.properties を作成しました: %s", cfg.PropertiesPath())
		}
	}
	if _, err := os.Stat(cfg.UserMappingPath()); errors.Is(err, os.ErrNotExist) {
		m := guacxml.Default()
		if err := m.Save(cfg.UserMappingPath()); err != nil {
			return err
		}
		if logf != nil {
			logf("user-mapping.xml を作成しました (初期ユーザー: %s / パスワード: %s)",
				m.PrimaryUser().Username, m.PrimaryUser().Password)
			logf("パスワードは管理コンソールの「接続」画面から変更できます。")
		}
	}
	return nil
}

// ServerXML renders a minimal but complete Tomcat 9 server.xml.
func ServerXML(cfg *config.Config) string {
	bind := strings.TrimSpace(cfg.Tomcat.BindAddr)
	if bind == "" {
		bind = "127.0.0.1"
	}
	httpPort := cfg.TomcatHTTPPort()
	redirectPort := cfg.Tomcat.Port + 363 // 38080 -> 38443 by default
	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<!-- GuacWin が自動生成します。手で編集しても次回起動時に上書きされます。 -->
<Server port="%d" shutdown="SHUTDOWN">
  <Listener className="org.apache.catalina.startup.VersionLoggerListener" />
  <Listener className="org.apache.catalina.core.JreMemoryLeakPreventionListener" />
  <Listener className="org.apache.catalina.core.ThreadLocalLeakPreventionListener" />

  <Service name="Catalina">
    <Connector port="%d"
               protocol="HTTP/1.1"
               address="%s"
               connectionTimeout="20000"
               redirectPort="%d"
               URIEncoding="UTF-8"
               compression="on"
               compressibleMimeType="text/html,text/css,application/javascript,application/json,image/svg+xml"
               maxThreads="200" />

    <Engine name="Catalina" defaultHost="localhost">
      <Host name="localhost" appBase="webapps" unpackWARs="true" autoDeploy="false" deployOnStartup="true">
        <Valve className="org.apache.catalina.valves.AccessLogValve"
               directory="logs"
               prefix="access"
               suffix=".log"
               pattern="%%h %%l %%u %%t &quot;%%r&quot; %%s %%b" />
      </Host>
    </Engine>
  </Service>
</Server>
`, cfg.Tomcat.ShutdownPort, httpPort, bind, redirectPort)
	return b.String()
}

// requiredMimeMappings is the list GuacWin guarantees in conf/web.xml. Tomcat's
// DefaultServlet takes the Content-Type of a static file from these entries;
// without .css the browser refuses app.css as application/octet-stream and the
// Guacamole page renders without styles.
var requiredMimeMappings = []struct{ Ext, Type string }{
	{"html", "text/html"},
	{"htm", "text/html"},
	{"css", "text/css"},
	{"js", "application/javascript"},
	{"mjs", "application/javascript"},
	{"json", "application/json"},
	{"map", "application/json"},
	{"xml", "application/xml"},
	{"txt", "text/plain"},
	{"svg", "image/svg+xml"},
	{"png", "image/png"},
	{"jpg", "image/jpeg"},
	{"jpeg", "image/jpeg"},
	{"gif", "image/gif"},
	{"ico", "image/vnd.microsoft.icon"},
	{"webp", "image/webp"},
	{"woff", "font/woff"},
	{"woff2", "font/woff2"},
	{"ttf", "font/ttf"},
	{"otf", "font/otf"},
	{"eot", "application/vnd.ms-fontobject"},
	{"wasm", "application/wasm"},
	{"mp3", "audio/mpeg"},
	{"wav", "audio/wav"},
	{"ogg", "audio/ogg"},
	{"mp4", "video/mp4"},
	{"pdf", "application/pdf"},
}

const (
	mimeBlockStart = "  <!-- GuacWin: MIME mappings (このブロックは起動時に更新されます) -->"
	mimeBlockEnd   = "  <!-- /GuacWin: MIME mappings -->"
)

func renderMimeBlock() string {
	var b strings.Builder
	b.WriteString(mimeBlockStart)
	b.WriteByte('\n')
	for _, m := range requiredMimeMappings {
		fmt.Fprintf(&b, "    <mime-mapping>\n      <extension>%s</extension>\n      <mime-type>%s</mime-type>\n    </mime-mapping>\n", m.Ext, m.Type)
	}
	b.WriteString(mimeBlockEnd)
	return b.String()
}

// ensureMimeMappings makes sure conf/web.xml declares every required MIME type
// and returns whether the file changed. The block is appended after Tomcat's own
// <mime-mapping> entries: Tomcat keeps the last mapping for an extension, so
// this also repairs a wrong value left by a trimmed web.xml.
func ensureMimeMappings(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return false, err
		}
		if err := os.WriteFile(path, []byte(defaultWebXML()), 0o644); err != nil {
			return false, err
		}
		return true, nil
	}
	if err != nil {
		return false, err
	}
	text, changed, err := injectMimeBlock(string(data), renderMimeBlock())
	if err != nil {
		return false, err
	}
	if !changed {
		return false, nil
	}
	tmp := path + ".guacwin.tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return false, err
	}
	return true, nil
}

// injectMimeBlock replaces an earlier GuacWin block, or appends one before the
// closing </web-app>. Existing comments, servlets and mappings are untouched.
func injectMimeBlock(text, block string) (string, bool, error) {
	if start := strings.Index(text, mimeBlockStart); start >= 0 {
		if rel := strings.Index(text[start:], mimeBlockEnd); rel >= 0 {
			end := start + rel + len(mimeBlockEnd)
			if text[start:end] == block {
				return text, false, nil
			}
			return text[:start] + block + text[end:], true, nil
		}
	}
	idx := strings.LastIndex(text, "</web-app>")
	if idx < 0 {
		return text, false, errors.New("web.xml に </web-app> がありません")
	}
	return text[:idx] + block + "\n" + text[idx:], true, nil
}

// CheckMimeMappings reports whether web.xml gives every type Guacamole needs.
// A later mapping for the same extension overrides an earlier one, matching the
// order Tomcat applies when it reads the file.
func CheckMimeMappings(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("web.xml を読み取れません: %w", err)
	}
	var doc struct {
		Mappings []struct {
			Extension string `xml:"extension"`
			MimeType  string `xml:"mime-type"`
		} `xml:"mime-mapping"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("web.xml の XML が不正です: %w", err)
	}
	effective := make(map[string]string, len(doc.Mappings))
	for _, m := range doc.Mappings {
		effective[strings.ToLower(strings.TrimSpace(m.Extension))] = strings.TrimSpace(m.MimeType)
	}
	var missing []string
	for _, want := range requiredMimeMappings {
		got, ok := effective[strings.ToLower(want.Ext)]
		if !ok {
			missing = append(missing, "."+want.Ext+" ("+want.Type+")")
			continue
		}
		if !strings.EqualFold(got, want.Type) {
			missing = append(missing, "."+want.Ext+" = "+got+" (期待: "+want.Type+")")
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("MIME マッピングが不足しています: %s", strings.Join(missing, ", "))
	}
	return nil
}

// defaultWebXML is used only when Tomcat's own conf/web.xml is missing. It keeps
// the default servlet that serves Guacamole's static files and the MIME block.
func defaultWebXML() string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<web-app xmlns="http://xmlns.jcp.org/xml/ns/javaee"
         xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
         xsi:schemaLocation="http://xmlns.jcp.org/xml/ns/javaee https://xmlns.jcp.org/xml/ns/javaee/web-app_4_0.xsd"
         version="4.0">
  <!-- GuacWin が生成しました。Tomcat 同梱の conf/web.xml が見つからないときに使います。 -->
  <servlet>
    <servlet-name>default</servlet-name>
    <servlet-class>org.apache.catalina.servlets.DefaultServlet</servlet-class>
    <init-param><param-name>debug</param-name><param-value>0</param-value></init-param>
    <init-param><param-name>listings</param-name><param-value>false</param-value></init-param>
    <load-on-startup>1</load-on-startup>
  </servlet>
  <servlet-mapping><servlet-name>default</servlet-name><url-pattern>/</url-pattern></servlet-mapping>
  <welcome-file-list><welcome-file>index.html</welcome-file></welcome-file-list>
` + renderMimeBlock() + `
</web-app>
`
}

// CommandLine describes how to start Tomcat in the foreground.
type CommandLine struct {
	Exe  string
	Args []string
	Env  []string
	Dir  string
}

// Command builds the java command line. Running Bootstrap directly (instead of
// catalina.bat) keeps one supervised java.exe whose stdout GuacWin can capture.
func Command(cfg *config.Config) (CommandLine, error) {
	home := cfg.ResourcePath(cfg.Tomcat.Home)
	base := cfg.TomcatBase()
	java := cfg.ResourcePath(cfg.Tomcat.JavaExe)

	if _, err := os.Stat(java); err != nil {
		return CommandLine{}, fmt.Errorf("Java が見つかりません: %s", java)
	}

	sep := string(os.PathListSeparator)
	classpath := strings.Join([]string{
		filepath.Join(home, "bin", "bootstrap.jar"),
		filepath.Join(home, "bin", "tomcat-juli.jar"),
	}, sep)

	tmp := filepath.Join(base, "temp")
	logconf := filepath.Join(base, "conf", "logging.properties")

	args := []string{
		"-Dcatalina.home=" + home,
		"-Dcatalina.base=" + base,
		"-Djava.io.tmpdir=" + tmp,
		"-Djava.util.logging.config.file=" + logconf,
		"-Djava.util.logging.manager=org.apache.juli.ClassLoaderLogManager",
		"-Dfile.encoding=UTF-8",
		"-Duser.timezone=UTC",
	}
	args = append(args, jvmMemoryArgs(cfg.Tomcat.HeapMB)...)
	args = append(args,
		"-classpath", classpath,
		"org.apache.catalina.startup.Bootstrap",
		"start",
	)

	env := append(os.Environ(),
		"GUACAMOLE_HOME="+cfg.GuacamoleHome(),
		"CATALINA_HOME="+home,
		"CATALINA_BASE="+base,
		"JAVA_HOME="+filepath.Dir(filepath.Dir(java)),
	)

	return CommandLine{Exe: java, Args: args, Env: env, Dir: base}, nil
}

// Shutdown sends the SHUTDOWN command to Tomcat's shutdown port.
func Shutdown(cfg *config.Config, timeout time.Duration) error {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Tomcat.ShutdownPort))
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(timeout))
	_, err = conn.Write([]byte("SHUTDOWN\r\n"))
	return err
}

// Ready reports whether the runtime files look complete.
func Ready(cfg *config.Config) bool {
	checks := []string{
		filepath.Join(cfg.ResourcePath(cfg.Tomcat.Home), "bin", "bootstrap.jar"),
		cfg.ResourcePath(cfg.Tomcat.JavaExe),
		filepath.Join(JREHome(cfg), "lib", "jvm.cfg"),
		cfg.ResourcePath(cfg.Tomcat.WarPath),
	}
	for _, p := range checks {
		if st, err := os.Stat(p); err != nil || st.Size() == 0 {
			return false
		}
	}
	return true
}

// URL is the Guacamole client URL.
func URL(cfg *config.Config) string { return cfg.GuacamoleURL() }

func copyIfNewer(src, dst string) error {
	si, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("guacamole.war が見つかりません: %s", src)
	}
	if di, err := os.Stat(dst); err == nil && di.Size() == si.Size() && !si.ModTime().After(di.ModTime()) {
		return nil
	}
	return copyFile(src, dst)
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

// serialGCMaxHeapMB is the largest heap that uses the serial collector.
// The default 384 MB heap stays with SerialGC: it has the smallest resident
// footprint of the collectors available in Temurin 17 and pauses of a few
// milliseconds under Guacamole's light allocation rate. A user who raises the
// heap above this for many simultaneous sessions gets G1, which keeps pauses
// short on large heaps; the periodic GC lets an idle JVM give memory back.
const serialGCMaxHeapMB = 512

// jvmMemoryArgs returns the -Xms/-Xmx and GC flags for the configured heap.
//
// Starting at 32 MB instead of committing the old 256 MB keeps the idle JVM
// close to the memory Guacamole actually uses; the heap still grows up to
// -Xmx on demand.
func jvmMemoryArgs(heapMB int) []string {
	args := []string{
		fmt.Sprintf("-Xms%dm", minInt(32, heapMB)),
		fmt.Sprintf("-Xmx%dm", heapMB),
	}
	if heapMB <= serialGCMaxHeapMB {
		args = append(args, "-XX:+UseSerialGC")
	} else {
		args = append(args,
			"-XX:+UseG1GC",
			"-XX:G1PeriodicGCInterval=30000",
			"-XX:SoftRefLRUPolicyMSPerMB=50",
		)
	}
	return args
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
