//go:build !windows

package platform

import "errors"

// ServiceName is the name GuacWin would register with the service manager.
const ServiceName = "GuacWin"

// ServiceDisplayName is the display name of the service.
const ServiceDisplayName = "GuacWin (Apache Guacamole for Windows)"

// RunService is unavailable outside Windows.
func RunService(name string, run func(stop <-chan struct{})) error {
	return ErrServicesUnsupported
}

// ErrServicesUnsupported is returned by every service helper on other systems.
var ErrServicesUnsupported = errors.New("Windows サービスの登録は Windows でのみ対応しています")

// InstallService is unavailable outside Windows.
func InstallService(exePath, root string) (string, error) { return "", ErrServicesUnsupported }

// UninstallService is unavailable outside Windows.
func UninstallService() (string, error) { return "", ErrServicesUnsupported }

// StartServiceByName is unavailable outside Windows.
func StartServiceByName() (string, error) { return "", ErrServicesUnsupported }

// StopServiceByName is unavailable outside Windows.
func StopServiceByName() (string, error) { return "", ErrServicesUnsupported }

// QueryService is unavailable outside Windows.
func QueryService() (string, error) { return "", ErrServicesUnsupported }

// ServiceSupported reports false outside Windows.
func ServiceSupported() bool { return false }
