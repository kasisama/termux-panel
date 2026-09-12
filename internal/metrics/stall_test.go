package metrics

import (
	"strings"
	"testing"
	"time"
)

// TestSamplerStatusReportsAStall covers the failure that prompted this row: a
// kernel read stopped returning, so every other metric kept reporting its last
// value and the panel looked like a very quiet phone instead of a stopped one.
func TestSamplerStatusReportsAStall(t *testing.T) {
	const interval = 3 * time.Second
	now := time.Now()

	fresh := samplerStatus(now.Add(-interval).UnixMilli(), true, interval, 0)
	if !fresh.OK {
		t.Errorf("a sample one interval old was called stalled: %q", fresh.Note)
	}

	stalled := samplerStatus(now.Add(-stallReportAfter*interval-time.Second).UnixMilli(), true, interval, 0)
	if stalled.OK {
		t.Error("a sample older than the stall window was accepted as current")
	}
	if !strings.Contains(stalled.Note, "堆栈") {
		t.Errorf("the stall note should point at the goroutine dump, got %q", stalled.Note)
	}

	// A recorded suspension changes the diagnosis, and with it the fix: no stack
	// will name a source, because nothing was running to be stuck in.
	suspended := samplerStatus(now.Add(-time.Minute).UnixMilli(), true, interval, 45_000)
	if suspended.OK {
		t.Error("a minute-old sample was accepted as current")
	}
	if !strings.Contains(suspended.Note, "termux-wake-lock") {
		t.Errorf("a suspended process should be told to hold a wake lock, got %q", suspended.Note)
	}

	// Before the first sample there is nothing wrong yet — saying otherwise would
	// make every fresh start look broken for three seconds.
	empty := samplerStatus(0, false, interval, 0)
	if !empty.OK {
		t.Errorf("an empty sampler was reported as stalled: %q", empty.Note)
	}
}

func TestChooseCPUZonesPrefersKernelAggregates(t *testing.T) {
	// The shape a Qualcomm phone actually presents: a sensor per core plus the
	// per-cluster maxima the kernel already computes.
	candidates := []thermalCandidate{
		{path: "/cpu-0-0-usr", kind: "cpu-0-0-usr"},
		{path: "/cpu-0-1-usr", kind: "cpu-0-1-usr"},
		{path: "/cpu-1-0-usr", kind: "cpu-1-0-usr"},
		{path: "/cpu-0-max-step", kind: "cpu-0-max-step"},
		{path: "/cpu-1-max-step", kind: "cpu-1-max-step"},
	}

	got := chooseCPUZones(candidates)
	want := []string{"/cpu-0-max-step", "/cpu-1-max-step"}
	if len(got) != len(want) {
		t.Fatalf("chose %v, want only the two cluster maxima %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("chose[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestChooseCPUZonesCapsIndividualSensors(t *testing.T) {
	var candidates []thermalCandidate
	for i := range maxCPUZones + 5 {
		candidates = append(candidates, thermalCandidate{
			path: "/cpu" + string(rune('a'+i)),
			kind: "cpu-sensor",
		})
	}

	if got := chooseCPUZones(candidates); len(got) != maxCPUZones {
		t.Errorf("chose %d zones, want the cap of %d — reading every sensor every "+
			"interval is work the extra ones do not repay", len(got), maxCPUZones)
	}
	if got := chooseCPUZones(nil); got != nil {
		t.Errorf("chose %v from no candidates, want nil", got)
	}
}
