// Command guacwin-tray starts GuacWin in the notification area.
//
// It is a thin wrapper around `guacwin tray` so the portable edition can offer a
// double-clickable tray launcher. Any command line it is given is passed on
// unchanged, which is how the management console can let this executable run the
// elevated `autostart apply` helper when no guacwin.exe sits next to it.
package main

import (
	"os"

	"guacwin/src/app"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"tray"}
	}
	os.Exit(app.Main(args))
}
