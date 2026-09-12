//go:build linux

package metrics

import (
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"
	"time"
)

// netlinkTimeout bounds the dump.
//
// It exists because the failure this guards against is not slowness but a
// permanent stall: on Android a netlink request the SELinux policy drops gets no
// reply at all — not an error — so a plain blocking recvfrom never returns. The
// standard library's syscall.NetlinkRIB has no timeout, and a sampler that blocks
// inside it stops sampling for good, which is exactly what happened on the
// device this was written for.
const netlinkTimeout = 2 * time.Second

// nlmsgHdrLen is sizeof(struct nlmsghdr): u32 len, u16 type, u16 flags, u32 seq,
// u32 pid.
const nlmsgHdrLen = 16

// readNetNetlink asks the kernel for the interface counters over a NETLINK_ROUTE
// socket.
//
// This is the one source that does not go through a filesystem, which is why it
// exists: Android denies untrusted apps both /proc/net and the per-interface
// counters under /sys/class/net, and proot substitutes nothing for either.
func readNetNetlink() (netCounters, error) {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return netCounters{}, fmt.Errorf("netlink socket: %w", err)
	}
	defer syscall.Close(fd)

	if err := syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return netCounters{}, fmt.Errorf("netlink bind: %w", err)
	}

	dest := &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}
	if err := syscall.Sendto(fd, getLinkRequest(), 0, dest); err != nil {
		return netCounters{}, fmt.Errorf("netlink send: %w", err)
	}
	return readLinkDump(fd)
}

// getLinkRequest builds an RTM_GETLINK dump request: an nlmsghdr followed by an
// ifinfomsg left zeroed, whose AF_UNSPEC family asks for every interface.
func getLinkRequest() []byte {
	req := make([]byte, nlmsgHdrLen+syscall.SizeofIfInfomsg)
	binary.NativeEndian.PutUint32(req[0:4], uint32(len(req)))
	binary.NativeEndian.PutUint16(req[4:6], uint16(syscall.RTM_GETLINK))
	binary.NativeEndian.PutUint16(req[6:8], uint16(syscall.NLM_F_REQUEST|syscall.NLM_F_DUMP))
	binary.NativeEndian.PutUint32(req[8:12], 1) // sequence number
	return req
}

// errNetlinkSilent is returned when the socket is open and the request was sent
// but nothing usable comes back within the budget. See errNetlinkNoReply, which
// the sampler matches on to back off.
var errNetlinkSilent = errNetlinkNoReply

// netlinkBufferSize must hold one whole dump datagram. A netlink datagram that
// does not fit is silently truncated, and the piece that gets lost is usually the
// tail — including the NLMSG_DONE that ends the dump. The reader then waits for a
// terminator that already arrived and was discarded, which on the device this was
// written for turned a 350 ms sample into a 4 s one. 8 KiB was not enough for
// fifteen interfaces; 64 KiB is more than a link dump ever needs.
const netlinkBufferSize = 64 << 10

func readLinkDump(fd int) (netCounters, error) {
	deadline := time.Now().Add(netlinkTimeout)
	buf := make([]byte, netlinkBufferSize)

	var (
		out   netCounters
		found bool
	)
	for {
		// The socket timeout is reset to whatever is left of the budget before
		// every read, so the total cannot reach a multiple of it. Setting it once
		// bounded each read at two seconds and the whole dump at four.
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return netCounters{}, errNetlinkSilent
		}
		timeout := syscall.NsecToTimeval(remaining.Nanoseconds())
		if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &timeout); err != nil {
			return netCounters{}, fmt.Errorf("netlink SO_RCVTIMEO: %w", err)
		}

		// MSG_TRUNC makes the kernel report the datagram's real size even when it
		// did not fit, so truncation becomes an error to report rather than a
		// missing terminator to wait out.
		n, _, err := syscall.Recvfrom(fd, buf, syscall.MSG_TRUNC)
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EAGAIN):
			return netCounters{}, errNetlinkSilent
		case err != nil:
			return netCounters{}, fmt.Errorf("netlink read: %w", err)
		}
		if n > len(buf) {
			return netCounters{}, fmt.Errorf("netlink datagram of %d bytes does not fit a %d byte buffer",
				n, len(buf))
		}

		messages, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return netCounters{}, fmt.Errorf("netlink parse: %w", err)
		}
		done, err := accumulateLinks(messages, &out, &found)
		if err != nil {
			return netCounters{}, err
		}
		if done {
			break
		}
	}

	if !found {
		return netCounters{}, errors.New("netlink returned no interface counters")
	}
	return out, nil
}

// accumulateLinks folds one datagram's worth of messages into out, reporting
// whether the dump is complete.
func accumulateLinks(messages []syscall.NetlinkMessage, out *netCounters, found *bool) (bool, error) {
	for _, msg := range messages {
		if msg.Header.Type == syscall.NLMSG_DONE {
			return true, nil
		}
		if msg.Header.Type == syscall.NLMSG_ERROR {
			return true, errors.New("netlink replied with an error message")
		}
		if msg.Header.Type != syscall.RTM_NEWLINK || len(msg.Data) < syscall.SizeofIfInfomsg {
			continue
		}

		// Loopback is excluded by flag rather than by name: more robust, and
		// cheaper than reading IFLA_IFNAME just to compare it.
		flags := binary.NativeEndian.Uint32(msg.Data[ifinfomsgFlags : ifinfomsgFlags+4])
		if flags&syscall.IFF_LOOPBACK != 0 {
			continue
		}

		attrs, err := syscall.ParseNetlinkRouteAttr(&msg)
		if err != nil {
			continue
		}
		for _, attr := range attrs {
			rx, tx, ok := parseLinkStats(attr.Attr.Type, attr.Value)
			if !ok {
				continue
			}
			out.RxBytes += rx
			out.TxBytes += tx
			*found = true
			break // one stats attribute per interface is all that is needed
		}
	}
	return false, nil
}
