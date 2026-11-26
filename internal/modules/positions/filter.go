package positions

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
)

// Position filtering (TC-06-004) — port of upstream
// org.traccar.handler.FilterHandler (Traccar v6.17.0, Apache-2.0,
// commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562).
//
// Global settings come from config.Filter; like upstream
// AttributeUtil.lookup, a device (or its group chain / server defaults via
// DeviceDirectory.EffectiveAttributes) may override each key with the
// upstream attribute names "filter.invalid", "filter.zero", ...
// Units follow upstream for attribute overrides: seconds for durations,
// metres for distance/accuracy and knots for "filter.maxSpeed" (the config
// value filter.maxSpeed is m/s).

// filterSettings is the effective filter configuration for one device.
type filterSettings struct {
	Enable             bool
	Invalid            bool
	Zero               bool
	Duplicate          bool
	Outdated           bool
	Future             time.Duration
	Past               time.Duration
	Accuracy           float64
	Approximate        bool
	Calendar           bool
	Static             bool
	Distance           float64
	MaxSpeed           float64 // m/s
	MinPeriod          time.Duration
	DailyLimit         int
	GlobalDailyLimit   int // config only (upstream filter.globalDailyLimit is not a device attribute)
	DailyLimitInterval time.Duration
	SkipLimit          time.Duration
	SkipAttributes     []string
}

// resolveFilter merges config defaults with device attribute overrides.
func resolveFilter(c config.FilterConfig, attrs map[string]any) filterSettings {
	f := filterSettings{
		Enable: c.Enable, Invalid: c.Invalid, Zero: c.Zero, Duplicate: c.Duplicate, Outdated: c.Outdated,
		Future: c.Future.Duration, Past: c.Past.Duration, Accuracy: c.Accuracy, Approximate: c.Approximate,
		Static: c.Static, Distance: c.Distance, MaxSpeed: c.MaxSpeed, MinPeriod: c.MinPeriod.Duration,
		DailyLimit: c.DailyLimit, GlobalDailyLimit: c.GlobalDailyLimit, DailyLimitInterval: c.DailyLimitInterval.Duration, SkipLimit: c.SkipLimit.Duration,
		SkipAttributes: c.SkipAttributes, Calendar: c.Calendar,
	}
	if attrs == nil {
		return f
	}
	if v, ok := attrBool(attrs, "filter.invalid"); ok {
		f.Invalid = v
	}
	if v, ok := attrBool(attrs, "filter.zero"); ok {
		f.Zero = v
	}
	if v, ok := attrBool(attrs, "filter.duplicate"); ok {
		f.Duplicate = v
	}
	if v, ok := attrBool(attrs, "filter.outdated"); ok {
		f.Outdated = v
	}
	if v, ok := attrNumber(attrs, "filter.future"); ok {
		f.Future = seconds(v)
	}
	if v, ok := attrNumber(attrs, "filter.past"); ok {
		f.Past = seconds(v)
	}
	if v, ok := attrNumber(attrs, "filter.accuracy"); ok {
		f.Accuracy = v
	}
	if v, ok := attrBool(attrs, "filter.approximate"); ok {
		f.Approximate = v
	}
	if v, ok := attrBool(attrs, "filter.calendar"); ok {
		f.Calendar = v
	}
	if v, ok := attrBool(attrs, "filter.static"); ok {
		f.Static = v
	}
	if v, ok := attrNumber(attrs, "filter.distance"); ok {
		f.Distance = v
	}
	if v, ok := attrNumber(attrs, "filter.maxSpeed"); ok {
		f.MaxSpeed = KnotsToMps(v)
	}
	if v, ok := attrNumber(attrs, "filter.minPeriod"); ok {
		f.MinPeriod = seconds(v)
	}
	if v, ok := attrNumber(attrs, "filter.dailyLimit"); ok {
		f.DailyLimit = int(v)
	}
	if v, ok := attrNumber(attrs, "filter.dailyLimitInterval"); ok {
		f.DailyLimitInterval = seconds(v)
	}
	if v, ok := attrNumber(attrs, "filter.skipLimit"); ok {
		f.SkipLimit = seconds(v)
	}
	if s, ok := attrs["filter.skipAttributes"].(string); ok {
		f.SkipAttributes = splitList(s)
	}
	return f
}

