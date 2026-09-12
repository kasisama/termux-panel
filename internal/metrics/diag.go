package metrics

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// diagInterval is how long the probe waits before re-reading a counter to see
// whether it moves. Long enough that a real kernel counter must have advanced,
// short enough to keep the command instant.
const diagInterval = 1200 * time.Millisecond

// Diagnose probes every source the sampler uses and writes a readable report.
//
// This exists because the failure modes on Android are silent. proot-distro
// bind-mounts static stand-ins over the /proc files Android denies, so they
// open, parse, and lie; /proc/net is denied outright and simply fails. Rather
// than guess which applies to a given phone, run this on the phone.
func Diagnose(w io.Writer, diskPath string) {
	if diskPath == "" {
		diskPath = "/"
	}
	fmt.Fprintf(w, "termux-panel 指标数据源自检\n")
	fmt.Fprintf(w, "间隔 %s 采两次，看计数器是否真的在动\n\n", diagInterval)

	diagCPU(w)
	diagLoad(w)
	diagMemory(w)
	diagNetwork(w)
	diagDisk(w, diskPath)
	diagThermal(w)
	diagBattery(w)
	diagFakedFiles(w)
}

func diagCPU(w io.Writer) {
	section(w, "CPU 使用率")

	first, err1 := readCPUTimes()
	firstIdle, idleOK1 := readCPUIdle()
	time.Sleep(diagInterval)
	second, err2 := readCPUTimes()
	secondIdle, idleOK2 := readCPUIdle()

	switch {
	case err1 != nil || err2 != nil:
		bad(w, "/proc/stat", "读取失败：%v", firstErr(err1, err2))
	case second.total > first.total:
		good(w, "/proc/stat", "计数器在推进（+%d jiffies），使用率可用", second.total-first.total)
	case second.isProotFake():
		bad(w, "/proc/stat", "内容是 proot-distro 的固定假文件（busy=%d total=%d），"+
			"说明 Android 拒绝了真实的 /proc/stat", second.busy, second.total)
	default:
		bad(w, "/proc/stat", "两次读到完全相同的计数器（total=%d），是静态假数据", second.total)
	}

	switch {
	case !idleOK1 || !idleOK2:
		bad(w, "cpuidle", "/sys/devices/system/cpu/cpu*/cpuidle/state*/time 不可读，没有备用来源")
	case secondIdle.cpus != firstIdle.cpus:
		warn(w, "cpuidle", "两次读到的在线核心数不同（%d → %d），本次无法判断",
			firstIdle.cpus, secondIdle.cpus)
	default:
		pct, ok := secondIdle.utilisation(firstIdle, diagInterval.Seconds())
		if !ok {
			bad(w, "cpuidle", "%d 个核心的空闲计时没有推进，无法反推使用率", secondIdle.cpus)
			break
		}
		good(w, "cpuidle", "%d 个核心，空闲计时在推进，可反推使用率（此刻约 %.1f%%）",
			secondIdle.cpus, pct)
	}
	fmt.Fprintln(w)
}

func diagLoad(w io.Writer) {
	section(w, "系统负载")

	_, first, ok := readLoadAvg()
	time.Sleep(diagInterval)
	_, second, _ := readLoadAvg()

	switch {
	case first == "":
		bad(w, "/proc/loadavg", "读取失败（在 Android 上通常是 SELinux 拒绝了访问）")
	case first == procFakeLoadavg:
		bad(w, "/proc/loadavg", "内容正是 proot-distro 的固定假数据 %q，无可替代来源", first)
	case !ok:
		bad(w, "/proc/loadavg", "内容无法解析：%q", first)
	case first == second:
		warn(w, "/proc/loadavg", "两次内容完全相同 %q，可能是静态文件；面板会在持续 %s 不变后判定为不可用",
			first, loadStaleWindow)
	default:
		good(w, "/proc/loadavg", "内容在变化，负载可用（%q）", second)
	}
	fmt.Fprintln(w)
}

func diagMemory(w io.Writer) {
	section(w, "内存")
	mem, err := readMemInfo()
	switch {
	case err != nil:
		bad(w, "/proc/meminfo", "读取失败：%v", err)
	case mem.TotalKB == 0:
		bad(w, "/proc/meminfo", "没有解析到 MemTotal")
	default:
		good(w, "/proc/meminfo", "总量 %.1f GiB，可用 %.1f GiB",
			float64(mem.TotalKB)/(1024*1024), float64(mem.AvailableKB)/(1024*1024))
	}
	fmt.Fprintln(w)
}

