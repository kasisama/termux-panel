package metrics

import (
	"path/filepath"
	"slices"
)

// Zone roles, as reported to the settings page.
const (
	ZoneRoleNone           = ""
	ZoneRoleCPUTemp        = "cpu_temp"
	ZoneRoleBatteryTemp    = "battery_temp"
	ZoneRoleBatteryCurrent = "battery_current"
	ZoneRoleBatteryCharge  = "battery_charge"
)

// ThermalZone is one /sys/class/thermal entry.
//
// Raw is the unscaled file content, which is what the settings page shows: the
// whole point of asking a human which zone holds the charge level is that the
// value only makes sense next to the phone's own battery indicator, and any unit
// conversion on the way would obscure the comparison.
type ThermalZone struct {
	Index    int     `json:"index"`
	Type     string  `json:"type"`
	Readable bool    `json:"readable"`
	Raw      int     `json:"raw"`
	Celsius  float32 `json:"celsius"`
	Role     string  `json:"role"`
	// PlausibleCharge marks a value that could be a percentage. It is a hint for
	// ordering the candidates, never a decision.
	PlausibleCharge bool `json:"plausible_charge"`
}

// ThermalZones lists every zone with its current reading and what the panel is
// using it for. Read on demand — the settings page asks for it, the sampler
// never does.
func ThermalZones() []ThermalZone {
	discoverThermal()
	_, chargePath := chargeZoneState()

	zones := sortedThermalZones()
	out := make([]ThermalZone, 0, len(zones))
	for _, zone := range zones {
		path := filepath.Join(zone, "temp")
		entry := ThermalZone{
			Index: zoneIndex(zone),
			Type:  zoneType(zone),
			Role:  zoneRole(path, chargePath),
		}
		if raw, err := readInt(path); err == nil {
			entry.Readable, entry.Raw = true, raw
			entry.PlausibleCharge = raw >= 0 && raw <= 100
			if c, ok := readTemp(path); ok {
				entry.Celsius = float32(c)
			}
		}
		out = append(out, entry)
	}
	return out
}

func zoneRole(path, chargePath string) string {
	switch {
	case path == chargePath:
		return ZoneRoleBatteryCharge
	case path == batteryZone:
		return ZoneRoleBatteryTemp
	case path == currentZone:
		return ZoneRoleBatteryCurrent
	case slices.Contains(cpuTempPaths, path):
		return ZoneRoleCPUTemp
	default:
		return ZoneRoleNone
	}
}

// SetBatteryChargeZoneType re-points the charge reading. It is a method on the
// sampler as well as a package function so the HTTP layer can apply a settings
// change without importing the package's globals directly.
func (s *Sampler) SetBatteryChargeZoneType(kind string) { SetBatteryChargeZoneType(kind) }
