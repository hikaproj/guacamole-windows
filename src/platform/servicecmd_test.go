package platform

import "testing"

// TestServiceBinPath pins the command line the SCM stores. The installer, the
// settings app and `guacwin service install` all end up here, and a path with a
// space is the normal case (C:\Program Files\GuacWin).
func TestServiceBinPath(t *testing.T) {
	cases := []struct {
		exe, root, want string
	}{
		{
			`C:\Program Files\GuacWin\guacwin.exe`, `C:\Program Files\GuacWin`,
			`"C:\Program Files\GuacWin\guacwin.exe" service-run --root "C:\Program Files\GuacWin"`,
		},
		{
			`C:\GuacWin\guacwin.exe`, `C:\GuacWin`,
			`C:\GuacWin\guacwin.exe service-run --root C:\GuacWin`,
		},
		{
			// A folder ending in a backslash must not escape the closing quote.
			`C:\Program Files\GuacWin\guacwin.exe`, `C:\Program Files\GuacWin\`,
			`"C:\Program Files\GuacWin\guacwin.exe" service-run --root "C:\Program Files\GuacWin\\"`,
		},
		{
			`C:\GuacWin\guacwin.exe`, "",
			`C:\GuacWin\guacwin.exe service-run`,
		},
	}
	for _, c := range cases {
		if got := ServiceBinPath(c.exe, c.root); got != c.want {
			t.Errorf("ServiceBinPath(%q, %q)\n got: %s\nwant: %s", c.exe, c.root, got, c.want)
		}
	}
}

func TestQuoteWindowsArgument(t *testing.T) {
	cases := map[string]string{
		`simple`:               `simple`,
		`with space`:           `"with space"`,
		`quote"inside`:         `"quote\"inside"`,
		`C:\dir\`:              `"C:\dir\\"`,
		`C:\a b\`:              `"C:\a b\\"`,
		`C:\plain\path`:        `C:\plain\path`,
		`C:\Program Files\app`: `"C:\Program Files\app"`,
	}
	for in, want := range cases {
		if got := quoteWindowsArgument(in); got != want {
			t.Errorf("quoteWindowsArgument(%q) = %s, want %s", in, got, want)
		}
	}
}