func diagNetwork(w io.Writer) {
	section(w, "网络吞吐")

	for _, path := range []string{"/proc/net/dev", "/proc/self/net/dev"} {
		if c, err := readNetDev(path); err != nil {
			bad(w, path, "不可用：%v", err)
		} else {
			good(w, path, "可读，累计收 %d B / 发 %d B", c.RxBytes, c.TxBytes)
		}
	}

	// Reported per interface: knowing the directory lists but every statistics
	// file is denied is a different problem from the directory itself being gone.
	if interfaces, err := probeNetSysfs(); err != nil {
		bad(w, "/sys/class/net", "目录不可读：%v", err)
	} else if len(interfaces) == 0 {
		bad(w, "/sys/class/net", "目录可读但除 lo 之外没有接口")
	} else {
		var readable int
		for _, iface := range interfaces {
			if iface.Err == nil {
				readable++
				fmt.Fprintf(w, "    %-14s 收 %d B / 发 %d B\n", iface.Name, iface.Rx, iface.Tx)
			} else {
				fmt.Fprintf(w, "    %-14s %v\n", iface.Name, iface.Err)
			}
		}
		if readable > 0 {
			good(w, "/sys/class/net", "%d/%d 个接口的 statistics 可读", readable, len(interfaces))
		} else {
			bad(w, "/sys/class/net", "%d 个接口全部不可读", len(interfaces))
		}
	}

	start := time.Now()
	if c, err := readNetNetlink(); err != nil {
		bad(w, "netlink", "RTM_GETLINK 失败（耗时 %s）：%v", time.Since(start).Round(time.Millisecond), err)
	} else {
		good(w, "netlink", "可用（耗时 %s），累计收 %d B / 发 %d B",
			time.Since(start).Round(time.Millisecond), c.RxBytes, c.TxBytes)
	}

	first, src, err := readNetCounters(netSourceNone, false)
	if err != nil {
		bad(w, "结论", "所有来源都不可用，网络速率无法测量")
		fmt.Fprintln(w)
		return
	}
	time.Sleep(diagInterval)
	second, _, _ := readNetCounters(src, false)
	good(w, "结论", "将使用 %s；本次间隔内收 %d B / 发 %d B", src,
		second.RxBytes-first.RxBytes, second.TxBytes-first.TxBytes)
	fmt.Fprintln(w)
}

func diagDisk(w io.Writer, path string) {
	section(w, "磁盘")
	total, free := diskUsage(path)
	if total == 0 {
		bad(w, path, "statfs 失败或返回 0")
	} else {
		good(w, path, "总量 %.1f GiB，可用 %.1f GiB",
			float64(total)/(1<<30), float64(free)/(1<<30))
	}
	fmt.Fprintln(w)
}

func diagThermal(w io.Writer) {
	section(w, "CPU 温度")

	zones := ThermalZones()
	if len(zones) == 0 {
		bad(w, "/sys/class/thermal", "没有 thermal_zone 节点")
		fmt.Fprintln(w)
		return
	}

	roleMark := map[string]string{
		ZoneRoleCPUTemp:        "*",
		ZoneRoleBatteryTemp:    "T",
		ZoneRoleBatteryCurrent: "I",
		ZoneRoleBatteryCharge:  "%",
	}
	fmt.Fprintf(w, "  （* = 参与 CPU 温度取最大值，T = 电池温度，I = 电池电流，%% = 电池电量）\n")
	for _, zone := range zones {
		mark := roleMark[zone.Role]
		if mark == "" {
			mark = " "
		}
		if !zone.Readable {
			fmt.Fprintf(w, "  %s thermal_zone%-4d %-24s 不可读\n", mark, zone.Index, zone.Type)
			continue
		}
		fmt.Fprintf(w, "  %s thermal_zone%-4d %-24s raw=%-8d (%.1f°C)\n",
			mark, zone.Index, zone.Type, zone.Raw, zone.Celsius)
	}

	if n := cpuTempSourceCount(); n > 0 {
		v, _ := cpuTemp()
		good(w, "结论", "%d 个 CPU 传感器，当前最高 %.1f°C", n, v)
	} else {
		warn(w, "结论", "没有 zone 的 type 匹配 CPU 关键字且读数合理，温度显示为不可读")
	}
	fmt.Fprintf(w, "  注意：名字里带 vbat / ibat / bcl / soc 的 zone 报的不是温度 ——\n"+
		"  vbat 是电压阈值（固定值），ibat 是实时电流（mA，负数=充电），\n"+
		"  soc 是电池电量百分比（State Of Charge）。它们都不参与温度计算。\n")
	fmt.Fprintln(w)
}

