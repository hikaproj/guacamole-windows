//go:build !windows

package vm

import "syscall"

func hiddenProcAttr() *syscall.SysProcAttr { return nil }
