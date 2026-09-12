package metrics

import (
	"fmt"
	"time"
)

// sourceState is the collector's view of which counters are actually working on
// this device. It is written under the sampler's mutex at the end of every
// collect so request handlers can read it without racing the collector.
type sourceState struct {
	cpuSrc      cpuSource
	cpuStatFake bool
	cpuOK       bool

	loadReadable bool
	loadFrozen   bool
	loadOK       bool

	netSrc      netSource
	netErr      string
	netOK       bool
	netlinkSkip int

	memOK     bool
	diskOK    bool
	tempOK    bool
	batteryOK bool
	// batteryLevel distinguishes a full reading from the thermal-zone fallback,
	// which yields a temperature but no charge percentage.
	batteryLevel bool

	cost collectCost
}

// collectCost is how long each source took in the most recent sample.
type collectCost struct {
	cpu, load, mem, net, disk, temp, battery time.Duration
}

// SourceStatus explains one row of the overview: where the number comes from,
// or why there is no number. The note is user-facing text, which is why it is
// written in the same language as the UI.
type SourceStatus struct {
	Metric string `json:"metric"`
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Path   string `json:"path"`
	Note   string `json:"note"`
	// TookMS is how long this source took in the last sample. A total of 350 ms
	// says nothing about which read to go and look at; this does.
	TookMS int64 `json:"took_ms"`
}

func (s *Sampler) publishSources(sample Sample, cost collectCost) {
	next := sourceState{
		cpuSrc:       s.cpuSrc,
		cpuStatFake:  s.cpuStatFake,
		cpuOK:        sample.HasCPU,
		loadReadable: s.loadReadable,
		loadFrozen:   s.loadStatic >= s.loadStaleAt,
		loadOK:       sample.HasLoad,
		netSrc:       s.netSrc,
		netErr:       s.netErr,
		netOK:        sample.HasNet,
		netlinkSkip:  s.netlinkSkip,
		memOK:        sample.MemTotal > 0,
		diskOK:       sample.DiskTotal > 0,
		tempOK:       sample.HasCPUTemp,
		batteryOK:    sample.Battery.Present,
		batteryLevel: sample.Battery.Percent >= 0,
		cost:         cost,
	}

	s.mu.Lock()
	s.sources = next
	s.mu.Unlock()
}

