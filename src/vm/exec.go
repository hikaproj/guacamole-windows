package vm

import (
	"context"
	"os/exec"
	"time"
)

// runQemu executes a short QEMU query (for example "-accel help") and returns
// its combined output.
func runQemu(exe string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.SysProcAttr = hiddenProcAttr()
	return cmd.CombinedOutput()
}
