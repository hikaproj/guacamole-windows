//go:build !windows

package platform

// AutoStartState is what GuacWin found in the operating system.
type AutoStartState struct {
	ServiceRegistered      bool
	ServiceState           string
	ServiceStartMode       string
	StartupShortcut        string
	StartupShortcutExists  bool
	AllUsersShortcut       string
	AllUsersShortcutExists bool
	ScheduledTaskExists    bool
	RunEntryExists         bool
	RunEntryScope          string
	RunEntry               string
}

// InspectAutoStart reports nothing outside Windows.
func InspectAutoStart() AutoStartState { return AutoStartState{} }

// ApplyAutoStart is unavailable outside Windows; the configuration is still
// saved so the same settings file works when it is opened on Windows.
func ApplyAutoStart(mode string, delaySeconds int, exePath, root string) (string, error) {
	return "", ErrServicesUnsupported
}
