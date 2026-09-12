package httpapi

import (
	"net/http"

	"termux-panel/internal/config"
	"termux-panel/internal/metrics"
)

// Settings is the slice of configuration the web UI may change. An interface so
// the API layer does not have to know how or where it is stored.
type Settings interface {
	BatterySettings() config.BatteryConfig
	SetBatterySettings(config.BatteryConfig) error
}

// batteryPayload is the JSON shape of the battery settings. It mirrors
// config.BatteryConfig rather than reusing it so the wire format and the YAML
// keys can change independently.
type batteryPayload struct {
	ChargeZoneType string `json:"charge_zone_type"`
	CapacityMAh    int    `json:"capacity_mah"`
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	battery := s.deps.Settings.BatterySettings()
	writeJSON(w, http.StatusOK, map[string]any{
		"battery": batteryPayload{
			ChargeZoneType: battery.ChargeZoneType,
			CapacityMAh:    battery.CapacityMAh,
		},
	})
}

// handleSettingsZones lists the thermal zones so the settings page can ask which
// one holds the charge level. It is a separate route from the settings
// themselves because the list is ~80 entries on a Qualcomm phone and only that
// one page needs it.
func (s *Server) handleSettingsZones(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"zones": metrics.ThermalZones()})
}

func (s *Server) handleSettingsPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Battery batteryPayload `json:"battery"`
	}
	if !readJSON(w, r, &req) {
		return
	}

	next := config.BatteryConfig{
		ChargeZoneType: req.Battery.ChargeZoneType,
		CapacityMAh:    req.Battery.CapacityMAh,
	}
	// Persist first: a setting that cannot be written must not take effect, or a
	// restart would silently undo it.
	if err := s.deps.Settings.SetBatterySettings(next); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.deps.Sampler.SetBatteryChargeZoneType(next.ChargeZoneType)

	writeJSON(w, http.StatusOK, map[string]any{"battery": req.Battery})
}
