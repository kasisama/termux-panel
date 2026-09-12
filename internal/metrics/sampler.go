package metrics

import (
	"context"
	"errors"
	"log"
	"math"
	"runtime"
	"sync"
	"time"
)

// Sample is one point in time.
//
// Fields are sized deliberately: a day of history at a three-second cadence is
// ~29 000 of these, so every pointer would be a separate heap object and every
// float64 four wasted bytes. Rates and temperatures carry far more precision in
// float32 than the underlying counters actually have.
//
// The Has* flags exist because zero is a legitimate value for all of these:
// an idle phone really does report 0 % CPU and no traffic. Without them a
// counter Android refuses to expose is indistinguishable from a quiet system.
// They sit in the padding the struct already had, so they cost nothing — see
// TestSampleSizeBudget.
type Sample struct {
	TS         int64      `json:"ts"` // unix milliseconds
	CPUPercent float32    `json:"cpu_percent"`
	MemPercent float32    `json:"mem_percent"`
	MemTotal   uint64     `json:"mem_total"`
	MemAvail   uint64     `json:"mem_avail"`
	DiskTotal  uint64     `json:"disk_total"`
	DiskFree   uint64     `json:"disk_free"`
	RxBps      float32    `json:"rx_bps"`
	TxBps      float32    `json:"tx_bps"`
	Load       [3]float32 `json:"load"`
	CPUTempC   float32    `json:"cpu_temp_c"`
	HasCPUTemp bool       `json:"has_cpu_temp"`
	HasCPU     bool       `json:"has_cpu"`
	HasLoad    bool       `json:"has_load"`
	HasNet     bool       `json:"has_net"`
	Battery    Battery    `json:"battery"`
}

// maxStoredSamples bounds the ring buffer regardless of the configured window.
// At 3 s intervals a 24 h window is 28 800 points; beyond this the sampler
// keeps only every Nth point so memory stays flat on a phone.
const maxStoredSamples = 30000

// loadStaleWindow is how long /proc/loadavg must read byte-for-byte identical
// before it is declared frozen. The known proot substitute is recognised by its
// exact content, so this only has to catch a future version that picks
// different numbers; a real kernel changes the running-process and last-pid
// fields far more often than once a minute.
const loadStaleWindow = time.Minute

// cpuSource records which utilisation source works on this device, so the one
// that does not is only probed until that is established.
type cpuSource uint8

const (
	cpuSourceUnknown cpuSource = iota
	cpuSourceProcStat
	cpuSourceCPUIdle
)

// Sampler collects samples on a fixed interval, keeps a bounded history in
// memory, and fans each new sample out to SSE subscribers. Nothing is written
// to disk: consumer flash has a limited write budget and a metrics daemon is
// the easiest way to spend it.
type Sampler struct {
	interval   time.Duration
	diskPath   string
	storeEvery int

	mu      sync.RWMutex
	ring    []Sample
	next    int
	filled  bool
	latest  Sample
	hasData bool
	seq     int
	sources sourceState
	timing  collectTiming

	subMu sync.Mutex
	subs  map[chan Sample]struct{}

	// Collector state. Only Run's goroutine touches these; anything a request
	// handler needs to see is copied into sources under mu.
	prevCPU       cpuTimes
	prevCPUStatic int
	cpuStatFake   bool
	cpuSrc        cpuSource

	prevIdle   cpuIdle
	prevIdleOK bool

	loadRaw      string
	loadStatic   int
	loadStaleAt  int
	loadReadable bool

	prevNet        netCounters
	prevNetOK      bool
	netSrc         netSource
	netErr         string
	netlinkSkip    int
	netlinkBackoff int

	prevAt     time.Time
	prevWallMS int64
}

