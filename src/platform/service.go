// Package platform isolates the few operating-system specific details GuacWin
// needs: starting a child process without flashing a console window, stopping a
// whole process tree, opening the default browser, answering "am I admin" and
// asking Windows for an elevated helper through UAC.
//
// All of it is implemented with the standard library only; there is no cgo and
// no third party dependency.
package platform

import "errors"

// ErrServicesUnsupported is returned by the service and autostart helpers on
// systems without the Windows service manager. It is defined for every build so
// callers can compare against it on Windows too.
var ErrServicesUnsupported = errors.New("Windows サービスの登録は Windows でのみ対応しています")

// ErrElevationRequired is returned when a change needs administrator rights that
// the current process does not hold. The management console answers it with the
// UAC prompt ("管理者権限で適用") instead of a dead end.
var ErrElevationRequired = errors.New("管理者権限が必要です")

// ErrElevationUnsupported is returned when this build cannot start an elevated
// helper at all (everything that is not Windows).
var ErrElevationUnsupported = errors.New("管理者権限での実行は Windows でのみ対応しています")

// ErrUACCancelled reports that the user dismissed the UAC prompt instead of
// allowing the elevated helper to start. Nothing was changed in that case.
var ErrUACCancelled = errors.New("UAC がキャンセルされました")
