// Package assets embeds the icon set that ships with GuacWin.
//
// The whole set is plain SVG (single colour, 24x24 grid) plus one .ico file used
// for shortcuts and the notification area. The project contains no emoji: every
// pictogram here is a hand written vector.
package assets

import (
	"embed"
	"sort"
	"strings"
)

//go:embed icons/*.svg guacwin.ico
var files embed.FS

// Names returns every available SVG icon name (without the .svg suffix).
func Names() []string {
	entries, err := files.ReadDir("icons")
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".svg") {
			continue
		}
		out = append(out, strings.TrimSuffix(e.Name(), ".svg"))
	}
	sort.Strings(out)
	return out
}

// SVG returns the raw XML of the named icon. An empty slice is returned when the
// name is unknown, so templates can render a placeholder instead of failing.
func SVG(name string) []byte {
	data, err := files.ReadFile("icons/" + name + ".svg")
	if err != nil {
		data, err = files.ReadFile("icons/app.svg")
		if err != nil {
			return nil
		}
	}
	return data
}

// ICO returns the application icon in Windows .ico format.
func ICO() []byte {
	data, err := files.ReadFile("guacwin.ico")
	if err != nil {
		return nil
	}
	return data
}