// NewSampler builds a sampler for the given cadence and history depth.
func NewSampler(interval time.Duration, historyHours int, diskPath string) *Sampler {
	if interval <= 0 {
		interval = 3 * time.Second
	}
	if historyHours <= 0 {
		historyHours = 24
	}
	if diskPath == "" {
		diskPath = "/"
	}

	wanted := int(time.Duration(historyHours) * time.Hour / interval)
	if wanted < 1 {
		wanted = 1
	}
	storeEvery := 1
	if wanted > maxStoredSamples {
		storeEvery = (wanted + maxStoredSamples - 1) / maxStoredSamples
		wanted = maxStoredSamples
	}

	s := &Sampler{
		interval:   interval,
		diskPath:   diskPath,
		storeEvery: storeEvery,
		ring:       make([]Sample, wanted),
		subs:       make(map[chan Sample]struct{}),
	}
	s.loadStaleAt = max(int(loadStaleWindow/interval), 3)

	// Prime the deltas so the first real sample reports a meaningful rate.
	s.prevCPU, _ = readCPUTimes()
	if net, src, err := readNetCounters(netSourceNone, false); err == nil {
		s.prevNet, s.netSrc, s.prevNetOK = net, src, true
	}
	s.prevAt = time.Now()
	s.prevWallMS = s.prevAt.UnixMilli()
	return s
}

// stallDumpAfter is how many consecutive missed ticks trigger the goroutine
// dump. At the default three-second cadence that is roughly fifteen seconds of
// silence — long past any legitimately slow read.
const stallDumpAfter = 3

// stallReportAfter is how far behind the newest sample must be before the
// sources endpoint calls the sampler stalled, expressed in sampling intervals.
const stallReportAfter = 5

// Netlink backoff, counted in samples. A dump that never gets answered burns two
// seconds of every three-second interval, so once it has failed the probe is
// skipped for a while instead of being asked again immediately.
const (
	netlinkBackoffStart = 4
	netlinkBackoffMax   = 20
)

// Run samples until ctx is cancelled.
//
// Collection runs on its own goroutine, serialised by a one-slot channel, so a
// source that stops answering cannot take the ticker with it. Every source here
// is a read of a kernel interface that Android may refuse in an unusual way — a
// netlink request the SELinux policy drops gets no reply at all rather than an
// error — and a blocking read cannot be cancelled from Go. What this structure
// buys is that the stall is bounded in blast radius, reported, and self-healing:
// the moment the stuck read returns, sampling resumes on the next tick.
func (s *Sampler) Run(ctx context.Context) {
	ticks := make(chan struct{}, 1)
	go s.collectLoop(ctx, ticks)

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	missed := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			select {
			case ticks <- struct{}{}:
				missed = 0
			default:
				// The collector has not come back for the previous tick.
				missed++
				s.noteMissedTick()
				if missed == stallDumpAfter {
					s.dumpStall(missed)
				}
			}
		}
	}
}

// collectTiming is how long collection is taking and how often it did not
// finish in time. Guarded by the sampler's mutex; surfaced through Self so the
// cost of a sample — and a source that has to time out — is visible instead of
// having to be inferred from the panel going quiet.
type collectTiming struct {
	collected int64
	last      time.Duration
	max       time.Duration
	missed    int64
	// suspended is wall-clock time the process demonstrably did not run for. On a
	// phone that is the single most likely reason samples stop arriving, and it
	// needs a completely different fix from a slow source: hold a wake lock.
	suspendedMS     int64
	lastSuspendedMS int64
}

func (s *Sampler) noteCollected(took time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.timing.collected++
	s.timing.last = took
	if took > s.timing.max {
		s.timing.max = took
	}
}

func (s *Sampler) noteMissedTick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.timing.missed++
}

// noteGap records wall-clock time that the monotonic clock did not see, which is
// time the process was not scheduled at all. Anything under one interval is
// ordinary jitter.
func (s *Sampler) noteGap(mono, wall float64) {
	suspended := wall - mono
	if suspended <= s.interval.Seconds() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.timing.suspendedMS += int64(suspended * 1000)
	s.timing.lastSuspendedMS = int64(suspended * 1000)
}

