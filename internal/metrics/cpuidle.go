package metrics

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// cpuIdle is a snapshot of cumulative idle residency, summed over every idle
// state of every online CPU.
type cpuIdle struct {
	usec uint64
	cpus int
}

// readCPUIdle is the fallback CPU utilisation source for devices where
// /proc/stat is unreadable — Android denies it to untrusted apps, and what
// proot-distro substitutes is a static file whose counters never move.
//
// The kernel's cpuidle framework accounts the time each core spends in each
// idle state, in microseconds, under sysfs rather than procfs, so it is
// normally still readable. Busy time is then the complement: a core that was
// not idle was working. This is coarser than /proc/stat — there is no
// user/system split, and time spent in WFI without entering a formal idle state
// counts as busy — but it tracks real load, which a frozen counter does not.
func readCPUIdle() (cpuIdle, bool) {
	cpus := onlineCPUs()
	if len(cpus) == 0 {
		return cpuIdle{}, false
	}

	var out cpuIdle
	for _, n := range cpus {
		states, err := filepath.Glob("/sys/devices/system/cpu/cpu" + strconv.Itoa(n) + "/cpuidle/state*/time")
		if err != nil || len(states) == 0 {
			continue
		}
		var contributed bool
		for _, path := range states {
			if v, err := readUint(path); err == nil {
				out.usec += v
				contributed = true
			}
		}
		if contributed {
			out.cpus++
		}
	}
	return out, out.cpus > 0
}

// utilisation converts two idle snapshots into a busy percentage over elapsed
// seconds. It reports false whenever the pair cannot be compared: a different
// number of contributing cores (hotplug), a counter that went backwards, or an
// interval too short to divide by.
func (c cpuIdle) utilisation(prev cpuIdle, elapsed float64) (float32, bool) {
	if prev.cpus == 0 || c.cpus != prev.cpus || elapsed <= 0 {
		return 0, false
	}
	if c.usec < prev.usec {
		return 0, false
	}
	capacity := elapsed * 1e6 * float64(c.cpus)
	if capacity <= 0 {
		return 0, false
	}
	idleFraction := float64(c.usec-prev.usec) / capacity
	return clampPercent((1 - idleFraction) * 100), true
}

// onlineCPUs parses /sys/devices/system/cpu/online ("0-3,6-7"). If that file is
// unreadable the CPU directories are enumerated instead, which over-counts a
// core that is currently offline — its idle counter is frozen, so it would
// register as fully busy. Preferring the explicit list keeps that to the
// interval in which a core is actually hotplugged.
func onlineCPUs() []int {
	if raw, err := os.ReadFile("/sys/devices/system/cpu/online"); err == nil {
		if list := parseCPUList(string(raw)); len(list) > 0 {
			return list
		}
	}

	dirs, err := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*")
	if err != nil {
		return nil
	}
	var out []int
	for _, dir := range dirs {
		n, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(dir), "cpu"))
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	return out
}

// parseCPUList expands the kernel's "0-3,6,8-9" range notation.
func parseCPUList(raw string) []int {
	var out []int
	for _, part := range strings.Split(strings.TrimSpace(raw), ",") {
		lo, hi, isRange := strings.Cut(part, "-")
		start, err := strconv.Atoi(strings.TrimSpace(lo))
		if err != nil {
			continue
		}
		end := start
		if isRange {
			if end, err = strconv.Atoi(strings.TrimSpace(hi)); err != nil {
				continue
			}
		}
		// A reversed or absurd range is a corrupt read, not a CPU set.
		if end < start || end-start > 1024 {
			continue
		}
		for n := start; n <= end; n++ {
			out = append(out, n)
		}
	}
	return out
}
