package reports

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// ColType controls unit conversion and formatting of tabular exports.
type ColType int

// Column types. Values in Table rows are always SI / UTC; conversion to the
// user's units and timezone happens only when exporting CSV/XLSX.
const (
	ColText     ColType = iota
	ColTime             // time.Time (UTC) → report timezone
	ColSpeed            // m/s → speedUnit
	ColDistance         // metres → distanceUnit
	ColVolume           // litres → volumeUnit
	ColDuration         // seconds → [h]:mm:ss
	ColNumber           // float, 2 decimals
	ColInt              // integer
	ColCoord            // degrees, 6 decimals
	ColBool             // boolean
	ColJSON             // any → compact JSON
)

// Column is one export column. Key selects the localized header.
type Column struct {
	Key  string
	Type ColType
}

// Table is the export view of a report.
type Table struct {
	Columns []Column
	Rows    [][]any
}

func (t *Table) add(row ...any) { t.Rows = append(t.Rows, row) }

// Prefs are the presentation preferences of the requesting user.
type Prefs struct {
	Language     string // en|id
	SpeedUnit    string // kn|kmh|mph
	DistanceUnit string // km|mi|nmi
	VolumeUnit   string // ltr|usGal|impGal
	Location     *time.Location
}

// DefaultPrefs are used when the user has no preferences.
func DefaultPrefs() Prefs {
	return Prefs{Language: "en", SpeedUnit: "kmh", DistanceUnit: "km", VolumeUnit: "ltr", Location: time.UTC}
}

func (p Prefs) normalized() Prefs {
	d := DefaultPrefs()
	if _, ok := translations[p.Language]; ok {
		d.Language = p.Language
	}
	switch p.SpeedUnit {
	case "kn", "kmh", "mph":
		d.SpeedUnit = p.SpeedUnit
	}
	switch p.DistanceUnit {
	case "km", "mi", "nmi":
		d.DistanceUnit = p.DistanceUnit
	}
	switch p.VolumeUnit {
	case "ltr", "usGal", "impGal":
		d.VolumeUnit = p.VolumeUnit
	}
	if p.Location != nil {
		d.Location = p.Location
	}
	return d
}

// ConvertSpeed converts m/s to the preferred unit.
func ConvertSpeed(mps float64, unit string) float64 {
	switch unit {
	case "kn":
		return mps * 3600 / 1852
	case "mph":
		return mps * 3600 / 1609.344
	default:
		return mps * 3.6
	}
}

// ConvertDistance converts metres to the preferred unit.
func ConvertDistance(m float64, unit string) float64 {
	switch unit {
	case "mi":
		return m / 1609.344
	case "nmi":
		return m / 1852
	default:
		return m / 1000
	}
}

// ConvertVolume converts litres to the preferred unit.
func ConvertVolume(l float64, unit string) float64 {
	switch unit {
	case "usGal":
		return l / 3.785411784
	case "impGal":
		return l / 4.54609
	default:
		return l
	}
}

func unitLabel(t ColType, p Prefs) string {
	switch t {
	case ColSpeed:
		return tr(p.Language, "unit."+p.SpeedUnit)
	case ColDistance:
		return tr(p.Language, "unit."+p.DistanceUnit)
	case ColVolume:
		return tr(p.Language, "unit."+p.VolumeUnit)
	}
	return ""
}

// Header returns the localized column header including the unit.
func Header(c Column, p Prefs) string {
	h := tr(p.Language, "col."+c.Key)
	if u := unitLabel(c.Type, p); u != "" {
		h += " (" + u + ")"
	}
	return h
}

func round(v float64, places int) float64 {
	m := math.Pow(10, float64(places))
	return math.Round(v*m) / m
}

