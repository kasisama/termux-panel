//go:build linux

package supervisor

import "syscall"

// newSysProcAttr puts each child in its own process group. Services are run
// through a shell, so signalling only the shell would orphan whatever it
// spawned; the group lets stop reach the whole tree.
func newSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

// signalTree sends sig to the child's entire process group.
func signalTree(pid int, sig syscall.Signal) error {
	return syscall.Kill(-pid, sig)
}
