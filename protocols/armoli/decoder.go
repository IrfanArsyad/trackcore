package armoli

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ArmoliProtocolDecoder
// and ArmoliProtocolPoller @45ae7321 (poller mapping: see package doc).

import (
	"fmt"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var pattern = groupc.NewBuilder().
	Text("[M").                              // start
	Number("(d{15})").                       // imei
	Number("(dd)(dd)(dd)").                  // date (ddmmyy)
	Number("(dd)(dd)(dd)").                  // time (hhmmss)
	Number("([NS])(dd.d{6})").               // latitude
	Number("([EW])(ddd.d{6})").              // longitude
	Number("(d)").                           // valid
	Number("(x)").                           // satellites
	Number("(xx)").                          // speed
	Number("(ddd)").                         // course
	Number("(xxx)").                         // adc 1
	Number("(xxx)").                         // adc 2
	Number("(xx)").                          // status
	Number("(xx)").                          // max speed
	Number("(x{6})").                        // distance
	Number("(dd)?").                         // hdop
	Number("x{4}").                          // idle
	Number(":(x+)").Optional().              // alarms
	Number("G(x{6})").Optional().            // g-sensor
	Number("H(x{3})").Optional().            // power
	Number("E(x{3})").Optional().            // battery
	Number("!(x+)").Optional().              // driver
	Expression("@A([>0-9A-F]+)").Optional(). // obd
	Any().
	Compile()

const keyLastPoll = "armoli.lastPoll"

// poll emits the ArmoliProtocolPoller request on the first frame of a
// connection and after each PollInterval of session time.
func poll(res *protocol.Result, s *protocol.Session) {
	now := s.Time()
	if v, ok := s.Value(keyLastPoll); ok {
		if last, ok := v.(time.Time); ok && now.Sub(last) < PollInterval {
			return
		}
	}
	s.SetValue(keyLastPoll, now)
	res.Responses = append(res.Responses, []byte(PollRequest))
	res.AckPolicy = protocol.AckImmediate
}

// Decode decodes one frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	poll(res, s)
	sentence := string(framer.Payload(frame, s))
	if len(sentence) < 2 {
		// upstream: sentence.charAt(1) throws
		return nil, fmt.Errorf("%w: armoli sentence too short", protocol.ErrInvalidFrame)
	}
	typ := sentence[1]

	if typ != 'M' {
		switch typ {
		case 'W':
			if s.UniqueID == "" {
				return res, nil
			}
			p := groupc.NewPosition()
			groupc.LastLocation(p, nil)
			start := strings.IndexByte(sentence, ',') + 1
			end := len(sentence) - 1
			if end < start {
				// upstream: String.substring throws
				return nil, fmt.Errorf("%w: armoli result", protocol.ErrInvalidFrame)
			}
			groupc.SetString(p, protocol.KeyResult, sentence[start:end])
			res.Positions = append(res.Positions, *p)
		case 'Q', 'L':
			res.Responses = append(res.Responses, []byte(PollRequest))
			res.AckPolicy = protocol.AckImmediate
		}
		return res, nil
	}

	parser := pattern.Matches(sentence)
	if parser == nil {
		return res, nil
	}
	res.Identify = parser.Next()
	s.UniqueID = res.Identify
	p := groupc.NewPosition()

	groupc.SetTime(p, parser.NextDateTime(groupc.DMYHMS, nil, s.Time()))
	p.Latitude = parser.NextCoordinate(groupc.HemDeg)
	p.Longitude = parser.NextCoordinate(groupc.HemDeg)
	valid, _ := parser.NextInt()
	p.Valid = valid > 0
	parser.SetHexInt(p, protocol.KeySatellites)
	speed, _ := parser.NextHexInt()
	p.Speed = protocol.MpsFromKph(float64(speed))
	course, _ := parser.NextInt()
	p.Course = float64(course)
	adc1, _ := parser.NextHexInt()
	p.Set(protocol.PrefixADC+"1", float64(adc1)/27.0*1000)
	adc2, _ := parser.NextHexInt()
	p.Set(protocol.PrefixADC+"1", float64(adc2)/27.0*1000) // upstream sets adc1 twice
	parser.SetHexInt(p, protocol.KeyStatus)
	parser.SetHexInt(p, "maxSpeed")
	parser.SetHexInt(p, protocol.KeyOdometer)

	if parser.HasNext() {
		v, _ := parser.NextInt()
		p.Set(protocol.KeyHDOP, float64(v)/10.0)
	}
	if parser.HasNext() {
		parser.SetString(p, "alarms")
	}
	if parser.HasNext() {
		parser.SetString(p, protocol.KeyGSensor)
	}
	if parser.HasNext() {
		v, _ := parser.NextHexInt()
		p.Set(protocol.KeyPower, float64(v)/100.0)
	}
	if parser.HasNext() {
		v, _ := parser.NextHexInt()
		p.Set(protocol.KeyBattery, float64(v)/100.0)
	}
	if parser.HasNext() {
		parser.SetString(p, protocol.KeyDriverUniqueID)
	}
	if parser.HasNext() {
		values := groupc.Split(parser.Next(), ">")
		for i := 1; i < len(values); i++ {
			value := values[i]
			if len(value) < 6 {
				return nil, fmt.Errorf("%w: armoli obd %q", protocol.ErrInvalidFrame, value)
			}
			pid, err1 := groupc.ParseJavaInt(value[4:6], 16)
			v, err2 := groupc.ParseJavaLong(value[6:], 16)
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("%w: armoli obd %q", protocol.ErrInvalidFrame, value)
			}
			if key, n, ok := groupc.ObdData(pid, v, true); ok {
				p.Set(key, n)
			}
		}
	}
	if err := parser.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err)
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