func diagBattery(w io.Writer) {
	section(w, "电池")

	supplies, _ := filepath.Glob("/sys/class/power_supply/*")
	sort.Strings(supplies)
	if len(supplies) == 0 {
		bad(w, "/sys/class/power_supply", "目录为空或不可读（Android 通常拒绝这里）")
	} else {
		for _, dir := range supplies {
			kind := strings.TrimSpace(readString(filepath.Join(dir, "type")))
			if kind == "" {
				kind = "(type 不可读)"
			}
			fmt.Fprintf(w, "    %-24s %s\n", filepath.Base(dir), kind)
		}
	}

	b := readBattery()
	switch {
	case !b.Present:
		warn(w, "结论", "既读不到 power_supply，也没有可用的 thermal zone")
	case b.Percent >= 0:
		good(w, "结论", "电量 %d%%%s%s", b.Percent, tempSuffix(b), currentSuffix(b))
	default:
		warn(w, "结论", "读不到电量%s%s", tempSuffix(b), currentSuffix(b))
	}

	// The charge level is the one reading that cannot be identified without a
	// human: a zone named "soc" holding 45 is either a percentage or a die
	// temperature. Point at the candidates and let the settings page decide.
	if b.Percent < 0 {
		var hints []string
		for _, zone := range ThermalZones() {
			if zone.Readable && zone.PlausibleCharge && zone.Role == ZoneRoleNone {
				hints = append(hints, fmt.Sprintf("%s(%d)", zone.Type, zone.Raw))
			}
		}
		if len(hints) > 0 {
			if len(hints) > 8 {
				hints = hints[:8]
			}
			fmt.Fprintf(w, "  可能是电量的 zone（数值在 0–100）：%s\n", strings.Join(hints, " "))
			fmt.Fprintf(w, "  和手机自己显示的电量对一下，对上了就在设置页选它，"+
				"或直接写 panel.yaml：battery.charge_zone_type\n")
		}
	}
	fmt.Fprintln(w)
}

func tempSuffix(b Battery) string {
	if !b.HasTemp {
		return ""
	}
	return fmt.Sprintf("，温度 %.1f°C", b.TempC)
}

func currentSuffix(b Battery) string {
	if !b.HasCurrent {
		return ""
	}
	return fmt.Sprintf("，电流 %d mA（%s）", b.CurrentMA, b.Status)
}

// diagFakedFiles reports the other files proot-distro substitutes. The panel
// does not read them, but seeing which ones are fake tells you at a glance
// whether this container is running with faked /proc at all.
func diagFakedFiles(w io.Writer) {
	section(w, "其它已知会被 proot 替换的文件（面板不使用，仅供参考）")
	for _, path := range []string{"/proc/uptime", "/proc/version", "/proc/vmstat"} {
		raw := readString(path)
		if raw == "" {
			fmt.Fprintf(w, "    %-22s 不可读\n", path)
			continue
		}
		fmt.Fprintf(w, "    %-22s %s\n", path, firstLine(raw, 96))
	}
	fmt.Fprintf(w, "\n/proc/uptime 显示 124.08 或 /proc/version 里带 proot@termux 就是假数据。\n")
}

func section(w io.Writer, title string) { fmt.Fprintf(w, "== %s ==\n", title) }

func good(w io.Writer, subject, format string, args ...any) {
	fmt.Fprintf(w, "  [OK]   %s: %s\n", subject, fmt.Sprintf(format, args...))
}

func warn(w io.Writer, subject, format string, args ...any) {
	fmt.Fprintf(w, "  [注意] %s: %s\n", subject, fmt.Sprintf(format, args...))
}

func bad(w io.Writer, subject, format string, args ...any) {
	fmt.Fprintf(w, "  [不可用] %s: %s\n", subject, fmt.Sprintf(format, args...))
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func readString(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(raw)
}

func firstLine(s string, limit int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if len(line) > limit {
		return line[:limit] + "…"
	}
	return line
}