// Sources reports what the panel can and cannot measure here. It exists because
// the interesting failures on Android are silent: proot substitutes a static
// /proc/stat rather than an error, so without this the overview would show a
// plausible-looking 0 %.
func (s *Sampler) Sources() []SourceStatus {
	s.mu.RLock()
	st := s.sources
	latestTS, hasData := s.latest.TS, s.hasData
	suspendedMS := s.timing.suspendedMS
	s.mu.RUnlock()

	cpu := SourceStatus{Metric: "cpu", Label: "CPU 使用率", OK: st.cpuOK}
	switch {
	case st.cpuSrc == cpuSourceProcStat:
		cpu.Path = "/proc/stat"
	case st.cpuSrc == cpuSourceCPUIdle && st.cpuOK:
		cpu.Path = "/sys/devices/system/cpu/cpu*/cpuidle/state*/time"
		cpu.Note = "/proc/stat 是 proot 提供的静态假数据，已改用 sysfs 空闲时间反推"
	case st.cpuSrc == cpuSourceCPUIdle:
		cpu.Path = "/sys/devices/system/cpu/cpu*/cpuidle/state*/time"
		cpu.Note = "/proc/stat 是静态假数据，且内核未导出 cpuidle 计时，无法测量"
		if st.cpuStatFake {
			cpu.Note = "/proc/stat 是 proot-distro 的固定假文件（Android 拒绝了真实文件），" +
				"且内核未导出 cpuidle 计时，无法测量"
		}
	default:
		cpu.Note = "正在确认数据来源"
	}

	load := SourceStatus{Metric: "load", Label: "系统负载", OK: st.loadOK, Path: "/proc/loadavg"}
	switch {
	case st.loadOK:
	case !st.loadReadable:
		load.Note = "Android 拒绝读取 /proc/loadavg"
	case st.loadFrozen:
		load.Note = "读到的是 proot-distro 的固定假数据（0.12 0.07 0.02），没有可替代的数据源"
	default:
		load.Note = "暂无数据"
	}

	net := SourceStatus{Metric: "network", Label: "网络吞吐", OK: st.netOK, Path: string(st.netSrc)}
	switch {
	case st.netSrc == netSourceSelfNet:
		net.Note = "/proc/net/dev 被 Android 拒绝，改用 /proc/self/net/dev"
	case st.netSrc == netSourceSysclass:
		net.Note = "/proc/net 整体被 Android 拒绝，改用 sysfs 接口计数器"
	case st.netSrc == netSourceNetlink:
		net.Note = "/proc/net 和 sysfs 计数器都被 Android 拒绝，改用 netlink 直接问内核"
	case st.netlinkSkip > 0:
		net.Note = fmt.Sprintf("netlink 刚刚超时，正在退避 —— 还有 %d 个采样才会再试。"+
			"每次超时要占掉 2 秒采集时间，所以不会每个采样都问", st.netlinkSkip)
	case st.netSrc == netSourceNone:
		net.Note = "所有数据源都不可读：" + st.netErr
	}

	return []SourceStatus{
		samplerStatus(latestTS, hasData, s.interval, suspendedMS),
		withCost(cpu, st.cost.cpu),
		withCost(load, st.cost.load),
		withCost(net, st.cost.net),
		withCost(SourceStatus{Metric: "memory", Label: "内存", OK: st.memOK, Path: "/proc/meminfo"}, st.cost.mem),
		withCost(SourceStatus{Metric: "disk", Label: "磁盘", OK: st.diskOK, Path: s.diskPath}, st.cost.disk),
		withCost(SourceStatus{Metric: "cpu_temp", Label: "CPU 温度", OK: st.tempOK, Path: cpuTempSource(),
			Note: noteIf(!st.tempOK, "未找到可用的 CPU thermal zone")}, st.cost.temp),
		withCost(SourceStatus{Metric: "battery", Label: "电池", OK: st.batteryOK, Path: batteryTempSource(),
			Note: batteryNote(st)}, st.cost.battery),
	}
}

func withCost(status SourceStatus, took time.Duration) SourceStatus {
	status.TookMS = took.Milliseconds()
	return status
}

// samplerStatus reports whether samples are still arriving.
//
// This row exists because a frozen sampler is invisible from every other row: a
// read that stops answering leaves each metric reporting its last value, which
// looks like a very quiet phone rather than a stopped collector. Age of the
// newest sample is the one signal that distinguishes them — and the wall-versus-
// monotonic gap then distinguishes the two causes, which need different fixes.
func samplerStatus(latestTS int64, hasData bool, interval time.Duration, suspendedMS int64) SourceStatus {
	out := SourceStatus{Metric: "sampler", Label: "采样器", OK: true}
	if !hasData {
		out.Note = "还没有采到第一个样本"
		return out
	}

	age := time.Since(time.UnixMilli(latestTS))
	if age <= stallReportAfter*interval {
		return out
	}
	out.OK = false
	if suspendedMS > 0 {
		out.Note = fmt.Sprintf("已经 %s 没有新样本，而且检测到进程被系统挂起过 %s —— "+
			"手机灭屏后 CPU 被挂起了。在 Termux 里（不是 proot 里）执行 termux-wake-lock",
			age.Round(time.Second), (time.Duration(suspendedMS) * time.Millisecond).Round(time.Second))
		return out
	}
	out.Note = fmt.Sprintf("已经 %s 没有新样本 —— 某个内核接口的读取卡住了，"+
		"面板日志里有 goroutine 堆栈。卡住的调用一旦返回会自动恢复，无需重启",
		age.Round(time.Second))
	return out
}

// batteryNote explains the two partial states: nothing at all, or a temperature
// from the thermal subsystem with no charge level to go with it.
func batteryNote(st sourceState) string {
	switch {
	case !st.batteryOK:
		return "/sys/class/power_supply 不可读，也没有 type=battery 的 thermal zone"
	case st.batteryLevel:
		return ""
	default:
		return "/sys/class/power_supply 被 Android 拒绝，只能从 thermal zone 读到电池温度，读不到电量"
	}
}

func noteIf(cond bool, note string) string {
	if cond {
		return note
	}
	return ""
}
