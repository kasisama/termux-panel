//go:build !linux

package metrics

// diskUsage is a stub so the package still compiles on a developer machine.
// The panel itself only ever runs on Linux (Termux/proot).
func diskUsage(string) (total, free uint64) { return 0, 0 }
