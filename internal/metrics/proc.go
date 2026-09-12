// Package metrics samples system counters from /proc and /sys.
//
// Everything here targets the Android kernel as seen from inside a proot
// container, which is a hostile environment for a metrics collector:
//
//   - Per-process visibility is restricted by hidepid, which is why the panel
//     reports on the processes it supervises itself rather than enumerating the
//     system.
//   - Android's SELinux policy denies untrusted apps several global /proc
//     files. proot-distro papers over the holes by bind-mounting *static* fake
//     files over /proc/stat, /proc/loadavg, /proc/uptime, /proc/version and
//     /proc/vmstat (see its sysdata.py). Those files parse perfectly and never
//     change, so a naive collector reports 0 % CPU and a frozen load average
//     rather than an error.
//   - /proc/net is denied outright on Android 10+ and is *not* faked, so the
//     read simply fails.
//
// The rule followed here is that a counter which cannot be measured must be
// reported as unavailable, never as zero. Each source therefore returns an
// explicit ok flag, and the sampler falls back to a sysfs equivalent where one
// exists.
package metrics

import (
	"bufio"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
)

type cpuTimes struct {
	busy  uint64
	total uint64
}

// procFakeCPUTotals are the totals produced by the static /proc/stat that
// proot-distro substitutes when Android denies the real file. They only
// sharpen the diagnostic message: the authoritative signal that the file is
// fake is that its counters do not advance between samples, which a real
// /proc/stat always does — even a fully idle CPU accrues idle jiffies.
const (
	procFakeCPUBusy  = 5517
	procFakeCPUTotal = 99059
)

// readCPUTimes parses the aggregate "cpu" line of /proc/stat. idle and iowait
// are excluded from busy so the result tracks actual work, not blocked time.
func readCPUTimes() (cpuTimes, error) { return readCPUTimesFrom("/proc/stat") }

func readCPUTimesFrom(path string) (cpuTimes, error) {
	f, err := os.Open(path)
	if err != nil {
		return cpuTimes{}, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 || fields[0] != "cpu" {
			continue
		}
		var out cpuTimes
		for i, raw := range fields[1:] {
			v, err := strconv.ParseUint(raw, 10, 64)
			if err != nil {
				continue
			}
			out.total += v
			// Index 3 is idle, index 4 is iowait.
			if i != 3 && i != 4 {
				out.busy += v
			}
		}
		return out, nil
	}
	return cpuTimes{}, sc.Err()
}

// isProotFake reports whether these totals are the ones baked into
// proot-distro's stand-in /proc/stat.
func (c cpuTimes) isProotFake() bool {
	return c.busy == procFakeCPUBusy && c.total == procFakeCPUTotal
}

type memInfo struct {
	TotalKB     uint64
	AvailableKB uint64
}

func readMemInfo() (memInfo, error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return memInfo{}, err
	}
	defer f.Close()

	var out memInfo
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, value, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "MemTotal":
			out.TotalKB = v
		case "MemAvailable":
			out.AvailableKB = v
		}
	}
	return out, sc.Err()
}

// procFakeLoadavg is the exact content proot-distro bind-mounts over
// /proc/loadavg when Android denies the real file. Unlike /proc/stat there is
// no derivative to check — a genuinely idle phone can legitimately report
// 0.00 three times — so the fake is recognised by its literal value, backed up
// by the staleness check in the sampler for any future version that picks
// different numbers.
const procFakeLoadavg = "0.12 0.07 0.02 2/165 765"

// readLoadAvg returns the three load figures plus the raw file content, which
// the caller uses to notice a value that never changes.
func readLoadAvg() (load [3]float32, raw string, ok bool) {
	return readLoadAvgFrom("/proc/loadavg")
}

func readLoadAvgFrom(path string) (load [3]float32, raw string, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return load, "", false
	}
	raw = strings.TrimSpace(string(data))
	if raw == procFakeLoadavg {
		return load, raw, false
	}

	fields := strings.Fields(raw)
	if len(fields) < 3 {
		return load, raw, false
	}
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseFloat(fields[i], 32)
		if err != nil {
			return load, raw, false
		}
		load[i] = float32(v)
	}
	return load, raw, true
}

type netCounters struct {
	RxBytes uint64
	TxBytes uint64
}

// netSource names where the interface counters were obtained, for the
// diagnostics endpoint.
type netSource string

const (
	netSourceNone     netSource = ""
	netSourceProcNet  netSource = "/proc/net/dev"
	netSourceSelfNet  netSource = "/proc/self/net/dev"
	netSourceSysclass netSource = "/sys/class/net/*/statistics"
	netSourceNetlink  netSource = "netlink RTM_GETLINK"
)

