package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStandardOnlyNeedsNoGateway(t *testing.T) {
	s := NewStore(60)
	if s.RequiresGateway() {
		t.Fatal("a store without overrides must not need the gateway")
	}
	if got := s.ServerMinutes(); got != 60 {
		t.Fatalf("ServerMinutes = %d, want 60", got)
	}
	if rule := s.Effective("alice"); rule.Mode != ModeMinutes || rule.Minutes != 60 {
		t.Fatalf("effective rule = %+v", rule)
	}
}

func TestOverridesRaiseTheServerTimeout(t *testing.T) {
	s := NewStore(30)
	s.SetUser("alice", Rule{Mode: ModeMinutes, Minutes: 240})
	s.SetUser("bob", Rule{Mode: ModeMinutes, Minutes: 15})
	if !s.RequiresGateway() {
		t.Fatal("overrides must require the gateway")
	}
	if got := s.ServerMinutes(); got != 240 {
		t.Fatalf("ServerMinutes = %d, want the longest rule 240", got)
	}
	if rule := s.Effective("bob"); rule.Minutes != 15 {
		t.Fatalf("bob = %+v", rule)
	}
	if rule := s.Effective("carol"); rule.Mode != ModeMinutes || rule.Minutes != 30 {
		t.Fatalf("carol must follow the standard, got %+v", rule)
	}
}

func TestUnlimitedPushesTheServerTimeoutOutOfTheWay(t *testing.T) {
	s := NewStore(60)
	s.SetUser("alice", Rule{Mode: ModeUnlimited})
	if got := s.ServerMinutes(); got != UnlimitedServerMinutes {
		t.Fatalf("ServerMinutes = %d, want %d", got, UnlimitedServerMinutes)
	}
	if got := s.StandardMinutes(); got != 60 {
		t.Fatalf("StandardMinutes = %d", got)
	}
}

func TestUnlimitedStandard(t *testing.T) {
	s := &Store{Version: 1, Standard: Rule{Mode: ModeUnlimited}, Users: map[string]Rule{}}
	if got := s.ServerMinutes(); got != UnlimitedServerMinutes {
		t.Fatalf("ServerMinutes = %d", got)
	}
	if got := s.StandardMinutes(); got != 0 {
		t.Fatalf("StandardMinutes = %d, want 0 for unlimited", got)
	}
}

func TestStandardRuleRemovesAnOverride(t *testing.T) {
	s := NewStore(60)
	s.SetUser("alice", Rule{Mode: ModeMinutes, Minutes: 10})
	s.SetUser("alice", Rule{Mode: ModeStandard})
	if _, ok := s.Rule("alice"); ok {
		t.Fatal("setting the standard rule must delete the override")
	}
}

func TestBadValuesAreNormalized(t *testing.T) {
	cases := []struct {
		in   Rule
		mode string
		min  int
	}{
		{Rule{Mode: "nonsense", Minutes: 5}, ModeStandard, 0},
		{Rule{Mode: ModeMinutes, Minutes: -3}, ModeMinutes, 1},
		{Rule{Mode: ModeMinutes, Minutes: MaxMinutes + 100}, ModeMinutes, MaxMinutes},
	}
	for _, c := range cases {
		got := c.in.Normalize()
		if got.Mode != c.mode || got.Minutes != c.min {
			t.Fatalf("%+v normalized to %+v", c.in, got)
		}
	}
}

func TestExpired(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	if !(Rule{Mode: ModeMinutes, Minutes: 30}).Expired(now.Add(-31*time.Minute), now) {
		t.Fatal("31 minutes of inactivity with a 30 minute rule must expire")
	}
	if (Rule{Mode: ModeMinutes, Minutes: 30}).Expired(now.Add(-29*time.Minute), now) {
		t.Fatal("29 minutes must not expire")
	}
	if (Rule{Mode: ModeUnlimited}).Expired(now.Add(-1000*time.Hour), now) {
		t.Fatal("unlimited must never expire")
	}
	if (Rule{Mode: ModeStandard}).Expired(now.Add(-1000*time.Hour), now) {
		t.Fatal("the standard rule is enforced by Guacamole, not here")
	}
}

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	path := Path(dir)
	if got := filepath.Base(path); got != FileName {
		t.Fatalf("file name = %q", got)
	}
	s := NewStore(45)
	s.SetUser("alice", Rule{Mode: ModeMinutes, Minutes: 90})
	s.SetUser("bob", Rule{Mode: ModeUnlimited})
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(path, 1)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Standard.Minutes != 45 || loaded.Users["alice"].Minutes != 90 || loaded.Users["bob"].Mode != ModeUnlimited {
		t.Fatalf("loaded = %+v", loaded)
	}
}

func TestLoadMissingFileUsesFallback(t *testing.T) {
	loaded, err := Load(filepath.Join(t.TempDir(), "none.json"), 15)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Standard.Mode != ModeMinutes || loaded.Standard.Minutes != 15 {
		t.Fatalf("standard = %+v", loaded.Standard)
	}
}

func TestLoadBrokenFileFallsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path, 20)
	if err == nil {
		t.Fatal("a broken file must be reported")
	}
	if loaded.Standard.Minutes != 20 {
		t.Fatalf("fallback standard = %+v", loaded.Standard)
	}
}

func TestUnlimitedFallbackFromServerValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none.json")
	loaded, err := Load(path, UnlimitedServerMinutes)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Standard.Mode != ModeUnlimited {
		t.Fatalf("standard = %+v, want unlimited", loaded.Standard)
	}
}

func TestFindUserIgnoresCase(t *testing.T) {
	s := NewStore(60)
	s.SetUser("Alice", Rule{Mode: ModeMinutes, Minutes: 5})
	if name, ok := s.FindUser("alice"); !ok || name != "Alice" {
		t.Fatalf("FindUser = %q, %v", name, ok)
	}
}
