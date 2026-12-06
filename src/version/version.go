// Package version holds build-time metadata for the GuacWin binaries.
package version

// These values can be replaced at link time:
//
//	go build -ldflags "-X guacwin/src/version.Version=1.0.1 -X guacwin/src/version.Commit=abc1234"
var (
	Version = "1.0.5"
	Commit  = "unknown"
	Build   = "source"
)

const (
	// Product is the display name used in the UI and in the installer.
	Product = "GuacWin"
	// Tagline is a one line description of the product.
	Tagline = "Windows ネイティブ Apache Guacamole ランナー"
	// Homepage is shown in the about page.
	Homepage = "https://github.com/hikaproj/guacamole-windows"
)
