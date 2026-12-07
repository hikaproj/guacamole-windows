//go:build !windows

package platform

import "time"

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
	Problems               []string
}

// InspectAutoStart reports nothing outside Windows.
func InspectAutoStart() AutoStartState { return AutoStartState{} }

// InspectAutoStartWithin reports nothing outside Windows; the budget is
// accepted so the settings window compiles unchanged.
func InspectAutoStartWithin(budget time.Duration) AutoStartState { return AutoStartState{} }

// ApplyAutoStart is unavailable outside Windows; the configuration is still
// saved so the same settings file works when it is opened on Windows.
func ApplyAutoStart(mode string, delaySeconds int, exePath, root string) (string, error) {
	return "", ErrServicesUnsupported
}

// ApplyAutoStartUserPart is unavailable outside Windows.
func ApplyAutoStartUserPart(mode string, delaySeconds int, exePath string) (string, error) {
	return "", ErrServicesUnsupported
}

// ApplyAutoStartMachinePart is unavailable outside Windows.
func ApplyAutoStartMachinePart(mode string, delaySeconds int, exePath, root string) (string, error) {
	return "", ErrServicesUnsupported
}

// AutoStartNeedsElevation reports false outside Windows: there is no OS
// registration to change, so the settings are only saved.
func AutoStartNeedsElevation(mode string) bool { return false }

// AutoStartNeedsElevationFor is AutoStartNeedsElevation for an inspected state.
func AutoStartNeedsElevationFor(mode string, st AutoStartState) bool { return false }

// RunningAsSystem reports false outside Windows.
func RunningAsSystem() bool { return false }