func seconds(v float64) time.Duration { return time.Duration(v * float64(time.Second)) }

func splitList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// attrBool reads a boolean attribute (bool, "true"/"false", 0/1).
func attrBool(m map[string]any, key string) (bool, bool) {
	switch v := m[key].(type) {
	case bool:
		return v, true
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		return b, err == nil
	case float64:
		return v != 0, true
	case int:
		return v != 0, true
	case int64:
		return v != 0, true
	}
	return false, false
}

// attrNumber reads a numeric attribute (number or numeric string).
func attrNumber(m map[string]any, key string) (float64, bool) {
	switch v := m[key].(type) {
	case float64:
		return v, finite(v)
	case float32:
		return float64(v), finite(float64(v))
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case int32:
		return float64(v), true
	case uint32:
		return float64(v), true
	case uint64:
		return float64(v), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil && finite(f)
	}
	return 0, false
}

// filterInput carries what one filter evaluation needs.
type filterInput struct {
	pos         *contracts.Position
	last        *contracts.Position
	now         time.Time
	storedToday int // positions stored today by this device
	storedTotal int // positions stored today by all devices
}

// evaluate returns the names of the filters that reject the position
// (empty = accepted). Names match upstream log output.
func (f filterSettings) evaluate(in filterInput) []string {
	if !f.Enable {
		return nil
	}
	p, last := in.pos, in.last
	var out []string
	if f.Invalid && (!p.Valid || !ValidCoordinates(p.Latitude, p.Longitude)) {
		out = append(out, "Invalid")
	}
	if f.Zero && p.Latitude == 0 && p.Longitude == 0 {
		out = append(out, "Zero")
	}
	if f.Outdated && p.Outdated {
		out = append(out, "Outdated")
	}
	if f.Future > 0 && p.FixTime.After(in.now.Add(f.Future)) {
		out = append(out, "Future")
	}
	if f.Past > 0 && p.FixTime.Before(in.now.Add(-f.Past)) {
		out = append(out, "Past")
	}
	if f.Accuracy > 0 && p.Accuracy > f.Accuracy {
		out = append(out, "Accuracy")
	}
	if f.Approximate && truthy(p.Attributes[attrApproximate]) {
		out = append(out, "Approximate")
	}

	// excessive data
	skip := f.skipLimit(p, last) || f.skipAttributes(p, last)
	if f.duplicate(p, last) && !skip {
		out = append(out, "Duplicate")
	}
	if f.Static && p.Speed == 0 && !skip {
		out = append(out, "Static")
	}
	if f.Distance > 0 && last != nil && candidateDistance(p, last) < f.Distance && !skip {
		out = append(out, "Distance")
	}
	if f.MaxSpeed > 0 && last != nil {
		dt := p.FixTime.Sub(last.FixTime).Seconds()
		if dt > 0 && candidateDistance(p, last)/dt > f.MaxSpeed {
			out = append(out, "MaxSpeed")
		}
	}
	if f.MinPeriod > 0 && last != nil {
		dt := p.FixTime.Sub(last.FixTime)
		if dt > 0 && dt < f.MinPeriod {
			out = append(out, "MinPeriod")
		}
	}
	if (f.DailyLimit > 0 && in.storedToday >= f.DailyLimit) || (f.GlobalDailyLimit > 0 && in.storedTotal >= f.GlobalDailyLimit) {
		var lastTime time.Time
		if last != nil {
			lastTime = last.FixTime
		}
		if f.DailyLimitInterval <= 0 || p.FixTime.Sub(lastTime) < f.DailyLimitInterval {
			out = append(out, "DailyLimit")
		}
	}
	return out
}

