package app

import (
	"errors"
	"testing"
)

func TestParseAutoStartApplyArgs(t *testing.T) {
	o, err := parseAutoStartApplyArgs([]string{
		"--mode", "before_logon_delayed", "--delay", "30",
		"--root", `C:\ProgramData\GuacWin`, "--result", `C:\ProgramData\GuacWin\data\autostart\apply-1.json`,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if o.mode != "before_logon_delayed" || o.delay != 30 || o.scope != "machine" ||
		o.root != `C:\ProgramData\GuacWin` || o.result == "" {
		t.Fatalf("parsed = %+v", o)
	}

	// The equals form is what a hand written command line usually uses.
	o, err = parseAutoStartApplyArgs([]string{"--mode=after_logon", "--delay=15", "--scope=all"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if o.mode != "after_logon" || o.delay != 15 || o.scope != "all" {
		t.Fatalf("parsed = %+v", o)
	}
}

func TestParseAutoStartApplyArgsErrors(t *testing.T) {
	cases := map[string][]string{
		"missing value":  {"--mode"},
		"unknown mode":   {"--mode", "sometimes"},
		"unknown scope":  {"--mode", "none", "--scope", "desktop"},
		"negative delay": {"--mode", "none", "--delay", "-5"},
		"long delay":     {"--mode", "none", "--delay", "90000"},
		"unknown option": {"--mode", "none", "--force"},
	}
	for name, args := range cases {
		if _, err := parseAutoStartApplyArgs(args); err == nil {
			t.Errorf("%s: expected an error for %q", name, args)
		}
	}
}

func TestParseAutoStartApplyArgsHelp(t *testing.T) {
	if _, err := parseAutoStartApplyArgs([]string{"--help"}); !errors.Is(err, errHelp) {
		t.Fatalf("--help must report errHelp, got %v", err)
	}
}
