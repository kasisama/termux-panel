package metrics

import (
	"encoding/binary"
	"errors"
)

// errNetlinkNoReply means the socket opened and the request went out, but nothing
// usable came back in time. Declared here rather than in the Linux-only file
// because the sampler backs off on it and has to compile everywhere.
var errNetlinkNoReply = errors.New("netlink sent no reply within the timeout (SELinux most likely dropped the request)")

// Netlink attribute types and struct offsets, defined here rather than taken
// from the syscall package so the parsing below can be tested on any platform.
// The panel is cross-compiled from a desktop, and these byte offsets are exactly
// the kind of thing that must not be verified only by running it on the phone.
const (
	// iflaStats64 carries a rtnl_link_stats64: 24 consecutive uint64 counters in
	// host byte order. iflaStats is the older 32-bit rtnl_link_stats.
	iflaStats64 = 23
	iflaStats   = 7

	// Offsets into the stats structs. Both start rx_packets, tx_packets,
	// rx_bytes, tx_bytes, so the byte counters are the third and fourth fields.
	stats64RxBytes = 16
	stats64TxBytes = 24
	stats32RxBytes = 8
	stats32TxBytes = 12

	// ifinfomsgFlags is the offset of ifi_flags within struct ifinfomsg
	// (family, pad, type, index, flags, change).
	ifinfomsgFlags = 8
)

// parseLinkStats pulls the byte counters out of an IFLA_STATS64 attribute, or an
// IFLA_STATS one on a kernel old enough to lack the 64-bit version.
func parseLinkStats(kind uint16, value []byte) (rx, tx uint64, ok bool) {
	switch kind {
	case iflaStats64:
		if len(value) < stats64TxBytes+8 {
			return 0, 0, false
		}
		return binary.NativeEndian.Uint64(value[stats64RxBytes:]),
			binary.NativeEndian.Uint64(value[stats64TxBytes:]), true

	case iflaStats:
		if len(value) < stats32TxBytes+4 {
			return 0, 0, false
		}
		return uint64(binary.NativeEndian.Uint32(value[stats32RxBytes:])),
			uint64(binary.NativeEndian.Uint32(value[stats32TxBytes:])), true
	}
	return 0, 0, false
}
