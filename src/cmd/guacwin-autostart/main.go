// Command guacwin-autostart is the small desktop program that manages GuacWin's
// Windows service and its automatic start.
//
// It is a native window built directly on the Win32 API (no cgo, no external
// DLL), it asks for administrator rights in its manifest, and it can be started
// from the management console, from the notification area icon, or by opening
// the shortcut the installed edition creates.
package main

import (
	"os"

	"guacwin/src/gui"
)

func main() {
	os.Exit(gui.Run(os.Args[1:]))
}
