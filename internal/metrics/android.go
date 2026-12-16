package metrics

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Thermal zone naming is vendor soup — Qualcomm exposes tsens_tz_sensorN or
// cpu-N-M-usr, MediaTek uses mtktscpu, others just say "cpu". Rather than
// hardcode a device, the zones are discovered once at startup by matching their
// type string.
var cpuZoneKeywords = []string{"cpu", "tsens", "mtktscpu", "ap_ntc", "big", "little"}

// nonTemperatureMarkers appear in the type of a "thermal" zone that does not
// report a temperature at all. Qualcomm's PMIC registers several: vbat is a
// battery voltage in millivolts, ibat a current in milliamps, and — the one that
// actually matters here — a zone literally named "soc" is the battery's State Of
// Charge in percent, not the system-on-chip. A phone at 93 % charge reports 93,
// which passes every plausibility check a temperature could have.
//
// "soc" is therefore not a CPU keyword, and any zone carrying one of these
// markers is rejected outright.
var nonTemperatureMarkers = []string{
	"vbat", "ibat", "vph", "bcl", "-lvl", "soc", "vreg", "volt", "curr", "chg",
}

// plausibleTempRange bounds a reading that could be a die temperature. A sensor
// that is disabled reads 0 or a large negative sentinel (-40000 shows up in the
// wild); one reporting something other than a temperature usually lands outside
// this range, which is the second line of defence after the name check.
const (
	minPlausibleTempC = 5
	maxPlausibleTempC = 130
)

var (
	thermalOnce  sync.Once
	cpuTempPaths []string
	batteryZone  string
	currentZone  string
)

// discoverThermal scans /sys/class/thermal once, collecting every zone that
// plausibly reports a CPU temperature, plus the battery temperature and battery
// current zones if they exist.
func discoverThermal() {
	thermalOnce.Do(func() {
		var candidates []thermalCandidate

		for _, zone := range sortedThermalZones() {
			kind := zoneType(zone)
			if kind == "" {
				continue
			}
			path := filepath.Join(zone, "temp")

			switch {
			case batteryZone == "" && kind == "battery" && plausibleTemp(path):
				batteryZone = path
			// Qualcomm's BCL exposes the battery current through the thermal
			// framework as "…-ibat-lvl0". It is a live reading in milliamps,
			// negative while charging — nothing to do with temperature, which is
			// why "ibat" is also in nonTemperatureMarkers.
			case currentZone == "" && strings.Contains(kind, "ibat"):
				currentZone = path
			case isCPUZone(kind) && plausibleTemp(path):
				candidates = append(candidates, thermalCandidate{path: path, kind: kind})
			}
		}
		cpuTempPaths = chooseCPUZones(candidates)
	})
}

type thermalCandidate struct {
	path string
	kind string
}

// maxCPUZones caps how many sensors are read per sample when the kernel offers
// no aggregate. A phone exposes one zone per core plus several per cluster;
// reading twenty of them every three seconds is real work when each read goes to
// the tsens controller, and past the hottest few they add nothing.
const maxCPUZones = 8

// chooseCPUZones prefers the kernel's own per-cluster maxima where it publishes
// them — Qualcomm names those "cpu-N-max-step" — which is both exactly the number
// wanted and two reads instead of twenty.
func chooseCPUZones(candidates []thermalCandidate) []string {
	var aggregates, all []string
	for _, candidate := range candidates {
		all = append(all, candidate.path)
		if strings.Contains(candidate.kind, "max") {
			aggregates = append(aggregates, candidate.path)
		}
	}
	switch {
	case len(aggregates) > 0:
		return aggregates
	case len(all) > maxCPUZones:
		return all[:maxCPUZones]
	default:
		return all
	}
}

// sortedThermalZones lists the zones in numeric order. Glob returns
// lexicographic order, which puts thermal_zone10 before thermal_zone2 and would
// make every "first match wins" choice an artefact of string sorting.
func sortedThermalZones() []string {
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*")
	sort.Slice(zones, func(i, j int) bool { return zoneIndex(zones[i]) < zoneIndex(zones[j]) })
	return zones
}

func zoneType(zone string) string {
	raw, err := os.ReadFile(filepath.Join(zone, "type"))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(string(raw)))
}

