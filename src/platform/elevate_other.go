//go:build !windows

package platform

import "time"

// RunElevated is unavailable outside Windows: there is no UAC prompt and no
// autostart registration to elevate for.
func RunElevated(exe string, args []string, timeout time.Duration) (int, error) {
	return -1, ErrElevationUnsupported
}