// typedValue converts an SI cell to its presentation value: float64,
// int64, bool, string, time.Time (in report tz) or nil.
func typedValue(c Column, v any, p Prefs) any {
	if isNil(v) {
		return nil
	}
	switch c.Type {
	case ColTime:
		switch t := v.(type) {
		case time.Time:
			if t.IsZero() {
				return nil
			}
			return t.In(p.Location)
		case *time.Time:
			if t == nil || t.IsZero() {
				return nil
			}
			return t.In(p.Location)
		}
	case ColSpeed:
		if f, ok := toFloat(v); ok {
			return round(ConvertSpeed(f, p.SpeedUnit), 2)
		}
	case ColDistance:
		if f, ok := toFloat(v); ok {
			return round(ConvertDistance(f, p.DistanceUnit), 3)
		}
	case ColVolume:
		if f, ok := toFloat(v); ok {
			return round(ConvertVolume(f, p.VolumeUnit), 2)
		}
	case ColDuration, ColInt:
		if f, ok := toFloat(v); ok {
			return int64(math.Round(f))
		}
	case ColNumber:
		if f, ok := toFloat(v); ok {
			return round(f, 2)
		}
	case ColCoord:
		if f, ok := toFloat(v); ok {
			return round(f, 6)
		}
	case ColBool:
		if b, ok := v.(bool); ok {
			if b {
				return tr(p.Language, "bool.true")
			}
			return tr(p.Language, "bool.false")
		}
	case ColJSON:
		if m, ok := v.(map[string]any); ok && len(m) == 0 {
			return nil
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		return string(b)
	}
	switch s := v.(type) {
	case string:
		if s == "" {
			return nil
		}
		return s
	case *string:
		if s == nil || *s == "" {
			return nil
		}
		return *s
	case fmt.Stringer:
		return s.String()
	}
	return fmt.Sprint(v)
}

// FormatDuration renders seconds as H:MM:SS (hours unbounded).
func FormatDuration(sec int64) string {
	neg := ""
	if sec < 0 {
		neg, sec = "-", -sec
	}
	return fmt.Sprintf("%s%d:%02d:%02d", neg, sec/3600, sec/60%60, sec%60)
}

// textValue renders a cell for CSV.
func textValue(c Column, v any, p Prefs) string {
	tv := typedValue(c, v, p)
	switch x := tv.(type) {
	case nil:
		return ""
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	case int64:
		if c.Type == ColDuration {
			return FormatDuration(x)
		}
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return sanitizeCell(x)
	}
	return sanitizeCell(fmt.Sprint(tv))
}

// sanitizeCell neutralises spreadsheet formula injection (OWASP CSV
// injection): text cells starting with = + - @ TAB or CR are prefixed with
// a single quote. Numeric cells are produced from numbers and are never
// prefixed, so negative coordinates stay numeric.
func sanitizeCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case *float64:
		if x == nil {
			return 0, false
		}
		return *x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

// ---------------------------------------------------------------- i18n

var translations = map[string]map[string]string{
	"en": {
		"col.device": "Device", "col.time": "Time", "col.fixTime": "Fix time", "col.serverTime": "Server time",
		"col.deviceTime": "Device time", "col.latitude": "Latitude", "col.longitude": "Longitude",
		"col.altitude": "Altitude (m)", "col.speed": "Speed", "col.course": "Course (°)", "col.address": "Address",
		"col.valid": "Valid", "col.accuracy": "Accuracy (m)", "col.protocol": "Protocol", "col.attributes": "Attributes",
		"col.totalDistance": "Odometer", "col.eventTime": "Event time", "col.type": "Type", "col.alarm": "Alarm",
		"col.geofence": "Geofence", "col.maintenance": "Maintenance", "col.startTime": "Start time",
		"col.endTime": "End time", "col.startAddress": "Start address", "col.endAddress": "End address",
		"col.startOdometer": "Start odometer", "col.endOdometer": "End odometer", "col.distance": "Distance",
		"col.averageSpeed": "Average speed", "col.maxSpeed": "Maximum speed", "col.duration": "Duration",
		"col.engineHours": "Engine hours", "col.spentFuel": "Spent fuel", "col.driver": "Driver",
		"col.driverUniqueId": "Driver ID", "col.trips": "Trips", "col.stops": "Stops", "col.positions": "Positions",
		"col.events": "Events", "col.drivingTime": "Driving time", "col.stopTime": "Stopped time",
		"col.firstFix": "First fix", "col.lastFix": "Last fix", "col.devices": "Devices", "col.name": "Name",
		"col.start": "Start", "col.period": "Period", "col.current": "Current value", "col.nextDue": "Next due",
		"col.remaining": "Remaining", "col.dueSoon": "Due soon", "col.key": "Key", "col.value": "Value",
		"col.idle":  "Idle",
		"bool.true": "Yes", "bool.false": "No",
		"unit.kn": "kn", "unit.kmh": "km/h", "unit.mph": "mph", "unit.km": "km", "unit.mi": "mi", "unit.nmi": "nmi",
		"unit.ltr": "l", "unit.usGal": "US gal", "unit.impGal": "imp gal",
		"kind.combined": "Combined", "kind.route": "Route", "kind.positions": "Positions", "kind.events": "Events",
		"kind.trips": "Trips", "kind.stops": "Stops", "kind.summary": "Summary", "kind.geofences": "Geofences",
		"kind.chart": "Chart", "kind.statistics": "Statistics", "kind.drivers": "Drivers", "kind.maintenance": "Maintenance",
		"mail.subject": "TrackCore %s report %s – %s", "mail.body": "Your scheduled %s report for %s – %s (%s) is attached.",
	},
	"id": {
		"col.device": "Perangkat", "col.time": "Waktu", "col.fixTime": "Waktu posisi", "col.serverTime": "Waktu server",
		"col.deviceTime": "Waktu perangkat", "col.latitude": "Lintang", "col.longitude": "Bujur",
		"col.altitude": "Ketinggian (m)", "col.speed": "Kecepatan", "col.course": "Arah (°)", "col.address": "Alamat",
		"col.valid": "Valid", "col.accuracy": "Akurasi (m)", "col.protocol": "Protokol", "col.attributes": "Atribut",
		"col.totalDistance": "Odometer", "col.eventTime": "Waktu kejadian", "col.type": "Jenis", "col.alarm": "Alarm",
		"col.geofence": "Geofence", "col.maintenance": "Perawatan", "col.startTime": "Waktu mulai",
		"col.endTime": "Waktu selesai", "col.startAddress": "Alamat awal", "col.endAddress": "Alamat akhir",
		"col.startOdometer": "Odometer awal", "col.endOdometer": "Odometer akhir", "col.distance": "Jarak",
		"col.averageSpeed": "Kecepatan rata-rata", "col.maxSpeed": "Kecepatan maksimum", "col.duration": "Durasi",
		"col.engineHours": "Jam mesin", "col.spentFuel": "Bahan bakar terpakai", "col.driver": "Pengemudi",
		"col.driverUniqueId": "ID pengemudi", "col.trips": "Perjalanan", "col.stops": "Pemberhentian",
		"col.positions": "Posisi", "col.events": "Kejadian", "col.drivingTime": "Waktu berkendara",
		"col.stopTime": "Waktu berhenti", "col.firstFix": "Posisi pertama", "col.lastFix": "Posisi terakhir",
		"col.devices": "Perangkat", "col.name": "Nama", "col.start": "Mulai", "col.period": "Periode",
		"col.current": "Nilai saat ini", "col.nextDue": "Jatuh tempo berikutnya", "col.remaining": "Sisa",
		"col.dueSoon": "Segera jatuh tempo", "col.key": "Kunci", "col.value": "Nilai", "col.idle": "Langsam",
		"bool.true": "Ya", "bool.false": "Tidak",
		"unit.kn": "knot", "unit.kmh": "km/j", "unit.mph": "mil/j", "unit.km": "km", "unit.mi": "mil", "unit.nmi": "mil laut",
		"unit.ltr": "l", "unit.usGal": "galon AS", "unit.impGal": "galon imp",
		"kind.combined": "Gabungan", "kind.route": "Rute", "kind.positions": "Posisi", "kind.events": "Kejadian",
		"kind.trips": "Perjalanan", "kind.stops": "Pemberhentian", "kind.summary": "Ringkasan", "kind.geofences": "Geofence",
		"kind.chart": "Grafik", "kind.statistics": "Statistik", "kind.drivers": "Pengemudi", "kind.maintenance": "Perawatan",
		"mail.subject": "Laporan %s TrackCore %s – %s", "mail.body": "Laporan %s terjadwal Anda untuk %s – %s (%s) terlampir.",
	},
}

func tr(lang, key string) string {
	if m, ok := translations[lang]; ok {
		if s, ok := m[key]; ok {
			return s
		}
	}
	if s, ok := translations["en"][key]; ok {
		return s
	}
	// unknown chart keys etc. fall back to the raw key
	if i := strings.IndexByte(key, '.'); i >= 0 {
		return key[i+1:]
	}
	return key
}
