//go:build !windows

package platform

import "time"

// RunElevated is unavailable outside Windows: there is no UAC prompt and no
// autostart registration to elevate for.
func RunElevated(exe string, args []string, timeout time.Duration) (int, error) {
	return -1, ErrElevationUnsupported
}

// OpenElevated is unavailable outside Windows.
func OpenElevated(exe string, args ...string) error {
	return ErrElevationUnsupported
}

// StartDetached is unavailable outside Windows; development builds can use the
// regular browser opener instead.
func StartDetached(exe string, args ...string) error {
	return ErrElevationUnsupported
}
