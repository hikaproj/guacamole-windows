// Command guacwin-tray starts GuacWin in the notification area.
//
// It is a thin wrapper around `guacwin tray` so the portable edition can offer a
// double-clickable tray launcher.
package main

import (
	"os"

	"guacwin/src/app"
)

func main() {
	os.Exit(app.Main([]string{"tray"}))
}
