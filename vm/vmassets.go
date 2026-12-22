// Package vmassets embeds files that belong to the virtual machine layer.
//
// The Go package lives in vm/ so that guacd-init.sh, the canonical guest init
// script, can be embedded by `go:embed` without keeping a second copy of it in
// the source tree.
package vmassets

import (
	_ "embed"
)

// InitScript is vm/guacd-init.sh, the /init of the guacd appliance RAM disk.
//
//go:embed guacd-init.sh
var InitScript string
