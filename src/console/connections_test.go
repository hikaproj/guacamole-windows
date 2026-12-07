package console

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestConnectionsPageFoldsEachCard covers the v1.1.7 console change: every
// connection on /connections is a <details> whose whole header bar is the
// <summary>, so one click folds that connection away while the form inside it
// keeps working. The add form stays outside any fold, and the toolbar can fold
// or unfold every card at once.
func TestConnectionsPageFoldsEachCard(t *testing.T) {
	srv, cfg, stop := testServer(t)
	defer stop()

	// Two connections of different protocols.
	add := func(name, protocol string, host string, port string) {
		form := url.Values{}
		form.Set("token", srv.Token())
		form.Set("account", "guacadmin")
		form.Set("index", "-1")
		form.Set("name", name)
		form.Set("protocol", protocol)
		form.Set("param.hostname", host)
		form.Set("param.port", port)
		resp, err := http.PostForm(cfg.ConsoleURL()+"connections/save", form)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("save %s = %d", name, resp.StatusCode)
		}
	}
	add("Office-PC", "rdp", "192.168.1.10", "3389")
	add("Build-Server", "ssh", "192.168.1.20", "22")

	body := getPage(t, cfg.ConsoleURL()+"connections")

	for _, want := range []string{
		`<details class="card conn-card" open data-conn-key="guacadmin/Office-PC">`,
		`<details class="card conn-card" open data-conn-key="guacadmin/Build-Server">`,
		`<summary class="card-head conn-head" title="クリックで開閉">`,
		`class="conn-chev"`,
		`data-conn-action="open"`,
		`data-conn-action="close"`,
		"すべて開く",
		"すべて閉じる",
		"Office-PC",
		"Build-Server",
		"192.168.1.10",
		"192.168.1.20",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("/connections に %q がありません", want)
		}
	}

	// Every connection is a folded card (the default mapping already has
	// "Sample Windows Desktop", plus the two added here), each with its own
	// form: the form must sit inside the <details> (after the summary) so
	// folding never loses an edit target.
	if got := strings.Count(body, `<details class="card conn-card"`); got != 3 {
		t.Fatalf("fold cards = %d, want 3", got)
	}
	if got := strings.Count(body, `</details>`); got < 2 {
		t.Fatalf("closing details = %d, want at least 2", got)
	}
	for _, name := range []string{"Office-PC", "Build-Server"} {
		i := strings.Index(body, `data-conn-key="guacadmin/`+name+`"`)
		j := strings.Index(body[i:], `action="/connections/save"`)
		k := strings.Index(body[i:], `</details>`)
		if j < 0 || k < 0 || j > k {
			t.Fatalf("%s: the save form is not inside the fold card", name)
		}
	}

	// The new-connection form is always open: it is a plain card, not a fold,
	// and it comes after the folded list.
	addForm := strings.Index(body, `id="new-connection"`)
	if addForm < 0 {
		t.Fatal("the add form is missing")
	}
	lastCard := strings.LastIndex(body, `data-conn-key="guacadmin/`)
	if addForm < lastCard {
		t.Fatal("the add form must stay outside the fold cards")
	}

	// The stylesheet and script that make the fold usable are served.
	css := getPage(t, cfg.ConsoleURL()+"static/app.css")
	if !strings.Contains(css, ".conn-card[open] .conn-chev") {
		t.Fatal("app.css is missing the fold styles")
	}
	js := getPage(t, cfg.ConsoleURL()+"static/app.js")
	if !strings.Contains(js, "guacwin-conn-collapsed") || !strings.Contains(js, "data-conn-action") {
		t.Fatal("app.js is missing the fold behaviour")
	}
	// The chevron icon is part of the embedded set.
	icon := getPage(t, cfg.ConsoleURL()+"icons/chevron")
	if !strings.Contains(icon, "M6 9l6 6 6-6") {
		t.Fatal("the chevron icon is missing")
	}
}
