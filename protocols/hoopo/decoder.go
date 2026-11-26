package hoopo

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.HoopoProtocolDecoder@45ae7321.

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
	id, err := json.String("deviceId")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	res.Identify = id
	s.UniqueID = id

	if !json.Has("eventData") {
		return res, nil
	}
	eventData, err := json.Object("eventData")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	p := groupc.NewPosition()

	eventTime, err := json.String("eventTime")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	t, err := time.Parse(time.RFC3339Nano, eventTime) // OffsetDateTime.parse
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	groupc.SetTime(p, t.UTC())
	p.Valid = true
	if p.Latitude, err = eventData.Double("latitude"); err != nil {
		return nil, groupc.JSONErr(err)
	}
	if p.Longitude, err = eventData.Double("longitude"); err != nil {
		return nil, groupc.JSONErr(err)
	}
	event, err := eventData.String("eventType")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	groupc.SetString(p, protocol.KeyEvent, event)
	battery, err := eventData.Int("batteryLevel")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	p.Set(protocol.KeyBatteryLevel, battery)

	if json.Has("movement") {
		movement, err := json.Object("movement")
		if err != nil {
			return nil, groupc.JSONErr(err)
		}
		speed, err := movement.Int("Speed")
		if err != nil {
			return nil, groupc.JSONErr(err)
		}
		groupc.SpeedKnots(p, float64(speed))
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}
