package telemetry

import (
	"fmt"
	"sort"
	"strings"
)

// Unit dimensions.
const (
	DimTemperature = "temperature"
	DimVolume      = "volume"
	DimDistance    = "distance"
	DimSpeed       = "speed"
	DimPressure    = "pressure"
)

// unitDef converts linearly to the dimension's base unit: base = v*factor + offset.
type unitDef struct {
	dim    string
	factor float64
	offset float64
}

// Conversion factors (TC-11-006). Base units: °C, litre, metre, m/s, kPa.
//
// Derived from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.UnitsConverter
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562 and the web UI converters. Deviation:
// upstream uses rounded ratios (knots/mps 1.94384, mile 1609.34 m); TrackCore
// uses the exact definitions (1 kn = 1852/3600 m/s, 1 mi = 1609.344 m,
// 1 US gal = 3.785411784 l, 1 imp gal = 4.54609 l, 1 psi = 6.894757293168 kPa).
var units = map[string]unitDef{
	// temperature
	"C": {DimTemperature, 1, 0},
	"F": {DimTemperature, 5.0 / 9.0, -32 * 5.0 / 9.0},
	"K": {DimTemperature, 1, -273.15},
	// volume
	"l":      {DimVolume, 1, 0},
	"usGal":  {DimVolume, 3.785411784, 0},
	"impGal": {DimVolume, 4.54609, 0},
	// distance
	"m":   {DimDistance, 1, 0},
	"km":  {DimDistance, 1000, 0},
	"mi":  {DimDistance, 1609.344, 0},
	"nmi": {DimDistance, 1852, 0},
	"ft":  {DimDistance, 0.3048, 0},
	// speed
	"mps": {DimSpeed, 1, 0},
	"kmh": {DimSpeed, 1.0 / 3.6, 0},
	"mph": {DimSpeed, 0.44704, 0},
	"kn":  {DimSpeed, 1852.0 / 3600.0, 0},
	// pressure
	"kPa": {DimPressure, 1, 0},
	"psi": {DimPressure, 6.894757293168, 0},
	"bar": {DimPressure, 100, 0},
}

// aliases maps accepted spellings (incl. upstream preference values such as
// "ltr", "kmh", "kn") to canonical unit names.
var aliases = map[string]string{
	"c": "C", "°c": "C", "celsius": "C",
	"f": "F", "°f": "F", "fahrenheit": "F",
	"k": "K", "kelvin": "K",
	"l": "l", "ltr": "l", "liter": "l", "litre": "l", "liters": "l", "litres": "l",
	"usgal": "usGal", "gal": "usGal", "gallon": "usGal",
	"impgal": "impGal", "ukgal": "impGal",
	"m": "m", "meter": "m", "metre": "m",
	"km": "km", "mi": "mi", "mile": "mi", "nmi": "nmi", "ft": "ft", "feet": "ft",
	"mps": "mps", "m/s": "mps", "kmh": "kmh", "km/h": "kmh", "kph": "kmh", "mph": "mph",
	"kn": "kn", "kt": "kn", "knots": "kn",
	"kpa": "kPa", "psi": "psi", "bar": "bar",
}

// CanonicalUnit normalises a unit name; ok=false for unknown units.
func CanonicalUnit(u string) (string, bool) {
	c, ok := aliases[strings.ToLower(strings.TrimSpace(u))]
	return c, ok
}

// UnitDimension returns the dimension of a unit.
func UnitDimension(u string) (string, bool) {
	c, ok := CanonicalUnit(u)
	if !ok {
		return "", false
	}
	return units[c].dim, true
}

// Convert converts value between units of the same dimension.
func Convert(value float64, from, to string) (float64, error) {
	f, ok := CanonicalUnit(from)
	if !ok {
		return 0, fmt.Errorf("unknown unit %q", from)
	}
	t, ok := CanonicalUnit(to)
	if !ok {
		return 0, fmt.Errorf("unknown unit %q", to)
	}
	uf, ut := units[f], units[t]
	if uf.dim != ut.dim {
		return 0, fmt.Errorf("cannot convert %s (%s) to %s (%s)", f, uf.dim, t, ut.dim)
	}
	if f == t {
		return value, nil
	}
	base := value*uf.factor + uf.offset
	return (base - ut.offset) / ut.factor, nil
}

// UnitInfo is returned by the sensors endpoint.
type UnitInfo struct {
	Unit      string `json:"unit"`
	Dimension string `json:"dimension"`
}

// Units lists canonical units grouped by dimension (sorted).
func Units() []UnitInfo {
	out := make([]UnitInfo, 0, len(units))
	for u, d := range units {
		out = append(out, UnitInfo{Unit: u, Dimension: d.dim})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dimension != out[j].Dimension {
			return out[i].Dimension < out[j].Dimension
		}
		return out[i].Unit < out[j].Unit
	})
	return out
}