// chargeZone is the thermal zone the operator has confirmed reports the battery's
// charge level. It cannot be auto-detected: a zone named "soc" holding 45 is
// either State Of Charge in percent or a system-on-chip temperature in Celsius,
// and no rule distinguishes them from the value alone — which is exactly why the
// settings page asks a human. Guarded by a mutex because it is changed at
// runtime when that choice is saved.
var chargeZone struct {
	mu   sync.RWMutex
	kind string
	path string
}

// SetBatteryChargeZoneType points the charge reading at the zone with this type
// string, or disables it when the string is empty. Resolving here rather than at
// read time keeps the per-sample cost to one file read.
func SetBatteryChargeZoneType(kind string) {
	kind = strings.ToLower(strings.TrimSpace(kind))

	var path string
	if kind != "" {
		for _, zone := range sortedThermalZones() {
			if zoneType(zone) == kind {
				path = filepath.Join(zone, "temp")
				break
			}
		}
	}

	chargeZone.mu.Lock()
	chargeZone.kind, chargeZone.path = kind, path
	chargeZone.mu.Unlock()
}

func chargeZoneState() (kind, path string) {
	chargeZone.mu.RLock()
	defer chargeZone.mu.RUnlock()
	return chargeZone.kind, chargeZone.path
}

func zoneIndex(path string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(path), "thermal_zone"))
	if err != nil {
		return 1 << 30
	}
	return n
}

func isCPUZone(kind string) bool {
	for _, marker := range nonTemperatureMarkers {
		if strings.Contains(kind, marker) {
			return false
		}
	}
	for _, want := range cpuZoneKeywords {
		if strings.Contains(kind, want) {
			return true
		}
	}
	return false
}

func plausibleTemp(path string) bool {
	v, ok := readTemp(path)
	return ok && v >= minPlausibleTempC && v <= maxPlausibleTempC
}

// readTemp normalizes the three unit conventions found in the wild:
// milli-degrees (45000), deci-degrees (450) and plain degrees (45).
func readTemp(path string) (float64, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil {
		return 0, false
	}
	switch {
	case v > 1000 || v < -1000:
		return v / 1000, true
	case v > 200 || v < -200:
		return v / 10, true
	default:
		return v, true
	}
}

// cpuTemp returns the hottest CPU sensor in Celsius and whether any was usable.
//
// The maximum rather than one fixed zone: a phone has a sensor per core plus
// per-cluster ones, thermal throttling is driven by whichever is hottest, and
// core 0 on a big.LITTLE chip is often the coolest of the set.
func cpuTemp() (float32, bool) {
	discoverThermal()

	var (
		hottest float64
		found   bool
	)
	for _, path := range cpuTempPaths {
		v, ok := readTemp(path)
		if !ok || v < minPlausibleTempC || v > maxPlausibleTempC {
			continue
		}
		if !found || v > hottest {
			hottest, found = v, true
		}
	}
	return float32(hottest), found
}

// cpuTempSourceCount is how many sensors cpuTemp is reducing, for diagnostics.
func cpuTempSourceCount() int {
	discoverThermal()
	return len(cpuTempPaths)
}

// cpuTempSource describes where the temperature comes from, for the sources
// endpoint. Naming one path would be misleading when several are being reduced.
func cpuTempSource() string {
	discoverThermal()
	switch len(cpuTempPaths) {
	case 0:
		return ""
	case 1:
		return cpuTempPaths[0]
	default:
		return fmt.Sprintf("%d 个 CPU thermal zone 取最大值", len(cpuTempPaths))
	}
}

// batteryTempSource names where the pack temperature came from, which is worth
// distinguishing: the thermal-zone fallback carries no charge level with it.
func batteryTempSource() string {
	discoverThermal()
	if dir := batteryDir(); dir != "" {
		return dir
	}
	return batteryZone
}

var (
	batteryOnce sync.Once
	batteryPath string
)

// batteryDir locates the power_supply node whose type is "Battery". Scanning
// beats assuming /sys/class/power_supply/battery, which some vendors rename.
func batteryDir() string {
	batteryOnce.Do(func() {
		supplies, _ := filepath.Glob("/sys/class/power_supply/*")
		for _, dir := range supplies {
			raw, err := os.ReadFile(filepath.Join(dir, "type"))
			if err != nil {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(string(raw)), "Battery") {
				batteryPath = dir
				return
			}
		}
	})
	return batteryPath
}

