package teratrack

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.TeraTrackProtocolDecoder@45ae7321.

import (
	"time"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// Decode decodes one JSON frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	json, err := groupc.ParseJSONObject(frame)
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	str := func(key string) (string, error) { return json.String(key) }
	integer := func(key string) (int, error) {
		v, err := json.String(key)
		if err != nil {
			return 0, err
		}
		return groupc.ParseJavaInt(v, 10)
	}

	deviceID, err := str("MDeviceID")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	imei, err := str("IMEI")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	id := deviceID
	if s.Option("uniqueId", "") == "imei" || id == "" {
		id = imei
	}
	res.Identify = id
	s.UniqueID = id

	p := groupc.NewPosition()
	dateTime, err := str("DateTime")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", dateTime, time.UTC)
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	groupc.SetTime(p, t)
	p.Valid = true

	for _, f := range []struct {
		key string
		dst *float64
	}{{"Latitude", &p.Latitude}, {"Longitude", &p.Longitude}} {
		v, err := str(f.key)
		if err != nil {
			return nil, groupc.JSONErr(err)
		}
		if *f.dst, err = groupc.ParseJavaDouble(v); err != nil {
			return nil, groupc.JSONErr(err)
		}
	}
	speed, err := integer("Speed")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	p.Speed = protocol.MpsFromKph(float64(speed))
	odometer, err := integer("Mileage")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	p.Set(protocol.KeyOdometer, odometer)

	lockOpen, err := str("LockOpen")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	p.Set(protocol.KeyLock, lockOpen == "0")
	card, err := str("CardNo")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	groupc.SetString(p, protocol.KeyDriverUniqueID, card)
	lowPower, err := str("LowPower")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	if lowPower == "1" {
		p.AddAlarm(protocol.AlarmLowPower)
	}
	battery, err := integer("Power")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	p.Set(protocol.KeyBatteryLevel, battery)
	rssi, err := integer("GSM")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	p.Set(protocol.KeyRSSI, rssi)

	ack, err := str("MessageAck")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	if ack == "1" {
		res.Responses = append(res.Responses, []byte("{01}"))
		res.AckPolicy = protocol.AckAfterCommit
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
