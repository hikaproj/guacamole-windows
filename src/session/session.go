// Package session holds the GuacWin session expiry rules.
//
// Apache Guacamole 1.6.0 has one global session timeout (api-session-timeout)
// and no per-user setting: the token eviction task in HashTokenSessionMap uses
// a single value for every session. GuacWin therefore keeps its own rules:
//
//	standard   the value written to api-session-timeout (all users)
//	minutes    this user is logged out after N minutes without activity
//	unlimited  this user is never logged out by GuacWin
//
// When every user follows the standard rule, api-session-timeout alone does the
// work and GuacWin adds nothing to the request path. As soon as one user has an
// individual rule, GuacWin raises api-session-timeout to the longest rule (so
// Guacamole never cuts a longer session short) and enforces each user's own
// limit in its loopback session gateway (package guacproxy).
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Modes of a rule.
const (
	ModeStandard  = "standard"
	ModeMinutes   = "minutes"
	ModeUnlimited = "unlimited"
)

// MaxMinutes is the longest individual timeout the console accepts (one year).
const MaxMinutes = 525600

// UnlimitedServerMinutes is written to api-session-timeout when some rule is
// unlimited: Guacamole never ends the session by itself and the gateway decides.
// 10 years, far beyond any uptime, and still a valid integer property.
const UnlimitedServerMinutes = 5256000

// FileName is the rules file inside GUACAMOLE_HOME.
const FileName = "guacwin-session-timeouts.json"

// Rule is the expiry rule of one user (or of the standard).
type Rule struct {
	Mode    string `json:"mode"`
	Minutes int    `json:"minutes,omitempty"`
}

// Standard is the rule that follows api-session-timeout.
var Standard = Rule{Mode: ModeStandard}

// Normalize returns a rule that can be stored: an unknown mode or a
// nonsensical number becomes the standard rule instead of breaking a login.
func (r Rule) Normalize() Rule {
	switch r.Mode {
	case ModeUnlimited:
		return Rule{Mode: ModeUnlimited}
	case ModeMinutes:
		if r.Minutes < 1 {
			return Rule{Mode: ModeMinutes, Minutes: 1}
		}
		if r.Minutes > MaxMinutes {
			return Rule{Mode: ModeMinutes, Minutes: MaxMinutes}
		}
		return Rule{Mode: ModeMinutes, Minutes: r.Minutes}
	default:
		return Standard
	}
}

// Label renders the rule for the console.
func (r Rule) Label(standardMinutes int) string {
	switch r.Mode {
	case ModeUnlimited:
		return "無期限"
	case ModeMinutes:
		return fmt.Sprintf("%d 分", r.Minutes)
	default:
		if standardMinutes > 0 {
			return fmt.Sprintf("標準に従う (%d 分)", standardMinutes)
		}
		return "標準に従う"
	}
}

// Store is the whole rules file.
type Store struct {
	Version  int             `json:"version"`
	Standard Rule            `json:"standard"`
	Users    map[string]Rule `json:"users"`
}

// NewStore returns a store with the given standard rule and no overrides.
func NewStore(standardMinutes int) *Store {
	standard := Rule{Mode: ModeMinutes, Minutes: clampMinutes(standardMinutes)}
	if standardMinutes >= UnlimitedServerMinutes {
		standard = Rule{Mode: ModeUnlimited}
	}
	return &Store{
		Version:  1,
		Standard: standard,
		Users:    map[string]Rule{},
	}
}

func clampMinutes(minutes int) int {
	if minutes < 1 {
		return 1
	}
	if minutes > MaxMinutes {
		return MaxMinutes
	}
	return minutes
}

// Path returns the rules file inside GUACAMOLE_HOME.
func Path(guacamoleHome string) string {
	return filepath.Join(guacamoleHome, FileName)
}

// Load reads the rules file. A missing or broken file is never fatal: the
// returned store simply follows the fallback minutes (the value of
// api-session-timeout, or 60 when that is not set either).
func Load(path string, fallbackMinutes int) (*Store, error) {
	if fallbackMinutes <= 0 {
		fallbackMinutes = 60
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return NewStore(fallbackMinutes), nil
	}
	if err != nil {
		return NewStore(fallbackMinutes), err
	}
	store := &Store{}
	if err := json.Unmarshal(data, store); err != nil {
		return NewStore(fallbackMinutes), fmt.Errorf("セッション期限の設定を読み取れません: %w", err)
	}
	store.normalize(fallbackMinutes)
	return store, nil
}

