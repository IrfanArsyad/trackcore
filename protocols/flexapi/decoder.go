package flexapi

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.FlexApiProtocolDecoder@45ae7321.

import (
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// errOf wraps a JSON access error.
func errOf(err error) error { return groupc.JSONErr(err) }

func unix(payload groupc.JObj, key string) (time.Time, error) {
	v, err := payload.Int(key)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(int64(v), 0).UTC(), nil
}

// Decode decodes one line.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	message := groupc.ASCII(framer.Payload(frame, s))
	if len(message) < 3 {
		// upstream: message.substring(1, length - 2) throws
		return nil, errOf(groupc.ErrJSON)
	}
	root, err := groupc.ParseJSONObject([]byte(message[1 : len(message)-2]))
	if err != nil {
		return nil, errOf(err)
	}
	topic, err := root.String("topic")
	if err != nil {
		return nil, errOf(err)
	}
	slash := -1
	if len(topic) > 3 {
		if i := strings.IndexByte(topic[3:], '/'); i >= 0 {
			slash = 3 + i
		}
	}
	if slash < 0 {
		return nil, errOf(groupc.ErrJSON) // upstream: topic.substring(3, -1) throws
	}
	clientID := topic[3:slash]
	res.Identify = clientID
	s.UniqueID = clientID

	p := groupc.NewPosition()
	payload, err := root.Object("payload")
	if err != nil {
		return nil, errOf(err)
	}

	switch {
	case strings.Contains(topic, "/gnss/"):
		err = decodeGnss(p, payload)
	case strings.Contains(topic, "/cellular1/"):
		err = decodeCellular(p, payload)
	case strings.Contains(topic, "/obd/"):
		err = decodeObd(p, payload)
	case strings.Contains(topic, "/motion/"):
		err = decodeMotion(p, payload)
	case strings.Contains(topic, "/io/"):
		err = decodeIo(p, payload)
	case strings.Contains(topic, "/sysinfo/"):
		err = decodeSysinfo(p, payload)
	default:
		return res, nil
	}
	if err != nil {
		return nil, errOf(err)
	}
	res.Positions = append(res.Positions, *p)
	return res, nil
}

func decodeGnss(p *protocol.Position, payload groupc.JObj) error {
	p.Valid = true
	var err error
	var t time.Time
	if payload.Has("time") {
		if t, err = unix(payload, "time"); err != nil {
			return err
		}
		groupc.SetTime(p, t)
		if p.Latitude, err = payload.Double("lat"); err != nil {
			return err
		}
		if p.Longitude, err = payload.Double("log"); err != nil {
			return err
		}
	} else {
		if t, err = unix(payload, "gnss.ts"); err != nil {
			return err
		}
		groupc.SetTime(p, t)
		if p.Latitude, err = payload.Double("gnss.latitude"); err != nil {
			return err
		}
		if p.Longitude, err = payload.Double("gnss.longitude"); err != nil {
			return err
		}
	}
	fix, err := payload.Int("gnss.fix")
	if err != nil {
		return err
	}
	p.Valid = fix > 0
	if p.Altitude, err = payload.Double("gnss.altitude"); err != nil {
		return err
	}
	speed, err := payload.Double("gnss.speed")
	if err != nil {
		return err
	}
	groupc.SpeedKnots(p, speed)
	if p.Course, err = payload.Double("gnss.heading"); err != nil {
		return err
	}
	sat, err := payload.Int("gnss.num_sv")
	if err != nil {
		return err
	}
	p.Set(protocol.KeySatellites, sat)
	hdop, err := payload.Double("gnss.hdop")
	if err != nil {
		return err
	}
	p.Set(protocol.KeyHDOP, hdop)
	return nil
}

