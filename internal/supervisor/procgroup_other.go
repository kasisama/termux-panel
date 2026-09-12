//go:build !linux

package supervisor

import (
	"os"
	"syscall"
)

// Stubs so the package compiles on a developer machine; the panel only runs
// on Linux (Termux/proot).
func newSysProcAttr() *syscall.SysProcAttr { return nil }

func signalTree(pid int, sig syscall.Signal) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(sig)
}