// Battery is the phone-specific part of the dashboard: on a device running
// 24/7 on the charger, capacity and temperature are the numbers that predict
// a swollen pack long before anything else does.
//
// All fields are values rather than pointers, and Status is interned to a
// package constant. Every sample is retained for a day, so a single heap
// allocation here would become tens of thousands. The field order packs the
// flags and the two 32-bit numbers into the padding that precedes the string,
// keeping the struct at 32 bytes — see TestSampleSizeBudget.
type Battery struct {
	Present    bool    `json:"present"`
	Percent    int8    `json:"percent"` // -1 when unreadable
	HasTemp    bool    `json:"has_temp"`
	HasCurrent bool    `json:"has_current"`
	TempC      float32 `json:"temp_c"`
	// CurrentMA is the pack current in milliamps, negative while charging, as
	// the kernel reports it. Quantised to ~78 mA by the ADC.
	CurrentMA int32  `json:"current_ma"`
	Status    string `json:"status"`
}

// ibatQuantumMA is one step of the BCL current ADC (78.125 mA at 5 A full
// scale). A reading within one step of zero is indistinguishable from noise, so
// it is not used to claim a charge direction.
const ibatQuantumMA = 78

// Canonical charge states. Kernels report a small fixed vocabulary, so mapping
// onto constants keeps the retained history allocation-free.
const (
	StatusUnknown     = "Unknown"
	StatusCharging    = "Charging"
	StatusDischarging = "Discharging"
	StatusFull        = "Full"
	StatusNotCharging = "Not charging"
)

func internStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "charging":
		return StatusCharging
	case "discharging":
		return StatusDischarging
	case "full":
		return StatusFull
	case "not charging":
		return StatusNotCharging
	default:
		return StatusUnknown
	}
}

// readBattery assembles what it can from whatever this device exposes.
//
// /sys/class/power_supply is denied to untrusted apps on many Android builds. On
// those devices the thermal subsystem is the way in: a zone of type "battery"
// gives the pack temperature, Qualcomm's BCL "ibat" zone gives the live current
// — whose sign is also the charge direction — and the charge percentage comes
// from whichever zone the operator identified on the settings page.
func readBattery() Battery {
	discoverThermal()
	_, chargePath := chargeZoneState()

	dir := batteryDir()
	out := Battery{Percent: -1, Status: StatusUnknown}

	if dir != "" {
		if raw, err := os.ReadFile(filepath.Join(dir, "capacity")); err == nil {
			if v, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && v >= 0 && v <= 100 {
				out.Percent = int8(v)
			}
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "status")); err == nil {
			out.Status = internStatus(string(raw))
		}
		if v, ok := readPackTemp(filepath.Join(dir, "temp")); ok {
			out.TempC, out.HasTemp = v, true
		}
	}

	if !out.HasTemp && batteryZone != "" {
		if v, ok := readTemp(batteryZone); ok {
			out.TempC, out.HasTemp = float32(v), true
		}
	}
	// Read raw: this is a percentage, so readTemp's milli/deci-degree scaling
	// would be actively wrong.
	if out.Percent < 0 && chargePath != "" {
		if v, err := readInt(chargePath); err == nil && v >= 0 && v <= 100 {
			out.Percent = int8(v)
		}
	}
	if currentZone != "" {
		if v, err := readInt(currentZone); err == nil {
			out.CurrentMA, out.HasCurrent = int32(v), true
		}
	}

	// Only derive the direction when the kernel did not state it, and only
	// outside the ADC's noise floor: a phone plugged in at 91 % genuinely reads
	// one quantum either way as the charger pulses.
	if out.Status == StatusUnknown && out.HasCurrent {
		switch {
		case out.CurrentMA < -ibatQuantumMA:
			out.Status = StatusCharging
		case out.CurrentMA > ibatQuantumMA:
			out.Status = StatusDischarging
		}
	}

	out.Present = dir != "" || out.HasTemp || out.HasCurrent || out.Percent >= 0
	return out
}

// OPPO reports power_supply temperature in tenths of a degree even below 20°C.
func readPackTemp(path string) (float32, bool) {
	if os.Getenv("PANEL_BATTERY_TEMP_UNIT") != "deciC" {
		v, ok := readTemp(path)
		return float32(v), ok
	}
	raw, err := readInt(path)
	if err != nil || raw < -500 || raw > 1000 {
		return 0, false
	}
	return float32(raw) / 10, true
}

func readInt(path string) (int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(raw)))
}