func decodeCellular(p *protocol.Position, payload groupc.JObj) error {
	t, err := unix(payload, "modem1.ts")
	if err != nil {
		return err
	}
	groupc.LastLocation(p, &t)
	for key, attr := range map[string]string{"modem1.imei": "imei", "modem1.imsi": "imsi", "modem1.iccid": protocol.KeyICCID} {
		v, err := payload.String(key)
		if err != nil {
			return err
		}
		groupc.SetString(p, attr, v)
	}
	operator, err := payload.String("modem1.operator")
	if err != nil {
		return err
	}
	if operator == "" {
		return nil
	}
	if len(operator) < 3 {
		return groupc.ErrJSON // upstream: substring(0, 3) throws
	}
	mcc, err := groupc.ParseJavaInt(operator[:3], 10)
	if err != nil {
		return err
	}
	mnc, err := groupc.ParseJavaInt(operator[3:], 10)
	if err != nil {
		return err
	}
	lacText, err := payload.String("modem1.lac")
	if err != nil {
		return err
	}
	lac, err := groupc.ParseJavaInt(lacText, 16)
	if err != nil {
		return err
	}
	cidText, err := payload.String("modem1.cell_id")
	if err != nil {
		return err
	}
	cid, err := groupc.ParseJavaInt(cidText, 16)
	if err != nil {
		return err
	}
	rssi, err := payload.Int("modem1.rssi")
	if err != nil {
		return err
	}
	cell := protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid), Signal: groupc.SignalStrength(rssi)}
	network, err := payload.Int("modem1.network")
	if err != nil {
		return err
	}
	switch network {
	case 1:
		cell.RadioType = "gsm"
	case 2:
		cell.RadioType = "wcdma"
	case 3:
		cell.RadioType = "lte"
	}
	p.Network = groupc.NetworkOf(cell)
	return nil
}

func decodeObd(p *protocol.Position, payload groupc.JObj) error {
	t, err := unix(payload, "obd.ts")
	if err != nil {
		return err
	}
	groupc.LastLocation(p, &t)
	if payload.Has("obd.speed") {
		v, err := payload.Double("obd.speed")
		if err != nil {
			return err
		}
		p.Set(protocol.KeyOBDSpeed, v)
	}
	if payload.Has("obd.odo") {
		v, err := payload.Int("obd.odo")
		if err != nil {
			return err
		}
		p.Set(protocol.KeyOBDOdometer, v)
	}
	if payload.Has("obd.rpm") {
		v, err := payload.Int("obd.rpm")
		if err != nil {
			return err
		}
		p.Set(protocol.KeyRPM, v)
	}
	if payload.Has("obd.vin") {
		v, err := payload.String("obd.vin")
		if err != nil {
			return err
		}
		groupc.SetString(p, protocol.KeyVIN, v)
	}
	return nil
}

func decodeMotion(p *protocol.Position, payload groupc.JObj) error {
	t, err := unix(payload, "motion.ts")
	if err != nil {
		return err
	}
	groupc.LastLocation(p, &t)
	for _, k := range []string{"ax", "ay", "az", "gx", "gy", "gz"} {
		v, err := payload.Double("motion." + k)
		if err != nil {
			return err
		}
		p.Set(k, v)
	}
	return nil
}

func decodeIo(p *protocol.Position, payload groupc.JObj) error {
	t, err := unix(payload, "io.ts")
	if err != nil {
		return err
	}
	groupc.LastLocation(p, &t)
	if payload.Has("io.IGT") {
		v, err := payload.Int("io.IGT")
		if err != nil {
			return err
		}
		p.Set(protocol.KeyIgnition, v > 0)
	}
	for key := range payload {
		switch {
		case strings.HasPrefix(key, "io.AI"):
			v, err := payload.Double(key)
			if err != nil {
				return err
			}
			p.Set(protocol.PrefixADC+key[5:], v)
		case strings.HasPrefix(key, "io.DI") && !strings.HasSuffix(key, "_pullup"):
			v, err := payload.Int(key)
			if err != nil {
				return err
			}
			p.Set(protocol.PrefixIn+key[5:], v > 0)
		case strings.HasPrefix(key, "io.DO"):
			v, err := payload.Int(key)
			if err != nil {
				return err
			}
			p.Set(protocol.PrefixOut+key[5:], v > 0)
		}
	}
	return nil
}

func decodeSysinfo(p *protocol.Position, payload groupc.JObj) error {
	t, err := unix(payload, "sysinfo.ts")
	if err != nil {
		return err
	}
	groupc.LastLocation(p, &t)
	serial, err := payload.String("sysinfo.serial_number")
	if err != nil {
		return err
	}
	groupc.SetString(p, "serial", serial)
	fw, err := payload.String("sysinfo.firmware_version")
	if err != nil {
		return err
	}
	groupc.SetString(p, protocol.KeyVersionFw, fw)
	return nil
}
