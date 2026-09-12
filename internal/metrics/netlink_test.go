package metrics

import (
	"encoding/binary"
	"testing"
)

// TestParseLinkStats64 pins the byte offsets into rtnl_link_stats64. They cannot
// be checked by compiling — a wrong offset yields a plausible-looking number
// from the neighbouring counter — and the panel is cross-compiled, so getting
// them wrong would only surface as nonsense traffic rates on the phone.
func TestParseLinkStats64(t *testing.T) {
	// 24 uint64 counters: rx_packets, tx_packets, rx_bytes, tx_bytes, …
	value := make([]byte, 24*8)
	for i := range 24 {
		binary.NativeEndian.PutUint64(value[i*8:], uint64(1000+i))
	}

	rx, tx, ok := parseLinkStats(iflaStats64, value)
	if !ok {
		t.Fatal("a well-formed IFLA_STATS64 attribute was rejected")
	}
	if rx != 1002 {
		t.Errorf("rx_bytes = %d, want 1002 (the third counter)", rx)
	}
	if tx != 1003 {
		t.Errorf("tx_bytes = %d, want 1003 (the fourth counter)", tx)
	}
}

func TestParseLinkStats32(t *testing.T) {
	value := make([]byte, 24*4)
	for i := range 24 {
		binary.NativeEndian.PutUint32(value[i*4:], uint32(2000+i))
	}

	rx, tx, ok := parseLinkStats(iflaStats, value)
	if !ok {
		t.Fatal("a well-formed IFLA_STATS attribute was rejected")
	}
	if rx != 2002 || tx != 2003 {
		t.Errorf("got rx=%d tx=%d, want rx=2002 tx=2003", rx, tx)
	}
}

func TestParseLinkStatsRejectsShortAndUnknown(t *testing.T) {
	cases := map[string]struct {
		kind  uint16
		value []byte
	}{
		"truncated stats64":   {iflaStats64, make([]byte, 16)},
		"truncated stats32":   {iflaStats, make([]byte, 8)},
		"unrelated attribute": {3 /* IFLA_IFNAME */, []byte("wlan0\x00")},
		"empty":               {iflaStats64, nil},
	}
	for name, c := range cases {
		if _, _, ok := parseLinkStats(c.kind, c.value); ok {
			t.Errorf("%s: parseLinkStats accepted something it cannot read", name)
		}
	}
}
