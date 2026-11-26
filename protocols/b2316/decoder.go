package b2316

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.B2316ProtocolDecoder@45ae7321.

import (
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

func decodeAlarm(value int) string {
	switch value {
	case 1:
		return protocol.AlarmLowBattery
	case 2:
		return protocol.AlarmSOS
	case 3:
		return protocol.AlarmPowerOff
	case 4:
		return protocol.AlarmRemoving
	}
	return ""
}

func decodeBattery(value int) (int, bool) {
	switch value {
	case 0:
		return 10, true
	case 1:
		return 30, true
	case 2:
		return 60, true
	case 3:
		return 80, true
	case 4:
		return 100, true
	}
	return 0, false
}

func ints(values []string, n int) ([]int, error) {
	if len(values) < n {
		return nil, groupc.JSONErr(strconv.ErrSyntax)
	}
	out := make([]int, n)
	for i := 0; i < n; i++ {
		v, err := groupc.ParseJavaInt(values[i], 10)
		if err != nil {
			return nil, groupc.JSONErr(err)
		}
		out[i] = v
	}
	return out, nil
}

// Decode decodes one datagram.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	res := &protocol.Result{AckPolicy: protocol.AckNone}
	root, err := groupc.ParseJSONObject(frame)
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	imei, err := root.String("imei")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	res.Identify = imei
	s.UniqueID = imei

	data, err := root.Array("data")
	if err != nil {
		return nil, groupc.JSONErr(err)
	}
	for _, v := range data {
		item, err := groupc.AsObject(v)
		if err != nil {
			return nil, groupc.JSONErr(err)
		}
		p := groupc.NewPosition()
		network := &protocol.Network{}

		tm, err := item.Long("tm")
		if err != nil {
			return nil, groupc.JSONErr(err)
		}
		t := time.UnixMilli(tm * 1000).UTC()
		if item.Has("gp") {
			gp, err := item.String("gp")
			if err != nil {
				return nil, groupc.JSONErr(err)
			}
			c := groupc.Split(gp, ",")
			if len(c) < 2 {
				return nil, groupc.JSONErr(strconv.ErrSyntax)
			}
			lon, err1 := groupc.ParseJavaDouble(c[0])
			lat, err2 := groupc.ParseJavaDouble(c[1])
			if err1 != nil || err2 != nil {
				return nil, groupc.JSONErr(strconv.ErrSyntax)
			}
			p.Longitude, p.Latitude = lon, lat
			p.Valid = true
			groupc.SetTime(p, t)
		} else {
			groupc.LastLocation(p, &t)
		}

		if item.Has("ci") {
			ci, err := item.String("ci")
			if err != nil {
				return nil, groupc.JSONErr(err)
			}
			c, err := ints(groupc.Split(ci, ","), 5)
			if err != nil {
				return nil, err
			}
			network.CellTowers = append(network.CellTowers, protocol.CellTower{MCC: c[0], MNC: c[1], LAC: int64(c[2]),
				CellID: int64(c[3]), Signal: groupc.SignalStrength(c[4])})
		}

		if item.Has("wi") {
			wi, err := item.String("wi")
			if err != nil {
				return nil, groupc.JSONErr(err)
			}
			for _, point := range groupc.Split(wi, ";") {
				values := groupc.Split(point, ",")
				if len(values) < 2 {
					return nil, groupc.JSONErr(strconv.ErrSyntax)
				}
				signal, err := groupc.ParseJavaInt(values[1], 10)
				if err != nil {
					return nil, groupc.JSONErr(err)
				}
				network.WifiPoints = append(network.WifiPoints, protocol.WifiAccessPoint{MAC: macOf(values[0]), Signal: signal})
			}
		}

		if item.Has("wn") {
			wn, err := item.Int("wn")
			if err != nil {
				return nil, groupc.JSONErr(err)
			}
			p.AddAlarm(decodeAlarm(wn))
		}
		for key, attr := range map[string]string{"ic": protocol.KeyICCID, "ve": protocol.KeyVersionFw} {
			if item.Has(key) {
				v, err := item.String(key)
				if err != nil {
					return nil, groupc.JSONErr(err)
				}
				groupc.SetString(p, attr, v)
			}
		}
		if item.Has("te") {
			te, err := item.String("te")
			if err != nil {
				return nil, groupc.JSONErr(err)
			}
			for j, v := range groupc.Split(te, ",") {
				n, err := groupc.ParseJavaInt(v, 10)
				if err != nil {
					return nil, groupc.JSONErr(err)
				}
				p.Set(protocol.PrefixTemp+strconv.Itoa(j+1), float64(n)/10.0)
			}
		}
		for _, f := range []struct {
			key, attr string
		}{{"st", protocol.KeySteps}, {"ba", protocol.KeyBatteryLevel}, {"sn", protocol.KeyRSSI}, {"hr", protocol.KeyHeartRate}} {
			if !item.Has(f.key) {
				continue
			}
			n, err := item.Int(f.key)
			if err != nil {
				return nil, groupc.JSONErr(err)
			}
			if f.key == "ba" {
				if b, ok := decodeBattery(n); ok {
					p.Set(f.attr, b)
				}
				continue
			}
			p.Set(f.attr, n)
		}

		if len(network.CellTowers) > 0 || len(network.WifiPoints) > 0 {
			p.Network = network
		}
		res.Positions = append(res.Positions, *p)
	}
	return res, nil
}

// macOf is values[0].replaceAll("(..)", "$1:") without the trailing ':'.
func macOf(s string) string {
	var b strings.Builder
	i := 0
	for ; i+2 <= len(s); i += 2 {
		b.WriteString(s[i : i+2])
		b.WriteByte(':')
	}
	b.WriteString(s[i:])
	out := b.String()
	if out == "" {
		return out
	}
	return out[:len(out)-1]
}