func (s *Sampler) collectLoop(ctx context.Context, ticks <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			start := time.Now()
			s.collect()
			s.noteCollected(time.Since(start))
		}
	}
}

// dumpStall logs every goroutine's stack once a collection has been in flight
// for several intervals. A read that is stuck in the kernel cannot be
// interrupted, so the stack is the only thing that names which source stopped
// answering — the difference between "the panel silently froze" and a labelled
// trace in the log.
func (s *Sampler) dumpStall(missed int) {
	buf := make([]byte, 1<<16)
	n := runtime.Stack(buf, true)
	log.Printf("metrics: a sample has been collecting for more than %s (%d ticks missed); "+
		"a kernel read is not returning. sampling resumes by itself if it ever does. "+
		"goroutine dump follows:\n%s",
		time.Duration(missed)*s.interval, missed, buf[:n])
}

func (s *Sampler) collect() {
	now := time.Now()

	// Two clocks, because they answer different questions. Go's monotonic clock
	// (CLOCK_MONOTONIC) does not advance while the whole system is suspended; the
	// wall clock does. The difference is therefore exactly how long the process
	// was not running, which is the only way from inside to tell "a source was
	// slow" apart from "nothing ran at all".
	mono := now.Sub(s.prevAt).Seconds()
	if mono <= 0 {
		mono = s.interval.Seconds()
	}
	wall := mono
	if s.prevWallMS > 0 {
		// max of the two, so a wall clock stepped backwards by NTP cannot produce
		// a negative interval.
		if gap := float64(now.UnixMilli()-s.prevWallMS) / 1000; gap > wall {
			wall = gap
		}
	}

	sample := Sample{TS: now.UnixMilli()}
	var cost collectCost

	// CPU gets the monotonic interval: the sysfs idle counters do not accrue while
	// the CPU is powered down, so the capacity they are compared against is the
	// time the CPU was actually running.
	cost.cpu = timed(func() { s.collectCPU(&sample, mono) })
	cost.load = timed(func() { s.collectLoad(&sample) })
	cost.mem = timed(func() { s.collectMem(&sample) })
	// Network gets wall-clock: byte counters accumulate in real time.
	cost.net = timed(func() { s.collectNet(&sample, wall) })
	cost.disk = timed(func() { sample.DiskTotal, sample.DiskFree = diskUsage(s.diskPath) })
	cost.temp = timed(func() { sample.CPUTempC, sample.HasCPUTemp = cpuTemp() })
	cost.battery = timed(func() { sample.Battery = readBattery() })

	s.prevAt, s.prevWallMS = now, now.UnixMilli()

	s.store(sample)
	s.publishSources(sample, cost)
	s.noteGap(mono, wall)
	s.broadcast(sample)
}

// timed runs f and reports how long it took, so the cost of a sample can be
// attributed to a source instead of only totalled. Under proot every read is a
// ptrace-intercepted syscall and one source occasionally costing seconds is
// invisible in the total.
func timed(f func()) time.Duration {
	start := time.Now()
	f()
	return time.Since(start)
}