// netProbe is one way to obtain the interface counters.
type netProbe struct {
	source netSource
	read   func() (netCounters, error)
}

// netProbes lists every source, cheapest and most conventional first.
//
// /proc/net/dev is denied to untrusted apps from Android 10 onwards.
// /proc/self/net/dev exposes the same data through the caller's own procfs
// entry, which carries a different SELinux label and is sometimes still
// permitted. Both the sysfs counters and the netlink dump then bypass procfs
// entirely — on a device where /proc/net is denied, one of those two is the only
// way to measure traffic at all. All four count the same bytes, so switching
// between them mid-run would distort a single interval and nothing more.
func netProbes() []netProbe {
	return []netProbe{
		{netSourceProcNet, func() (netCounters, error) { return readNetDev("/proc/net/dev") }},
		{netSourceSelfNet, func() (netCounters, error) { return readNetDev("/proc/self/net/dev") }},
		{netSourceSysclass, readNetSysfs},
		{netSourceNetlink, readNetNetlink},
	}
}

// readNetCounters sums every interface except loopback.
//
// preferred is the source that worked last time; it is tried first so a device
// where the earlier ones are denied does not repeat their failures every tick.
// skipNetlink drops the netlink probe entirely, which the sampler sets while
// backing off: a netlink socket the kernel does not answer costs two seconds of a
// three-second interval, and asking again every tick spends most of the budget on
// a source that has already said no.
func readNetCounters(preferred netSource, skipNetlink bool) (netCounters, netSource, error) {
	probes := netProbes()
	if skipNetlink {
		probes = slices.DeleteFunc(probes, func(p netProbe) bool { return p.source == netSourceNetlink })
	}
	if i := slices.IndexFunc(probes, func(p netProbe) bool { return p.source == preferred }); i > 0 {
		probes[0], probes[i] = probes[i], probes[0]
	}

	var firstErr error
	for _, probe := range probes {
		out, err := probe.read()
		if err == nil {
			return out, probe.source, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = errors.New("no network counter source is available")
	}
	return netCounters{}, netSourceNone, firstErr
}

// readNetDev parses a /proc/net/dev-formatted file. A file that opens but
// yields no interface is treated as a failure so the caller keeps looking.
func readNetDev(path string) (netCounters, error) {
	f, err := os.Open(path)
	if err != nil {
		return netCounters{}, err
	}
	defer f.Close()

	var (
		out   netCounters
		found bool
	)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue // the two header lines
		}
		if isLoopback(strings.TrimSpace(name)) {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		out.RxBytes += rx
		out.TxBytes += tx
		found = true
	}
	if err := sc.Err(); err != nil {
		return netCounters{}, err
	}
	if !found {
		return netCounters{}, os.ErrNotExist
	}
	return out, nil
}

// sysfsNetInterface is one interface's outcome, so the diagnostics can say which
// interface failed and why rather than only that none worked.
type sysfsNetInterface struct {
	Name   string
	Rx, Tx uint64
	Err    error
}

// probeNetSysfs reads every interface's counters under /sys/class/net. The
// returned error is the directory listing's; per-interface failures are on the
// individual results.
func probeNetSysfs() ([]sysfsNetInterface, error) {
	dir, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return nil, err
	}

	out := make([]sysfsNetInterface, 0, len(dir))
	for _, entry := range dir {
		if isLoopback(entry.Name()) {
			continue
		}
		base := "/sys/class/net/" + entry.Name() + "/statistics/"
		result := sysfsNetInterface{Name: entry.Name()}
		rx, errRx := readUint(base + "rx_bytes")
		tx, errTx := readUint(base + "tx_bytes")
		switch {
		case errRx != nil:
			result.Err = errRx
		case errTx != nil:
			result.Err = errTx
		default:
			result.Rx, result.Tx = rx, tx
		}
		out = append(out, result)
	}
	return out, nil
}

// readNetSysfs sums the per-interface byte counters exposed under
// /sys/class/net, which survive the /proc/net restriction on some builds.
func readNetSysfs() (netCounters, error) {
	interfaces, err := probeNetSysfs()
	if err != nil {
		return netCounters{}, err
	}

	var (
		out   netCounters
		found bool
	)
	for _, iface := range interfaces {
		if iface.Err != nil {
			continue
		}
		out.RxBytes += iface.Rx
		out.TxBytes += iface.Tx
		found = true
	}
	if !found {
		return netCounters{}, errors.New("no interface under /sys/class/net has readable statistics")
	}
	return out, nil
}

func isLoopback(name string) bool { return name == "lo" }

func readUint(path string) (uint64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
}
