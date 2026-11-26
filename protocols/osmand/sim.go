package osmand

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"trackcore/internal/protocol"
)

// SimRequest implements protocol.SimHTTPBuilder using the Traccar Client
// query format: POST /?id=..&timestamp=<unix s>&lat=..&lon=..&speed=<knots>
// &bearing=..&altitude=..&accuracy=..&valid=..&ignition=.. plus optional
// battery/power (volts), odometer (m), fuelLevel (%), temp1 and alarm.
func (a *Adapter) SimRequest(uniqueID string, s protocol.Sample) (method, target, contentType string, body []byte, err error) {
	if uniqueID == "" {
		return "", "", "", nil, errors.New("osmand: device id required")
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	var b strings.Builder
	add := func(k, v string) {
		if b.Len() > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(k))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(v))
	}
	add("id", uniqueID)
	add("timestamp", strconv.FormatInt(s.Time.Unix(), 10))
	add("lat", f(s.Latitude))
	add("lon", f(s.Longitude))
	add("speed", f(protocol.KnotsFromMps(s.Speed)))
	add("bearing", f(s.Course))
	add("altitude", f(s.Altitude))
	add("accuracy", "5")
	add("valid", strconv.FormatBool(s.Valid))
	add("ignition", strconv.FormatBool(s.Ignition))
	if s.Satellites > 0 {
		add(protocol.KeySatellites, strconv.Itoa(s.Satellites))
	}
	if s.Battery > 0 {
		add(protocol.KeyBattery, f(s.Battery))
	}
	if s.Power > 0 {
		add(protocol.KeyPower, f(s.Power))
	}
	if s.Odometer > 0 {
		add(protocol.KeyOdometer, f(s.Odometer))
	}
	if s.Fuel > 0 {
		add(protocol.KeyFuelLevel, f(s.Fuel))
	}
	if s.Temperature != 0 {
		add(protocol.PrefixTemp+"1", f(s.Temperature))
	}
	if s.Alarm != "" {
		add(protocol.KeyAlarm, s.Alarm)
	}
	if s.MCC > 0 {
		add("cell", strconv.Itoa(s.MCC)+","+strconv.Itoa(s.MNC)+","+strconv.FormatInt(s.LAC, 10)+","+strconv.FormatInt(s.CellID, 10))
	}
	return http.MethodPost, "/?" + b.String(), "", nil, nil
}