func (f filterSettings) duplicate(p, last *contracts.Position) bool {
	if !f.Duplicate || last == nil || !p.FixTime.Equal(last.FixTime) {
		return false
	}
	for k := range p.Attributes {
		if _, ok := last.Attributes[k]; !ok {
			return false
		}
	}
	return true
}

func (f filterSettings) skipLimit(p, last *contracts.Position) bool {
	return f.SkipLimit > 0 && last != nil && p.ServerTime.Sub(last.ServerTime) > f.SkipLimit
}

func (f filterSettings) skipAttributes(p, last *contracts.Position) bool {
	for _, a := range f.SkipAttributes {
		v, ok := p.Attributes[a]
		if !ok {
			continue
		}
		var lv any
		if last != nil {
			lv = last.Attributes[a]
		}
		if !reflect.DeepEqual(v, lv) {
			return true
		}
	}
	return false
}

// candidateDistance is the distance used by the distance/maxSpeed filters:
// the device supplied "distance" attribute or the great-circle distance
// from the last stored position (upstream DistanceHandler precedes the filter).
func candidateDistance(p, last *contracts.Position) float64 {
	if d, ok := attrNumber(p.Attributes, attrDistance); ok {
		return d
	}
	return Distance(last.Latitude, last.Longitude, p.Latitude, p.Longitude)
}

func truthy(v any) bool {
	b, ok := attrBool(map[string]any{"v": v}, "v")
	return ok && b
}

// dailyCounter tracks positions stored per device per UTC day (upstream
// StatisticsManager.messageStoredCount) for filter.dailyLimit.
type dailyCounter struct {
	mu    sync.Mutex
	day   string
	byID  map[uuid.UUID]int
	total int
}

func (c *dailyCounter) getTotal(now time.Time) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.roll(now)
	return c.total
}

func (c *dailyCounter) get(id uuid.UUID, now time.Time) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.roll(now)
	return c.byID[id]
}

func (c *dailyCounter) add(id uuid.UUID, n int, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.roll(now)
	c.byID[id] += n
	c.total += n
}

func (c *dailyCounter) roll(now time.Time) {
	d := now.UTC().Format("2006-01-02")
	if d != c.day || c.byID == nil {
		c.day, c.byID, c.total = d, map[uuid.UUID]int{}, 0
	}
}

// applyHemisphere ports upstream HemisphereHandler: with
// location.latitudeHemisphere N|S / location.longitudeHemisphere E|W the
// absolute coordinate gets the configured sign (devices that report
// unsigned coordinates).
func applyHemisphere(p *contracts.Position, lat, lon string) {
	switch strings.ToUpper(lat) {
	case "N":
		p.Latitude = math.Abs(p.Latitude)
	case "S":
		p.Latitude = -math.Abs(p.Latitude)
	}
	switch strings.ToUpper(lon) {
	case "E":
		p.Longitude = math.Abs(p.Longitude)
	case "W":
		p.Longitude = -math.Abs(p.Longitude)
	}
}

// applyCoordinatesFilter ports the coordinates.filter part of upstream
// DistanceHandler: when the jump from the last position is not above
// coordinates.minError (GPS jitter while stationary) or not below
// coordinates.maxError (outlier), the position keeps the last coordinates
// and validity. Skipped when the last position is at 0,0 (as upstream).
func applyCoordinatesFilter(p, last *contracts.Position, c config.CoordinatesConfig) {
	if !c.Filter || last == nil || last.Latitude == 0 || last.Longitude == 0 {
		return
	}
	d := candidateDistance(p, last)
	okMin := c.MinError == 0 || d > float64(c.MinError)
	okMax := c.MaxError == 0 || d < float64(c.MaxError)
	if !okMin || !okMax {
		p.Valid = last.Valid
		p.Latitude, p.Longitude = last.Latitude, last.Longitude
		if p.Attributes != nil {
			if _, ok := p.Attributes[attrDistance]; ok {
				p.Attributes[attrDistance] = 0.0
			}
		}
	}
}
