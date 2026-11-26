package notifications

import (
	"fmt"
	"strings"
	"time"

	"trackcore/internal/core/contracts"
)

// alarmNames localizes every contracts.AlarmTypes subtype. English names
// follow the upstream web translation keys alarm<Subtype> (traccar-web en.json).
var alarmNames = map[string]map[string]string{
	"en": {
		"general": "General", "sos": "SOS", "vibration": "Vibration", "movement": "Movement", "lowspeed": "Low Speed",
		"overspeed": "Overspeed", "fallDown": "Fall Down", "lowPower": "Low Power", "lowBattery": "Low Battery",
		"fault": "Fault Alarm", "powerOff": "Power Off", "powerOn": "Power On", "door": "Door", "lock": "Lock",
		"unlock": "Unlock", "geofence": "Geofence", "geofenceEnter": "Geofence Enter", "geofenceExit": "Geofence Exit",
		"gpsAntennaCut": "GPS Antenna Cut", "accident": "Accident", "tow": "Tow", "idle": "Idle", "highRpm": "High RPM",
		"hardAcceleration": "Hard Acceleration", "hardBraking": "Hard Braking", "hardCornering": "Hard Cornering",
		"laneChange": "Lane Change", "fatigueDriving": "Fatigue Driving", "powerCut": "Power Cut",
		"powerRestored": "Power Restored", "jamming": "Jamming", "temperature": "Temperature", "parking": "Parking",
		"bonnet": "Bonnet", "footBrake": "Foot Brake", "fuelLeak": "Fuel Leak", "tampering": "Tampering",
		"removing": "Removing",
	},
	"id": {
		"general": "Umum", "sos": "SOS", "vibration": "Getaran", "movement": "Pergerakan", "lowspeed": "Kecepatan Rendah",
		"overspeed": "Kecepatan Berlebih", "fallDown": "Terjatuh", "lowPower": "Daya Rendah", "lowBattery": "Baterai Lemah",
		"fault": "Alarm Gangguan", "powerOff": "Daya Mati", "powerOn": "Daya Hidup", "door": "Pintu", "lock": "Kunci",
		"unlock": "Buka Kunci", "geofence": "Geofence", "geofenceEnter": "Masuk Geofence", "geofenceExit": "Keluar Geofence",
		"gpsAntennaCut": "Antena GPS Terputus", "accident": "Kecelakaan", "tow": "Diderek", "idle": "Diam (Mesin Hidup)",
		"highRpm": "RPM Tinggi", "hardAcceleration": "Akselerasi Mendadak", "hardBraking": "Pengereman Mendadak",
		"hardCornering": "Menikung Tajam", "laneChange": "Pindah Lajur", "fatigueDriving": "Mengemudi dalam Keadaan Lelah",
		"powerCut": "Daya Terputus", "powerRestored": "Daya Pulih", "jamming": "Gangguan Sinyal (Jamming)",
		"temperature": "Suhu", "parking": "Parkir", "bonnet": "Kap Mesin", "footBrake": "Rem Kaki",
		"fuelLeak": "Kebocoran Bahan Bakar", "tampering": "Perusakan Perangkat", "removing": "Pelepasan Perangkat",
	},
}

// AlarmName returns the localized name of an alarm subtype (comma-separated
// lists are localized element-wise; unknown subtypes are returned verbatim).
func AlarmName(alarm, lang string) string {
	names := alarmNames[normLang(lang)]
	parts := strings.Split(alarm, ",")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if n, ok := names[p]; ok {
			parts[i] = n
		} else {
			parts[i] = p
		}
	}
	return strings.Join(parts, ", ")
}

// userLanguage resolves the recipient language: preferences.language,
// attributes.language, then the server default.
func userLanguage(u contracts.UserInfo, def string) string {
	for _, m := range []map[string]any{u.Preferences, u.Attributes} {
		if s, ok := m["language"].(string); ok && s != "" {
			return normLang(s)
		}
	}
	return normLang(def)
}

func userLocation(u contracts.UserInfo) (*time.Location, string) {
	for _, m := range []map[string]any{u.Preferences, u.Attributes} {
		if s, ok := m["timezone"].(string); ok && s != "" {
			if loc, err := time.LoadLocation(s); err == nil {
				return loc, s
			}
		}
	}
	return time.UTC, "UTC"
}

func userSpeedUnit(u contracts.UserInfo) string {
	for _, m := range []map[string]any{u.Preferences, u.Attributes} {
		if s, ok := m["speedUnit"].(string); ok {
			switch s {
			case "kmh", "mph", "kn":
				return s
			}
		}
	}
	return "kmh"
}

// formatSpeed converts m/s into the recipient's unit.
func formatSpeed(mps float64, unit string) string {
	switch unit {
	case "mph":
		return fmt.Sprintf("%.1f mph", mps*2.2369363)
	case "kn":
		return fmt.Sprintf("%.1f kn", mps*1.9438445)
	}
	return fmt.Sprintf("%.1f km/h", mps*3.6)
}

func formatTime(t time.Time, loc *time.Location) string {
	if t.IsZero() {
		return ""
	}
	return t.In(loc).Format("2006-01-02 15:04:05")
}
