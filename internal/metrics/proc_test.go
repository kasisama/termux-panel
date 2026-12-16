package metrics

import (
	"os"
	"path/filepath"
	"testing"
)

// procFakeStat is the exact /proc/stat content proot-distro bind-mounts when
// Android denies the real file. It is reproduced here so a change to the
// detection constants cannot quietly stop recognising it.
const procFakeStat = `cpu  1957 0 2877 93280 262 342 254 87 0 0
cpu0 31 0 226 12027 82 10 4 9 0 0
intr 127541 38 290 0 0 0 0 4
ctxt 140223
btime 1680020856
processes 772
procs_running 2
procs_blocked 0
`

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
	return path
}

func TestOppoPackTemp(t *testing.T) {
	t.Setenv("PANEL_BATTERY_TEMP_UNIT", "deciC")
	for raw, want := range map[string]float32{"317\n": 31.7, "200": 20, "189": 18.9, "0": 0, "-20": -2} {
		if got, ok := readPackTemp(writeTemp(t, "temp", raw)); !ok || got != want {
			t.Errorf("raw %q: got %v, %v; want %v", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"", "unknown", "-40000"} {
		if _, ok := readPackTemp(writeTemp(t, "temp", raw)); ok {
			t.Errorf("accepted invalid temperature %q", raw)
		}
	}
}

func TestReadCPUTimesExcludesIdleAndIowait(t *testing.T) {
	// user=10 nice=20 system=30 idle=40 iowait=50 irq=60 softirq=70 steal=80
	path := writeTemp(t, "stat", "cpu  10 20 30 40 50 60 70 80\ncpu0 1 1 1 1 1\n")

	got, err := readCPUTimesFrom(path)
	if err != nil {
		t.Fatalf("readCPUTimesFrom: %v", err)
	}
	if want := uint64(360); got.total != want {
		t.Errorf("total = %d, want %d", got.total, want)
	}
	// Everything except idle (40) and iowait (50).
	if want := uint64(270); got.busy != want {
		t.Errorf("busy = %d, want %d", got.busy, want)
	}
}

// TestProotFakeStatIsRecognised is the regression test for the reported bug:
// the panel showed 0 % CPU forever because this file parses perfectly and never
// changes.
func TestProotFakeStatIsRecognised(t *testing.T) {
	got, err := readCPUTimesFrom(writeTemp(t, "stat", procFakeStat))
	if err != nil {
		t.Fatalf("readCPUTimesFrom: %v", err)
	}
	if !got.isProotFake() {
		t.Errorf("proot's static /proc/stat not recognised: busy=%d total=%d, want busy=%d total=%d",
			got.busy, got.total, procFakeCPUBusy, procFakeCPUTotal)
	}

	real, err := readCPUTimesFrom(writeTemp(t, "stat", "cpu  10 20 30 40 50 60 70 80\n"))
	if err != nil {
		t.Fatalf("readCPUTimesFrom: %v", err)
	}
	if real.isProotFake() {
		t.Error("a real /proc/stat was misidentified as proot's fake")
	}
}

func TestReadLoadAvgRejectsProotFake(t *testing.T) {
	_, raw, ok := readLoadAvgFrom(writeTemp(t, "loadavg", procFakeLoadavg+"\n"))
	if ok {
		t.Error("proot's static loadavg was accepted as a real reading")
	}
	if raw != procFakeLoadavg {
		t.Errorf("raw = %q, want %q so the sampler can compare it", raw, procFakeLoadavg)
	}
}

func TestReadLoadAvgParses(t *testing.T) {
	load, _, ok := readLoadAvgFrom(writeTemp(t, "loadavg", "1.25 0.50 0.10 3/412 9981\n"))
	if !ok {
		t.Fatal("a well-formed loadavg was rejected")
	}
	if load != [3]float32{1.25, 0.5, 0.1} {
		t.Errorf("load = %v, want [1.25 0.5 0.1]", load)
	}
}

func TestReadLoadAvgRejectsGarbage(t *testing.T) {
	for _, content := range []string{"", "nonsense\n", "1.0 2.0\n"} {
		if _, _, ok := readLoadAvgFrom(writeTemp(t, "loadavg", content)); ok {
			t.Errorf("accepted unusable loadavg content %q", content)
		}
	}
}

func TestReadNetDevSumsEveryInterfaceButLoopback(t *testing.T) {
	const content = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1000       10    0    0    0     0          0         0     1000      10    0    0    0     0       0          0
 wlan0:  500        5    0    0    0     0          0         0      200       2    0    0    0     0       0          0
rmnet0:   40        1    0    0    0     0          0         0       10       1    0    0    0     0       0          0
`
	got, err := readNetDev(writeTemp(t, "dev", content))
	if err != nil {
		t.Fatalf("readNetDev: %v", err)
	}
	if got.RxBytes != 540 || got.TxBytes != 210 {
		t.Errorf("got rx=%d tx=%d, want rx=540 tx=210 (loopback excluded)", got.RxBytes, got.TxBytes)
	}
}

// TestReadNetDevRejectsHeaderOnlyFile matters because the fallback chain keys
// off the error: a file that opens but describes no interface must not be
// mistaken for a working source.
func TestReadNetDevRejectsHeaderOnlyFile(t *testing.T) {
	const headerOnly = "Inter-|   Receive        |  Transmit\n face |bytes packets\n"
	if _, err := readNetDev(writeTemp(t, "dev", headerOnly)); err == nil {
		t.Error("a /proc/net/dev with no interfaces was accepted")
	}
	if _, err := readNetDev(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("a missing file was accepted")
	}
}

func TestCPUIdleUtilisation(t *testing.T) {
	// Four cores, one second: 4 000 000 µs of capacity. 1 000 000 µs idle is a
	// quarter idle, so three quarters busy.
	prev := cpuIdle{usec: 10_000_000, cpus: 4}
	now := cpuIdle{usec: 11_000_000, cpus: 4}

	got, ok := now.utilisation(prev, 1)
	if !ok {
		t.Fatal("utilisation refused a comparable pair")
	}
	if got != 75 {
		t.Errorf("utilisation = %v, want 75", got)
	}
}

func TestCPUIdleUtilisationRefusesIncomparablePairs(t *testing.T) {
	base := cpuIdle{usec: 10_000_000, cpus: 4}

	cases := map[string]struct {
		now, prev cpuIdle
		elapsed   float64
	}{
		"no previous reading": {cpuIdle{usec: 1, cpus: 4}, cpuIdle{}, 1},
		"core count changed":  {cpuIdle{usec: 11_000_000, cpus: 8}, base, 1},
		"counter went back":   {cpuIdle{usec: 9_000_000, cpus: 4}, base, 1},
		"no elapsed time":     {cpuIdle{usec: 11_000_000, cpus: 4}, base, 0},
	}
	for name, c := range cases {
		if _, ok := c.now.utilisation(c.prev, c.elapsed); ok {
			t.Errorf("%s: utilisation reported a value it cannot know", name)
		}
	}
}

// TestCPUIdleUtilisationClampsBusyCores covers a core coming back online: its
// frozen counter makes idle look impossibly small, which must clamp at 100 %
// rather than overflow the chart.
func TestCPUIdleUtilisationClampsBusyCores(t *testing.T) {
	got, ok := cpuIdle{usec: 10_000_000, cpus: 4}.utilisation(cpuIdle{usec: 10_000_000, cpus: 4}, 1)
	if !ok {
		t.Fatal("utilisation refused a comparable pair")
	}
	if got != 100 {
		t.Errorf("utilisation = %v, want 100 for zero idle time", got)
	}
}

func TestParseCPUList(t *testing.T) {
	cases := map[string][]int{
		"0-7\n":   {0, 1, 2, 3, 4, 5, 6, 7},
		"0-3,6-7": {0, 1, 2, 3, 6, 7},
		"2":       {2},
		"0,2,4":   {0, 2, 4},
		"":        nil,
		"7-0":     nil, // reversed range: a corrupt read, not a CPU set
		"garbage": nil,
	}
	for in, want := range cases {
		got := parseCPUList(in)
		if len(got) != len(want) {
			t.Errorf("parseCPUList(%q) = %v, want %v", in, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("parseCPUList(%q) = %v, want %v", in, got, want)
				break
			}
		}
	}
}
