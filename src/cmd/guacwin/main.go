// Command guacwin is the Windows native Apache Guacamole runner.
package main

import (
	"os"

	"guacwin/src/app"
)

func main() {
	os.Exit(app.Main(os.Args[1:]))
}
