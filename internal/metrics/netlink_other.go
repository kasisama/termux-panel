//go:build !linux

package metrics

import "errors"

// readNetNetlink is Linux-only; the panel is cross-compiled from a desktop, so
// the package still has to build there for tests and vet.
func readNetNetlink() (netCounters, error) {
	return netCounters{}, errors.New("netlink is only available on linux")
}