// collectCPU prefers /proc/stat and falls back to the sysfs cpuidle counters.
//
// A real /proc/stat always advances — even a fully idle CPU accrues idle
// jiffies — so a delta of zero means the file is the static stand-in
// proot-distro mounts when Android denies the real one. Two such reads in a row
// latch the fallback, and the seeding read below means the switch costs no
// bogus sample.
func (s *Sampler) collectCPU(sample *Sample, elapsed float64) {
	if s.cpuSrc != cpuSourceCPUIdle {
		cpu, err := readCPUTimes()
		if err == nil && cpu.total > s.prevCPU.total && cpu.busy >= s.prevCPU.busy {
			dTotal := cpu.total - s.prevCPU.total
			dBusy := cpu.busy - s.prevCPU.busy
			s.prevCPU = cpu
			s.prevCPUStatic = 0
			s.cpuStatFake = false
			s.cpuSrc = cpuSourceProcStat
			sample.CPUPercent = clampPercent(float64(dBusy) / float64(dTotal) * 100)
			sample.HasCPU = true
			return
		}
		// A failed read leaves prevCPU alone: overwriting it with the zero value
		// would make the next successful read look like a full-load interval.
		if err == nil {
			s.prevCPU = cpu
			s.cpuStatFake = cpu.isProotFake()
		}
		s.prevCPUStatic++
		if s.prevCPUStatic >= 2 {
			s.cpuSrc = cpuSourceCPUIdle
		}
	}

	idle, ok := readCPUIdle()
	if !ok {
		s.prevIdle, s.prevIdleOK = cpuIdle{}, false
		return
	}
	if s.prevIdleOK {
		if pct, ok := idle.utilisation(s.prevIdle, elapsed); ok {
			sample.CPUPercent = pct
			sample.HasCPU = true
			s.cpuSrc = cpuSourceCPUIdle
		}
	}
	s.prevIdle, s.prevIdleOK = idle, true
}

func (s *Sampler) collectLoad(sample *Sample) {
	load, raw, ok := readLoadAvg()
	s.loadReadable = raw != ""

	switch {
	case raw == "":
		s.loadStatic = s.loadStaleAt // unreadable counts as unusable immediately
	case raw == s.loadRaw:
		s.loadStatic++
	default:
		s.loadStatic = 0
	}
	s.loadRaw = raw

	if !ok || s.loadStatic >= s.loadStaleAt {
		return
	}
	sample.Load, sample.HasLoad = load, true
}

func (s *Sampler) collectMem(sample *Sample) {
	mem, err := readMemInfo()
	if err != nil || mem.TotalKB == 0 {
		return
	}
	sample.MemTotal = mem.TotalKB * 1024
	sample.MemAvail = mem.AvailableKB * 1024
	sample.MemPercent = clampPercent(float64(mem.TotalKB-mem.AvailableKB) / float64(mem.TotalKB) * 100)
}

// collectNet turns the interface byte counters into rates. Switching source
// mid-run reseeds instead of reporting a rate, because the sources do not share
// an origin.
//
// elapsed here is wall-clock rather than monotonic: the byte counters accumulate
// in real time, so if the process was not running for part of the interval the
// bytes still belong to the whole of it.
func (s *Sampler) collectNet(sample *Sample, elapsed float64) {
	skipNetlink := s.netlinkSkip > 0
	if skipNetlink {
		s.netlinkSkip--
	}

	net, src, err := readNetCounters(s.netSrc, skipNetlink)
	if err != nil {
		s.netSrc, s.netErr, s.prevNetOK = netSourceNone, err.Error(), false
		if errors.Is(err, errNetlinkNoReply) {
			s.backOffNetlink()
		}
		return
	}
	s.netErr = ""
	if src == netSourceNetlink {
		// It answered, so stop treating it as unreliable.
		s.netlinkBackoff, s.netlinkSkip = 0, 0
	}

	if src != s.netSrc || !s.prevNetOK {
		s.netSrc, s.prevNet, s.prevNetOK = src, net, true
		return
	}
	if net.RxBytes >= s.prevNet.RxBytes && net.TxBytes >= s.prevNet.TxBytes {
		sample.RxBps = float32(float64(net.RxBytes-s.prevNet.RxBytes) / elapsed)
		sample.TxBps = float32(float64(net.TxBytes-s.prevNet.TxBytes) / elapsed)
		sample.HasNet = true
	}
	s.prevNet = net
}

// backOffNetlink doubles how many samples the netlink probe is skipped for.
func (s *Sampler) backOffNetlink() {
	s.netlinkBackoff = min(max(s.netlinkBackoff*2, netlinkBackoffStart), netlinkBackoffMax)
	s.netlinkSkip = s.netlinkBackoff
}

func clampPercent(v float64) float32 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return float32(math.Round(v*10) / 10)
}
