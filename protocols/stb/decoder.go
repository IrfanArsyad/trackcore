package stb

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.StbProtocolDecoder@45ae7321.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// Message types (StbProtocolDecoder.MSG_*).
const (
	msgLogin    = 110
	msgProperty = 310
	msgAlarm    = 410
)

// response is the upstream hand-built JSON acknowledgement (values are not
// escaped, like upstream String.format).
func response(typ int, deviceID, txnNo string) []byte {
	return []byte(fmt.Sprintf(`{ "msgType": %d, "devId": "%s", "result": 1, "txnNo": "%s" }`, typ+1, deviceID, txnNo))
}

// Decode decodes one JSON frame.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	root, err := groupc.ParseJSONObject(frame)
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	typ, err := root.Int("msgType")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	deviceID, err := root.String("devId")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	res.Identify = deviceID
	s.UniqueID = deviceID

	txnNo, err := root.String("txnNo")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	res.Responses = append(res.Responses, response(typ, deviceID, txnNo))
	res.AckPolicy = protocol.AckImmediate

	if typ != msgProperty && typ != msgAlarm {
		return res, nil
	}
	p := groupc.NewPosition()
	if typ == msgProperty {
		locationType := 0
		list, err := root.Array("attrList")
		if err != nil {
			return nil, groupc.JSONErr(err)
		}
		for _, item := range list {
			property, err := groupc.AsObject(item)
			if err != nil {
				return nil, groupc.JSONErr(err)
			}
			id, err := property.String("id")
			if err != nil {
				return nil, groupc.JSONErr(err)
			}
			value, err := property.String("value")
			if err != nil {
				return nil, groupc.JSONErr(err)
			}
			switch id {
			case "01101001":
				if locationType, err = groupc.ParseJavaInt(value, 10); err != nil {
					return nil, groupc.JSONErr(err)
				}
			case "01102001", "01103001", "01118001":
				v, err := groupc.ParseJavaDouble(value)
				if err != nil {
					return nil, groupc.JSONErr(err)
				}
				switch id {
				case "01102001":
					p.Longitude = v
				case "01103001":
					p.Latitude = v
				default:
					p.Set(protocol.KeyDeviceTemp, v)
				}
			case "01122001", "02301001":
				v, err := groupc.ParseJavaInt(value, 10)
				if err != nil {
					return nil, groupc.JSONErr(err)
				}
				if id == "01122001" {
					p.Set("batteryControl", v)
				} else {
					p.Set("switchCabinetCommand", v)
				}
			default:
				key := "id" + id
				if property.Has("doorId") {
					door, err := property.String("doorId")
					if err != nil {
						return nil, groupc.JSONErr(err)
					}
					key += "Door" + door
				}
				groupc.SetString(p, key, value)
			}
		}
		if locationType > 0 {
			groupc.SetTime(p, s.Time())
			p.Valid = locationType != 5
			if locationType == 2 || locationType == 4 {
				p.Longitude = -p.Longitude
			}
			if locationType == 3 || locationType == 4 {
				p.Latitude = -p.Latitude
			}
		} else {
			groupc.LastLocation(p, nil)
		}
	} else {
		// TrackCore: upstream returns alarm positions without any time;
		// they are marked outdated so the last known fix is used.
		groupc.LastLocation(p, nil)
	}
	res.AckPolicy = protocol.AckAfterCommit
	res.Positions = append(res.Positions, *p)
	return res, nil
}
