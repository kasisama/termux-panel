package metrics

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"unsafe"
)

// SelfUsage describes the panel's own footprint. It is surfaced in the UI
// because "how much does the panel itself cost" is the first thing you want to
// know when the box has 6 GB shared with Android.
type SelfUsage struct {
	RSSBytes       uint64 `json:"rss_bytes"`
	HeapAllocBytes uint64 `json:"heap_alloc_bytes"`
	HeapSysBytes   uint64 `json:"heap_sys_bytes"`
	Goroutines     int    `json:"goroutines"`
	HistoryPoints  int    `json:"history_points"`
	HistoryBytes   int    `json:"history_bytes"`

	// Collection timing. This is here because the cost of a sample is invisible
	// otherwise, and on this platform it is the diagnostic that matters: a source
	// that has to time out shows up as a slow sample long before anything else
	// notices, and a source that hangs shows up as missed ticks.
	SamplesTotal int64 `json:"samples_total"`
	SampleLastMS int64 `json:"sample_last_ms"`
	SampleMaxMS  int64 `json:"sample_max_ms"`
	TicksMissed  int64 `json:"ticks_missed"`
	// SuspendedMS is wall-clock time the process did not run for, which is a
	// different fault from a slow source and needs a different fix.
	SuspendedMS     int64 `json:"suspended_ms"`
	LastSuspendedMS int64 `json:"last_suspended_ms"`
}

// selfRSS reads the resident set size from /proc/self/statm, whose second
// field is the resident page count.
func selfRSS() uint64 {
	raw, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 2 {
		return 0
	}
	pages, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return pages * uint64(os.Getpagesize())
}

// Self reports the panel's current resource usage.
func (s *Sampler) Self() SelfUsage {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	s.mu.RLock()
	points := len(s.ring)
	timing := s.timing
	s.mu.RUnlock()

	return SelfUsage{
		RSSBytes:        selfRSS(),
		HeapAllocBytes:  ms.HeapAlloc,
		HeapSysBytes:    ms.HeapSys,
		Goroutines:      runtime.NumGoroutine(),
		HistoryPoints:   points,
		HistoryBytes:    points * int(unsafe.Sizeof(Sample{})),
		SamplesTotal:    timing.collected,
		SampleLastMS:    timing.last.Milliseconds(),
		SampleMaxMS:     timing.max.Milliseconds(),
		TicksMissed:     timing.missed,
		SuspendedMS:     timing.suspendedMS,
		LastSuspendedMS: timing.lastSuspendedMS,
	}
}
