package platform

import "errors"

// ErrServicesUnsupported is returned by the service and autostart helpers on
// systems without the Windows service manager. It is defined for every build so
// callers can compare against it on Windows too.
var ErrServicesUnsupported = errors.New("Windows サービスの登録は Windows でのみ対応しています")