func (s *Store) normalize(fallbackMinutes int) {
	if s.Users == nil {
		s.Users = map[string]Rule{}
	}
	if s.Standard.Mode == "" {
		switch {
		case fallbackMinutes == UnlimitedServerMinutes:
			s.Standard = Rule{Mode: ModeUnlimited}
		default:
			s.Standard = Rule{Mode: ModeMinutes, Minutes: clampMinutes(fallbackMinutes)}
		}
	}
	s.Standard = s.Standard.Normalize()
	for name, rule := range s.Users {
		clean := rule.Normalize()
		if clean.Mode == ModeStandard {
			delete(s.Users, name)
			continue
		}
		s.Users[name] = clean
	}
	if s.Version == 0 {
		s.Version = 1
	}
}

// Save writes the file atomically, creating GUACAMOLE_HOME when needed.
func (s *Store) Save(path string) error {
	s.normalize(60)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Rule returns the individual rule of a user, if one is set.
func (s *Store) Rule(username string) (Rule, bool) {
	rule, ok := s.Users[username]
	return rule, ok
}

// SetUser stores (or with Standard removes) the rule of one user.
func (s *Store) SetUser(username string, rule Rule) {
	if s.Users == nil {
		s.Users = map[string]Rule{}
	}
	clean := rule.Normalize()
	if clean.Mode == ModeStandard {
		delete(s.Users, username)
		return
	}
	s.Users[username] = clean
}

// DeleteUser drops the rule of a user that no longer exists.
func (s *Store) DeleteUser(username string) { delete(s.Users, username) }

// Effective returns the rule that applies to a user.
func (s *Store) Effective(username string) Rule {
	if rule, ok := s.Users[username]; ok {
		return rule.Normalize()
	}
	return s.Standard.Normalize()
}

// Usernames lists the users with an individual rule, sorted.
func (s *Store) Usernames() []string {
	names := make([]string, 0, len(s.Users))
	for name := range s.Users {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// RequiresGateway reports whether any rule needs enforcement outside Guacamole.
func (s *Store) RequiresGateway() bool {
	for _, rule := range s.Users {
		if rule.Normalize().Mode != ModeStandard {
			return true
		}
	}
	return false
}

// StandardMinutes is the standard timeout in minutes (0 when unlimited).
func (s *Store) StandardMinutes() int {
	if s.Standard.Normalize().Mode == ModeUnlimited {
		return 0
	}
	return s.Standard.Normalize().Minutes
}

// ServerMinutes is the value api-session-timeout must have so that Guacamole
// never ends a session earlier than the GuacWin rules allow.
func (s *Store) ServerMinutes() int {
	longest := 0
	add := func(rule Rule) {
		rule = rule.Normalize()
		switch rule.Mode {
		case ModeUnlimited:
			longest = UnlimitedServerMinutes
		case ModeMinutes:
			if rule.Minutes > longest {
				longest = rule.Minutes
			}
		}
	}
	add(s.Standard)
	for _, rule := range s.Users {
		add(rule)
	}
	if longest == 0 {
		longest = 60
	}
	if longest > UnlimitedServerMinutes {
		longest = UnlimitedServerMinutes
	}
	return longest
}

// Expired reports whether a session that was last used at last is over its
// limit at now. An unlimited or standard rule that Guacamole itself enforces
// never expires here: minutes is the value the gateway should apply, and 0
// means "no gateway limit".
func (r Rule) Expired(last, now time.Time) bool {
	r = r.Normalize()
	if r.Mode != ModeMinutes {
		return false
	}
	return now.Sub(last) >= time.Duration(r.Minutes)*time.Minute
}

// FindUser returns the stored username matching name, ignoring case when the
// file was written by a console that changed the capitalisation.
func (s *Store) FindUser(name string) (string, bool) {
	if _, ok := s.Users[name]; ok {
		return name, true
	}
	for existing := range s.Users {
		if strings.EqualFold(existing, name) {
			return existing, true
		}
	}
	return "", false
}
